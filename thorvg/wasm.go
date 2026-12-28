package thorvg

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"math"
	"os"
	"regexp"
	"sync"

	"github.com/ggstaxx/gglottie"
	"github.com/tetratelabs/wazero"
	"github.com/tetratelabs/wazero/api"
	"github.com/tetratelabs/wazero/experimental"
)

// module is ThorVG with its C API exported, made by build/build.sh.
//
//go:embed thorvg.wasm
var module []byte

// maxPages bounds the memory of one animation, in pages of 64 KiB: 1 GiB,
// which the largest picture and what drawing it takes fit in.
const maxPages = 1 << 14

// wasm runs ThorVG as WebAssembly.
type wasm struct {
	cache   wazero.CompilationCache // nil without a CacheDir
	fonts   []Font
	quality int

	// fast runs files that surely come to an end.
	fast *compiled
	// guarded runs those with expressions, which may loop without end: it
	// stops with the context of a call, and is some four times slower for
	// looking at it. It is made for the first such file.
	guarded *compiled
	mu      sync.Mutex // guards guarded
	closed  bool       // and says that it is not to be made any more
}

// compiled is the module, ready to be instantiated.
type compiled struct {
	runtime wazero.Runtime
	module  wazero.CompiledModule
}

func newWasm(o Options) (_ backend, err error) {
	b := &wasm{fonts: o.Fonts, quality: o.Quality}
	if o.CacheDir != "" {
		if err := os.MkdirAll(o.CacheDir, 0o755); err != nil {
			return nil, err
		}
		if b.cache, err = wazero.NewCompilationCacheWithDir(o.CacheDir); err != nil {
			return nil, err
		}
	}
	if b.fast, err = compile(b.cache, false); err != nil {
		if b.cache != nil {
			b.cache.Close(context.Background())
		}
		return nil, err
	}
	return b, nil
}

// compile compiles the module, with calls that stop when their context
// ends if stops is set.
func compile(cache wazero.CompilationCache, stops bool) (_ *compiled, err error) {
	ctx := context.Background()
	config := wazero.NewRuntimeConfig().
		// Exceptions are what the script engine, which reads expressions,
		// leaves a syntax error with.
		WithCoreFeatures(api.CoreFeaturesV2 | experimental.CoreFeaturesExceptionHandling).
		WithMemoryLimitPages(maxPages).
		WithCloseOnContextDone(stops)
	if cache != nil {
		config = config.WithCompilationCache(cache)
	}
	c := &compiled{runtime: wazero.NewRuntimeWithConfig(ctx, config)}
	defer func() {
		if err != nil {
			c.runtime.Close(ctx)
		}
	}()
	// All the module asks of its host is to write to files, for messages
	// nobody reads. It is told there are none.
	const badFile = 8
	host := c.runtime.NewHostModuleBuilder("wasi_snapshot_preview1")
	host.NewFunctionBuilder().WithFunc(func(uint32) uint32 { return badFile }).Export("fd_close")
	host.NewFunctionBuilder().WithFunc(func(uint32, uint64, uint32, uint32) uint32 { return badFile }).Export("fd_seek")
	host.NewFunctionBuilder().WithFunc(func(_, _, _, _ uint32) uint32 { return badFile }).Export("fd_write")
	if _, err := host.Instantiate(ctx); err != nil {
		return nil, err
	}
	if c.module, err = c.runtime.CompileModule(ctx, module); err != nil {
		return nil, err
	}
	return c, nil
}

func (b *wasm) close() error {
	ctx := context.Background()
	errs := []error{b.fast.runtime.Close(ctx)}
	b.mu.Lock()
	defer b.mu.Unlock()
	b.closed = true
	if b.guarded != nil {
		errs = append(errs, b.guarded.runtime.Close(ctx))
	}
	if b.cache != nil {
		errs = append(errs, b.cache.Close(ctx))
	}
	return errors.Join(errs...)
}

// stopping is guarded, made if it is not yet.
func (b *wasm) stopping() (*compiled, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.closed {
		return nil, errClosed
	}
	if b.guarded == nil {
		c, err := compile(b.cache, true)
		if err != nil {
			return nil, err
		}
		b.guarded = c
	}
	return b.guarded, nil
}

// expression finds a property driven by an expression: an "x" that is a
// string, however the key is written.
var expression = regexp.MustCompile(`(?:"x"|\\u0078")[ \t\r\n]*:[ \t\r\n]*"`)

