//go:build (linux || darwin || windows) && !android && !ios && (amd64 || arm64)

package thorvg

import (
	"context"
	"errors"
	"fmt"
	"runtime"
	"unsafe"

	"github.com/ggstaxx/gglottie"
	"github.com/ggstaxx/gglottie/thorvg/internal/native"
)

// library runs a native ThorVG.
type library struct {
	lib     *native.Lib
	quality int
}

func newNative(o Options) (backend, error) {
	lib, err := native.Open(o.Library)
	if err != nil {
		return nil, err
	}
	b := &library{lib: lib, quality: o.Quality}
	for _, f := range o.Fonts {
		if len(f.Data) == 0 {
			return nil, fmt.Errorf("font %q: no data", f.Name)
		}
		var r uint32
		// Fonts are the library's, not an engine's, and stay with it.
		lib.Do(func() { r = lib.FontLoadData(f.Name, &f.Data[0], uint32(len(f.Data)), 0, true) })
		if err := result(r).err(); err != nil {
			return nil, fmt.Errorf("font %q: %w", f.Name, err)
		}
	}
	return b, nil
}

// close leaves the library loaded, for the next engine.
func (b *library) close() error { return nil }

// drawing is an animation in the native library, with a canvas of its own.
type drawing struct {
	lib                        *native.Lib
	animation, picture, canvas uintptr

	// pixels is where the canvas draws, w by h, pinned for as long.
	pixels []byte
	pinned runtime.Pinner
	w, h   int
	// drawn says pixels holds frame.
	drawn bool
	frame float32
}

func (b *library) load(json []byte) (player, gglottie.Info, error) {
	p := &drawing{lib: b.lib}
	var about gglottie.Info
	var err error
	b.lib.Do(func() {
		if about, err = p.open(json, b.quality); err != nil {
			p.free()
		}
	})
	if err != nil {
		return nil, gglottie.Info{}, err
	}
	return p, about, nil
}

// open loads the file. Like the methods after it, it runs in Do.
func (p *drawing) open(json []byte, quality int) (gglottie.Info, error) {
	none, l := gglottie.Info{}, p.lib
	if p.animation = l.AnimationNew(); p.animation == 0 {
		return none, errors.New("ThorVG was built without its Lottie loader")
	}
	p.picture = l.AnimationGetPicture(p.animation)
	if err := result(l.PictureLoadData(p.picture, &json[0], uint32(len(json)), "lottie+json", 0, true)).err(); err != nil {
		return none, err
	}
	var w, h, frames, seconds float32
	for _, r := range []uint32{
		l.PictureGetSize(p.picture, &w, &h),
		l.AnimationGetTotalFrame(p.animation, &frames),
		l.AnimationGetDuration(p.animation, &seconds),
	} {
		if err := result(r).err(); err != nil {
			return none, err
		}
	}
	about, err := info(w, h, frames, seconds)
	if err != nil {
		return none, err
	}
	var count uint32
	if err := result(l.MarkersCount(p.animation, &count)).err(); err != nil {
		return none, err
	}
	for i := range count {
		var name unsafe.Pointer
		var begin, end float32
		if err := result(l.MarkerInfo(p.animation, i, &name, &begin, &end)).err(); err != nil {
			return none, err
		}
		about.Markers = append(about.Markers, marker(native.Text(name), begin, end))
	}
	if quality > 0 {
		if err := result(l.AnimationSetQuality(p.animation, uint8(quality))).err(); err != nil {
			return none, err
		}
	}
	if p.canvas = l.CanvasCreate(1); p.canvas == 0 {
		return none, errors.New("ThorVG was built without its CPU engine")
	}
	return about, result(l.CanvasAdd(p.canvas, p.picture)).err()
}

func (p *drawing) render(ctx context.Context, frame float32, w, h int, dst []byte, stride int) (err error) {
	p.lib.Do(func() {
		// The wait for the library's thread may have been long.
		if err = ctx.Err(); err == nil {
			err = p.draw(frame, w, h)
		}
	})
	if err != nil {
		return err
	}
	copyRows(dst, stride, p.pixels, w, h)
	return nil
}

func (p *drawing) draw(frame float32, w, h int) error {
	l := p.lib
	if w != p.w || h != p.h {
		p.drawn = false
		pixels := make([]byte, 4*w*h)
		var pinned runtime.Pinner
		pinned.Pin(&pixels[0])
		const abgr8888 = 0 // premultiplied, and RGBA in memory
		if err := result(l.CanvasSetTarget(p.canvas, &pixels[0], uint32(w), uint32(w), uint32(h), abgr8888)).err(); err != nil {
			pinned.Unpin()
			return err
		}
		p.pinned.Unpin()
		p.pixels, p.pinned, p.w, p.h = pixels, pinned, w, h
		if err := result(l.PictureSetSize(p.picture, float32(w), float32(h))).err(); err != nil {
			return err
		}
	}
	if p.drawn && frame == p.frame {
		return nil
	}
	p.drawn = false
	// ThorVG refuses the frame it is at already, or as good as at.
	if r := result(l.AnimationSetFrame(p.animation, frame)); r != success && r != insufficientCondition {
		return r
	}
	for _, r := range []func() uint32{
		func() uint32 { return l.CanvasUpdate(p.canvas) },
		func() uint32 { return l.CanvasDraw(p.canvas, true) },
		func() uint32 { return l.CanvasSync(p.canvas) },
	} {
		if err := result(r()).err(); err != nil {
			return err
		}
	}
	p.drawn, p.frame = true, frame
	return nil
}

func (p *drawing) close() error {
	p.lib.Do(p.free)
	return nil
}

func (p *drawing) free() {
	// The canvas lets go of the picture, which is the animation's.
	if p.canvas != 0 {
		p.lib.CanvasDestroy(p.canvas)
	}
	if p.animation != 0 {
		p.lib.AnimationDel(p.animation)
	}
	p.canvas, p.animation = 0, 0
	p.pinned.Unpin()
}
