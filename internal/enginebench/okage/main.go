package main

import (
	"flag"
	"image"

	"github.com/xo/okage"
	"github.com/xo/okage/lottie"

	"github.com/ggstaxx/gglottie/internal/enginebench/harness"
)

type anim struct {
	c    *lottie.Composition
	r    *lottie.Renderer
	pm   *okage.Pixmap
	m    okage.PixmapMut
	sink *lottie.PixmapSink
	size int
}

func (a *anim) Frames() int { return a.c.FrameCount() }
func (a *anim) Draw(n int) error {
	clear(a.pm.DataMut())
	s := lottie.AffineScaleNonUniform(float64(a.size)/float64(a.c.Width), float64(a.size)/float64(a.c.Height))
	return a.r.Append(a.c, a.c.Frames[0]+float64(n), s, 1, a.sink)
}
func (a *anim) Image() *image.RGBA { return a.pm.AsRGBA() }
func (a *anim) Close()             {}

func main() {
	flag.Parse()
	harness.Run("okage", func(data []byte, size int) (harness.Anim, error) {
		c, err := lottie.Load(data)
		if err != nil {
			return nil, err
		}
		pm, _ := okage.NewPixmap(uint32(size), uint32(size))
		a := &anim{c: c, r: lottie.NewRenderer(), pm: pm, m: pm.AsMut(), size: size}
		a.sink = lottie.NewPixmapSink(&a.m)
		return a, nil
	})
}