// instance is ThorVG with one animation open in it.
type instance struct {
	module api.Module
	memory api.Memory
	fns    map[string]api.Function

	animation, picture, canvas uint32

	// pixels is where the canvas draws, w by h.
	pixels uint32
	w, h   int
	// drawn says pixels holds frame.
	drawn bool
	frame float32
	// broken is why the instance can no longer be called.
	broken error
}

func (b *wasm) load(json []byte) (_ player, _ gglottie.Info, err error) {
	none := gglottie.Info{}
	ctx := context.Background()
	c := b.fast
	if expression.Match(json) {
		if c, err = b.stopping(); err != nil {
			return nil, none, err
		}
	}
	mod, err := c.runtime.InstantiateModule(ctx, c.module,
		wazero.NewModuleConfig().WithName("").WithStartFunctions("_initialize"))
	if err != nil {
		return nil, none, err
	}
	p := &instance{module: mod, memory: mod.Memory(), fns: map[string]api.Function{}}
	defer func() {
		if err != nil {
			p.close()
		}
	}()
	if err := p.check(ctx, "tvg_engine_init", 0); err != nil {
		return nil, none, err
	}
	for _, f := range b.fonts {
		name, err := p.put(ctx, append([]byte(f.Name), 0))
		if err != nil {
			return nil, none, err
		}
		// The data stays where it is put: ThorVG is told not to copy it.
		data, err := p.put(ctx, f.Data)
		if err != nil {
			return nil, none, err
		}
		if err := p.check(ctx, "tvg_font_load_data", uint64(name), uint64(data), uint64(len(f.Data)), 0, 0); err != nil {
			return nil, none, fmt.Errorf("font %q: %w", f.Name, err)
		}
		if _, err := p.call(ctx, "free", uint64(name)); err != nil {
			return nil, none, err
		}
	}

	if p.animation, err = p.call(ctx, "tvg_lottie_animation_new"); err != nil {
		return nil, none, err
	}
	if p.picture, err = p.call(ctx, "tvg_animation_get_picture", uint64(p.animation)); err != nil {
		return nil, none, err
	}
	// Kept for as long as the instance is, as ThorVG reads from it.
	data, err := p.put(ctx, append(json[:len(json):len(json)], 0))
	if err != nil {
		return nil, none, err
	}
	kind, err := p.put(ctx, []byte("lottie+json\x00"))
	if err != nil {
		return nil, none, err
	}
	if err := p.check(ctx, "tvg_picture_load_data", uint64(p.picture), uint64(data), uint64(len(json)), uint64(kind), 0, 0); err != nil {
		return nil, none, err
	}
	about, err := p.info(ctx)
	if err != nil {
		return nil, none, err
	}
	if b.quality > 0 {
		if err := p.check(ctx, "tvg_lottie_animation_set_quality", uint64(p.animation), uint64(b.quality)); err != nil {
			return nil, none, err
		}
	}
	// 1 is TVG_ENGINE_OPTION_DEFAULT: the whole picture is drawn anew each
	// time, as nearly all of it changes.
	if p.canvas, err = p.call(ctx, "tvg_swcanvas_create", 1); err != nil {
		return nil, none, err
	}
	if err := p.check(ctx, "tvg_canvas_add", uint64(p.canvas), uint64(p.picture)); err != nil {
		return nil, none, err
	}
	return p, about, nil
}

// info asks the open animation about itself.
func (p *instance) info(ctx context.Context) (gglottie.Info, error) {
	none := gglottie.Info{}
	out, err := p.call(ctx, "malloc", 16)
	if err != nil {
		return none, err
	}
	defer p.call(ctx, "free", uint64(out))
	at := func(i int) uint64 { return uint64(out) + uint64(4*i) }
	word := func(i int) uint32 {
		v, _ := p.memory.ReadUint32Le(uint32(at(i)))
		return v
	}
	float := func(i int) float32 { return math.Float32frombits(word(i)) }

	if err := errors.Join(
		p.check(ctx, "tvg_picture_get_size", uint64(p.picture), at(0), at(1)),
		p.check(ctx, "tvg_animation_get_total_frame", uint64(p.animation), at(2)),
		p.check(ctx, "tvg_animation_get_duration", uint64(p.animation), at(3)),
	); err != nil {
		return none, err
	}
	about, err := info(float(0), float(1), float(2), float(3))
	if err != nil {
		return none, err
	}
	if err := p.check(ctx, "tvg_lottie_animation_get_markers_cnt", uint64(p.animation), at(0)); err != nil {
		return none, err
	}
	for i := range word(0) {
		if err := p.check(ctx, "tvg_lottie_animation_get_marker_info", uint64(p.animation), uint64(i), at(1), at(2), at(3)); err != nil {
			return none, err
		}
		about.Markers = append(about.Markers, marker(p.text(word(1)), float(2), float(3)))
	}
	return about, nil
}

