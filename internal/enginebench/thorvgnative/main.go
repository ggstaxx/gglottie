package main

import (
	"flag"
	"fmt"
	"image"
	"os"

	tvg "github.com/pekim/thorvg"

	"github.com/ggstaxx/gglottie/internal/enginebench/harness"
)

type anim struct {
	a      tvg.Animation
	c      tvg.Canvas
	p      tvg.Picture
	frames int
	size   int
}

func (a *anim) Frames() int { return a.frames }
func (a *anim) Draw(n int) error {
	// SetFrame refuses a frame the picture is already at.
	_ = a.a.SetFrame(float32(n))
	if err := a.c.Update(a.p); err != nil {
		return err
	}
	if err := a.c.Draw(true); err != nil {
		return err
	}
	return a.c.Sync()
}
func (a *anim) Image() *image.RGBA {
	return &image.RGBA{Pix: a.c.Buffer(), Stride: 4 * a.size, Rect: image.Rect(0, 0, a.size, a.size)}
}
func (a *anim) Close() { _ = a.c.Destroy() }

func main() {
	flag.Parse()
	if err := tvg.EngineInit(0); err != nil {
		panic(err)
	}
	_, _, _, v, _, _ := tvg.Version()
	fmt.Fprintln(os.Stderr, "thorvg", v)
	harness.Run("thorvg-native", func(data []byte, size int) (harness.Anim, error) {
		a := &anim{a: tvg.AnimationNew(), size: size}
		p := a.a.GetPicture()
		a.p = p
		if err := p.LoadData(data, "lottie+json", ""); err != nil {
			return nil, err
		}
		if err := p.SetSize(float32(size), float32(size)); err != nil {
			return nil, err
		}
		n, err := a.a.GetTotalFrame()
		if err != nil {
			return nil, err
		}
		a.frames = int(n)
		a.c = tvg.SwCanvasCreate(tvg.ENGINE_OPTION_DEFAULT)
		if err := a.c.SwSetTarget(uint(size), uint(size), uint(size), tvg.COLORSPACE_ABGR8888); err != nil {
			return nil, err
		}
		return a, a.c.Add(p)
	})
}
