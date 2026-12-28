//go:build (linux || darwin || windows) && !android && !ios && (amd64 || arm64)

package native

import (
	"errors"
	"fmt"
	"path/filepath"
	"runtime"
	"sync"
	"unsafe"

	"github.com/ebitengine/purego"
)

// Lib is the part of ThorVG's C API that is called. Its functions are to be
// called in Do alone.
type Lib struct {
	EngineInit    func(threads uint32) uint32
	EngineVersion func(major, minor, micro *uint32, version *unsafe.Pointer) uint32

	CanvasCreate    func(option int32) uintptr
	CanvasSetTarget func(canvas uintptr, pixels *byte, stride, w, h uint32, colorspace int32) uint32
	CanvasDestroy   func(canvas uintptr) uint32
	CanvasAdd       func(canvas, paint uintptr) uint32
	CanvasUpdate    func(canvas uintptr) uint32
	CanvasDraw      func(canvas uintptr, clear bool) uint32
	CanvasSync      func(canvas uintptr) uint32

	PictureLoadData func(picture uintptr, data *byte, size uint32, mimetype string, rpath uintptr, copy bool) uint32
	PictureSetSize  func(picture uintptr, w, h float32) uint32
	PictureGetSize  func(picture uintptr, w, h *float32) uint32
	FontLoadData    func(name string, data *byte, size uint32, mimetype uintptr, copy bool) uint32

	AnimationNew           func() uintptr
	AnimationSetFrame      func(animation uintptr, frame float32) uint32
	AnimationGetPicture    func(animation uintptr) uintptr
	AnimationGetTotalFrame func(animation uintptr, frames *float32) uint32
	AnimationGetDuration   func(animation uintptr, seconds *float32) uint32
	AnimationDel           func(animation uintptr) uint32
	AnimationSetQuality    func(animation uintptr, quality uint8) uint32
	MarkersCount           func(animation uintptr, count *uint32) uint32
	MarkerInfo             func(animation uintptr, index uint32, name *unsafe.Pointer, begin, end *float32) uint32
}

var (
	// mu guards what follows it.
	mu sync.Mutex
	// thorvg is the library loaded, from loadedFrom. A process has one, and
	// keeps it: ThorVG holds its state in globals.
	thorvg     *Lib
	loadedFrom string
	// work is what the library's thread is given to do.
	work chan func()
)

// Do runs fn on the one thread the library is called from, and waits for
// it. ThorVG keeps a script engine for every thread it is called on, and
// goroutines move between threads.
func (l *Lib) Do(fn func()) {
	done := make(chan struct{})
	work <- func() {
		defer close(done)
		fn()
	}
	<-done
}

// Open loads and starts the library at path, or returns the one already
// started from it.
func Open(path string) (*Lib, error) {
	mu.Lock()
	defer mu.Unlock()
	// The same file, however it is named.
	if abs, err := filepath.Abs(path); err == nil {
		path = abs
		if real, err := filepath.EvalSymlinks(abs); err == nil {
			path = real
		}
	}
	if thorvg != nil {
		if path != loadedFrom {
			return nil, fmt.Errorf("ThorVG is loaded from %s already", loadedFrom)
		}
		return thorvg, nil
	}
	handle, err := dlopen(path)
	if err != nil {
		return nil, err
	}
	l := &Lib{}
	if err := bind(handle, l); err != nil {
		dlclose(handle)
		return nil, err
	}
	var major, minor, micro uint32
	var version unsafe.Pointer
	if l.EngineVersion(&major, &minor, &micro, &version); major != 1 || minor < 1 {
		dlclose(handle)
		return nil, fmt.Errorf("%s is ThorVG %d.%d.%d, and 1.1 or a later 1 is needed", path, major, minor, micro)
	}
	work = make(chan func())
	go func() {
		runtime.LockOSThread()
		for fn := range work {
			fn()
		}
	}()
	// No threads of its own: animations are drawn on the one above.
	var r uint32
	l.Do(func() { r = l.EngineInit(0) })
	if r != 0 {
		close(work)
		dlclose(handle)
		return nil, errors.New("ThorVG does not start")
	}
	thorvg, loadedFrom = l, path
	return l, nil
}

// bind binds every function of l to its symbol.
func bind(handle uintptr, l *Lib) error {
	var errs []error
	for _, f := range []struct {
		fn   any
		name string
	}{
		{&l.EngineInit, "tvg_engine_init"},
		{&l.EngineVersion, "tvg_engine_version"},
		{&l.CanvasCreate, "tvg_swcanvas_create"},
		{&l.CanvasSetTarget, "tvg_swcanvas_set_target"},
		{&l.CanvasDestroy, "tvg_canvas_destroy"},
		{&l.CanvasAdd, "tvg_canvas_add"},
		{&l.CanvasUpdate, "tvg_canvas_update"},
		{&l.CanvasDraw, "tvg_canvas_draw"},
		{&l.CanvasSync, "tvg_canvas_sync"},
		{&l.PictureLoadData, "tvg_picture_load_data"},
		{&l.PictureSetSize, "tvg_picture_set_size"},
		{&l.PictureGetSize, "tvg_picture_get_size"},
		{&l.FontLoadData, "tvg_font_load_data"},
		{&l.AnimationNew, "tvg_lottie_animation_new"},
		{&l.AnimationSetFrame, "tvg_animation_set_frame"},
		{&l.AnimationGetPicture, "tvg_animation_get_picture"},
		{&l.AnimationGetTotalFrame, "tvg_animation_get_total_frame"},
		{&l.AnimationGetDuration, "tvg_animation_get_duration"},
		{&l.AnimationDel, "tvg_animation_del"},
		{&l.AnimationSetQuality, "tvg_lottie_animation_set_quality"},
		{&l.MarkersCount, "tvg_lottie_animation_get_markers_cnt"},
		{&l.MarkerInfo, "tvg_lottie_animation_get_marker_info"},
	} {
		addr, err := dlsym(handle, f.name)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		purego.RegisterFunc(f.fn, addr)
	}
	return errors.Join(errs...)
}

// Text reads a C string.
func Text(p unsafe.Pointer) string {
	if p == nil {
		return ""
	}
	n := 0
	for *(*byte)(unsafe.Add(p, n)) != 0 {
		n++
	}
	return string(unsafe.Slice((*byte)(p), n))
}