func (p *instance) render(ctx context.Context, frame float32, w, h int, dst []byte, stride int) error {
	if p.broken != nil {
		return p.broken
	}
	if w != p.w || h != p.h {
		if err := p.resize(ctx, w, h); err != nil {
			return err
		}
	}
	if !p.drawn || frame != p.frame {
		p.drawn = false
		// ThorVG refuses the frame it is at already, or as good as at.
		if r, err := p.call(ctx, "tvg_animation_set_frame", uint64(p.animation), api.EncodeF32(frame)); err != nil {
			return err
		} else if result(r) != success && result(r) != insufficientCondition {
			return result(r)
		}
		if err := p.check(ctx, "tvg_canvas_update", uint64(p.canvas)); err != nil {
			return err
		}
		if err := p.check(ctx, "tvg_canvas_draw", uint64(p.canvas), 1); err != nil {
			return err
		}
		if err := p.check(ctx, "tvg_canvas_sync", uint64(p.canvas)); err != nil {
			return err
		}
		p.drawn, p.frame = true, frame
	}
	src, ok := p.memory.Read(p.pixels, uint32(4*w*h))
	if !ok {
		return errMemory
	}
	copyRows(dst, stride, src, w, h)
	return nil
}

// resize has the canvas draw w by h pixels.
func (p *instance) resize(ctx context.Context, w, h int) error {
	p.drawn = false
	old := p.pixels
	pixels, err := p.call(ctx, "malloc", uint64(4*w*h))
	if err != nil {
		return err
	}
	if pixels == 0 {
		return errMemory
	}
	const abgr8888 = 0 // premultiplied, and RGBA in memory
	if err := p.check(ctx, "tvg_swcanvas_set_target", uint64(p.canvas), uint64(pixels), uint64(w), uint64(w), uint64(h), abgr8888); err != nil {
		p.call(ctx, "free", uint64(pixels))
		return err
	}
	p.pixels, p.w, p.h = pixels, w, h
	if old != 0 {
		if _, err := p.call(ctx, "free", uint64(old)); err != nil {
			return err
		}
	}
	return p.check(ctx, "tvg_picture_set_size", uint64(p.picture), api.EncodeF32(float32(w)), api.EncodeF32(float32(h)))
}

// close drops the instance with everything in it.
func (p *instance) close() error { return p.module.Close(context.Background()) }

var errMemory = errors.New("the animation needs too much memory")

// call calls an exported function. One that does not return, for a fault in
// the engine or a context that ended, leaves the instance of no more use.
func (p *instance) call(ctx context.Context, name string, args ...uint64) (uint32, error) {
	if p.broken != nil {
		return 0, p.broken
	}
	fn := p.fns[name]
	if fn == nil {
		if fn = p.module.ExportedFunction(name); fn == nil {
			return 0, fmt.Errorf("the module has no %s", name)
		}
		p.fns[name] = fn
	}
	out, err := fn.Call(ctx, args...)
	if err != nil {
		p.broken = fmt.Errorf("the engine stopped in %s: %w", name, err)
		if ctx.Err() != nil {
			return 0, ctx.Err()
		}
		return 0, p.broken
	}
	if len(out) == 0 {
		return 0, nil
	}
	return uint32(out[0]), nil
}

// check calls a function that returns a Tvg_Result.
func (p *instance) check(ctx context.Context, name string, args ...uint64) error {
	r, err := p.call(ctx, name, args...)
	if err != nil {
		return err
	}
	return result(r).err()
}

// put copies data into the instance.
func (p *instance) put(ctx context.Context, data []byte) (uint32, error) {
	at, err := p.call(ctx, "malloc", uint64(max(len(data), 1)))
	if err != nil {
		return 0, err
	}
	if at == 0 || !p.memory.Write(at, data) {
		return 0, errMemory
	}
	return at, nil
}

// text reads a C string.
func (p *instance) text(at uint32) string {
	if at == 0 {
		return ""
	}
	var out []byte
	for {
		c, ok := p.memory.ReadByte(at + uint32(len(out)))
		if !ok || c == 0 {
			return string(out)
		}
		out = append(out, c)
	}
}
