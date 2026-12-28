// Command lottiego needs a display: run it under Xvfb. It times the thread
// that calls Draw, which leaves out submitting the draw calls and what the
// GPU does. -flush times the whole process with those, which under a software
// GL says nothing of a real GPU.
package main

import (
	"bytes"
	"flag"
	"image"
	"os"
	"runtime"

	"github.com/hajimehoshi/ebiten/v2"
	lottie "github.com/shibukawa/lottie-go"
	"golang.org/x/sys/unix"

	"github.com/ggstaxx/gglottie/internal/enginebench/harness"
)

var flush = flag.Bool("flush", false, "time the GPU's share too")

type anim struct {
	a    *lottie.Animation
	p    *lottie.Player
	dst  *ebiten.Image
	opts lottie.DrawOptions
}

func (a *anim) Frames() int { return int(a.a.Duration().Seconds()*a.a.FrameRate() + .5) }
func (a *anim) Draw(n int) error {
	a.dst.Clear()
	a.p.SetFrame(float64(n))
	a.p.Draw(a.dst, &a.opts)
	if *flush {
		a.dst.At(0, 0)
	}
	return nil
}
func (a *anim) Image() *image.RGBA {
	out := image.NewRGBA(a.dst.Bounds())
	a.dst.ReadPixels(out.Pix)
	return out
}
func (a *anim) Close() { a.dst.Deallocate() }

func load(data []byte, size int) (harness.Anim, error) {
	an, err := lottie.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	a := &anim{a: an, p: an.NewPlayer(), dst: ebiten.NewImage(size, size)}
	a.p.SetSnapshotCache(false)
	w, h := an.Size()
	a.opts.GeoM.Scale(float64(size)/float64(w), float64(size)/float64(h))
	for _, u := range an.UnsupportedFeatures() {
		os.Stderr.WriteString("unsupported: " + u + "\n")
	}
	return a, nil
}

type game struct {
	files []string
	size  int
}

func (g *game) Update() error {
	if len(g.files) == 0 {
		return ebiten.Termination
	}
	return nil
}
func (g *game) Layout(int, int) (int, int) { return 64, 64 }
func (g *game) Draw(*ebiten.Image) {
	if len(g.files) == 0 {
		return
	}
	engine := "lottie-go"
	if *flush {
		engine = "lottie-go+gl"
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	harness.RunOne(engine, g.files[0], harness.Sizes[g.size], load)
	if g.size++; g.size == len(harness.Sizes) {
		g.size, g.files = 0, g.files[1:]
	}
}

func main() {
	flag.Parse()
	if !*flush {
		harness.Clock = unix.CLOCK_THREAD_CPUTIME_ID
		harness.Settle = func(a harness.Anim) { a.(*anim).dst.At(0, 0) }
	}
	ebiten.SetVsyncEnabled(false)
	if err := ebiten.RunGame(&game{files: harness.Files()}); err != nil {
		panic(err)
	}
}
