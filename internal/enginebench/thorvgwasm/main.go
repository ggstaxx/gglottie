package main

import (
	"context"
	"flag"
	"image"
	"image/draw"

	"github.com/xo/lottie"

	"github.com/ggstaxx/gglottie/internal/enginebench/harness"
)

var ctx = context.Background()

type anim struct {
	a   *lottie.Animation
	img *image.NRGBA
}

func (a *anim) Frames() int { return int(a.a.TotalFrames()) }
func (a *anim) Draw(n int) (err error) {
	a.img, err = a.a.Frame(ctx, float32(n))
	return err
}
func (a *anim) Image() *image.RGBA {
	out := image.NewRGBA(a.img.Bounds())
	draw.Draw(out, out.Bounds(), a.img, image.Point{}, draw.Src)
	return out
}
func (a *anim) Close() { a.a.Close(ctx) }

func main() {
	flag.Parse()
	r, err := lottie.New(ctx)
	if err != nil {
		panic(err)
	}
	harness.Run("thorvg-wasm", func(data []byte, size int) (harness.Anim, error) {
		a, err := r.Load(ctx, data, lottie.Options{Width: size, Height: size})
		if err != nil {
			return nil, err
		}
		return &anim{a: a}, nil
	})
}
