// Package thorvg plays Lottie animations with ThorVG, compiled to
// WebAssembly and run in the process by wazero: no cgo and no library to
// install. An application that ships a ThorVG library may run it natively
// instead, with Options.Library.
//
// The WebAssembly engine runs each animation in an instance of its own, a
// few megabytes each. They are drawn side by side, and a damaged file ends
// its own animation and nothing else.
package thorvg

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"math"
	"sync"

	"github.com/ggstaxx/gglottie"
)

// Options configure an Engine.
type Options struct {
	// CacheDir is a directory to keep the compiled engine in, so that only
	// the first start on a machine compiles it. Empty compiles on every
	// start, which takes around a second.
	CacheDir string

	// Fonts are for text whose characters the file does not carry as
	// shapes. A layer takes the font of its name, or any when none has it.
	// Each animation holds a copy of them all, so leave out what the
	// files do not need.
	Fonts []Font

	// Quality is how finely blurs and shadows are drawn, from 1, the
	// fastest, to 100. Zero is ThorVG's own, 50.
	Quality int

	// Library is the path of a ThorVG 1.1 or later shared library with the
	// C API, such as libthorvg-1.so.1, to run natively instead of the
	// WebAssembly build. Empty runs WebAssembly, which needs nothing
	// installed. It is run on Linux, macOS and Windows, on amd64 and
	// arm64.
	//
	// A native ThorVG starts at once and draws a few times as fast, but
	// the application must ship the library for each system it runs on, and
	// a file that crashes ThorVG crashes the application with it: it runs
	// in no sandbox. Which images and expressions it draws depends on how
	// it was built. A process loads one library, and keeps it loaded: an
	// Engine for another path fails. Native animations are drawn one at a
	// time. CacheDir is not used.
	Library string
}

// Font is a TrueType or OpenType font.
type Font struct {
	// Name is the name files call it by, such as "Roboto-Bold".
	Name string
	Data []byte
}

// Engine opens animations. Make one for the application, not one for each
// animation: starting it is the expensive part.
type Engine struct {
	mu      sync.Mutex
	backend backend
	open    map[*animation]struct{}
}

// backend is how ThorVG is run.
type backend interface {
	// load opens a file, whose bytes it does not keep.
	load(json []byte) (player, gglottie.Info, error)
	close() error
}

// player is one animation in a backend. Its methods are not called at the
// same time.
type player interface {
	// render draws frame w by h pixels and copies them to dst, whose rows
	// are stride bytes apart.
	render(ctx context.Context, frame float32, w, h int, dst []byte, stride int) error
	close() error
}

var errClosed = errors.New("gglottie/thorvg: closed")

// maxSide bounds the pictures drawn, well past any screen.
const maxSide = 8192

// New starts an engine. It blocks while the module is compiled or read
// from the cache, so an application starts it on a worker.
func New(o Options) (*Engine, error) {
	if o.Quality < 0 || o.Quality > 100 {
		return nil, fmt.Errorf("gglottie/thorvg: quality %d is not within 0 and 100", o.Quality)
	}
	start := newWasm
	if o.Library != "" {
		start = newNative
	}
	b, err := start(o)
	if err != nil {
		return nil, fmt.Errorf("gglottie/thorvg: %w", err)
	}
	return &Engine{backend: b, open: map[*animation]struct{}{}}, nil
}

// Open opens an animation: Lottie JSON, a .lottie archive or a .tgs
// sticker. It parses the whole of it, so call it on a worker. data is not
// kept.
func (e *Engine) Open(data []byte) (gglottie.Animation, error) {
	file, err := gglottie.Unpack(data)
	if err != nil {
		return nil, err
	}
	e.mu.Lock()
	b := e.backend
	e.mu.Unlock()
	if b == nil {
		return nil, errClosed
	}
	p, info, err := b.load(file)
	if err != nil {
		return nil, fmt.Errorf("gglottie/thorvg: %w", err)
	}
	fromStart(info, file)
	a := &animation{engine: e, player: p, info: info}
	e.mu.Lock()
	closed := e.backend == nil
	if !closed {
		e.open[a] = struct{}{}
	}
	e.mu.Unlock()
	if closed {
		p.close()
		return nil, errClosed
	}
	return a, nil
}

// Close stops the engine and closes the animations it opened.
func (e *Engine) Close() error {
	e.mu.Lock()
	b, open := e.backend, e.open
	e.backend, e.open = nil, nil
	e.mu.Unlock()
	if b == nil {
		return nil
	}
	var errs []error
	for a := range open {
		errs = append(errs, a.Close())
	}
	return errors.Join(append(errs, b.close())...)
}

type animation struct {
	engine *Engine
	info   gglottie.Info

	mu     sync.Mutex
	player player // nil once closed
}

// fromStart counts the markers from the start of the animation. ThorVG
// leaves them as the file has them, counted from a frame 0 that may come
// before it.
func fromStart(info gglottie.Info, file []byte) {
	if len(info.Markers) == 0 {
		return
	}
	var composition struct {
		Start float64 `json:"ip"`
	}
	// What ThorVG could read and this cannot is taken to start at 0.
	_ = json.Unmarshal(file, &composition)
	for i, m := range info.Markers {
		within := func(v float64) float64 { return max(min(v-composition.Start, info.Frames), 0) }
		info.Markers[i].Start, info.Markers[i].End = within(m.Start), within(m.End)
	}
}

func (a *animation) Info() gglottie.Info { return a.info }

func (a *animation) Render(ctx context.Context, frame float64, dst *image.RGBA) error {
	size := dst.Rect.Size()
	if size.X <= 0 || size.Y <= 0 {
		return nil
	}
	if size.X > maxSide || size.Y > maxSide {
		return fmt.Errorf("gglottie/thorvg: %dx%d pixels are too many", size.X, size.Y)
	}
	if math.IsNaN(frame) {
		return errors.New("gglottie/thorvg: the frame is not a number")
	}
	// The end is no frame: past the last one there is nothing to draw.
	frame = max(min(frame, math.Ceil(a.info.Frames)-1), 0)
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.player == nil {
		return errClosed
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	pix := dst.Pix[dst.PixOffset(dst.Rect.Min.X, dst.Rect.Min.Y):]
	if err := a.player.render(ctx, float32(frame), size.X, size.Y, pix, dst.Stride); err != nil {
		return fmt.Errorf("gglottie/thorvg: %w", err)
	}
	return nil
}

func (a *animation) Close() error {
	a.engine.mu.Lock()
	delete(a.engine.open, a)
	a.engine.mu.Unlock()
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.player == nil {
		return nil
	}
	p := a.player
	a.player = nil
	if err := p.close(); err != nil {
		return fmt.Errorf("gglottie/thorvg: %w", err)
	}
	return nil
}

// copyRows copies h rows of w pixels, packed in src, to rows of dst stride
// bytes apart.
func copyRows(dst []byte, stride int, src []byte, w, h int) {
	if stride == 4*w {
		copy(dst, src[:4*w*h])
		return
	}
	for y := range h {
		copy(dst[y*stride:y*stride+4*w], src[4*w*y:])
	}
}

// info checks what a file says of itself, where ThorVG lets anything by.
func info(w, h, frames, seconds float32) (gglottie.Info, error) {
	for _, v := range []float32{w, h, frames, seconds} {
		if !(v > 0) || math.IsInf(float64(v), 0) {
			return gglottie.Info{}, errors.New("the animation has no size or no length")
		}
	}
	// ThorVG gives the length in place of the rate, which is a round
	// number in nearly every file.
	rate := float64(frames) / float64(seconds)
	return gglottie.Info{
		W: float64(w), H: float64(h),
		Frames:    float64(frames),
		FrameRate: math.Round(rate*1000) / 1000,
	}, nil
}
