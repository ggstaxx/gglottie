package lottietest

import (
	"context"
	"image"
	"image/color"
	"math"
	"slices"
	"sync"
	"testing"

	"github.com/ggstaxx/gglottie"
)

// Conformance checks that what open opens keeps the promises of
// gglottie.Animation.
func Conformance(t *testing.T, open func(data []byte) (gglottie.Animation, error)) {
	must := func(t *testing.T, data []byte) gglottie.Animation {
		t.Helper()
		a, err := open(data)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { a.Close() })
		return a
	}
	render := func(t *testing.T, a gglottie.Animation, frame float64, w, h int) *image.RGBA {
		t.Helper()
		img := image.NewRGBA(image.Rect(0, 0, w, h))
		if err := a.Render(t.Context(), frame, img); err != nil {
			t.Fatal(err)
		}
		return img
	}

	t.Run("info", func(t *testing.T) {
		info := must(t, []byte(Slide)).Info()
		if info.W != 100 || info.H != 50 || info.Frames != 30 || info.FrameRate != 30 {
			t.Errorf("info %+v", info)
		}
		want := []gglottie.Marker{{Name: "middle", Start: 10, End: 20}, {Name: "cue", Start: 25, End: 25}}
		if !slices.Equal(info.Markers, want) {
			t.Errorf("markers %v, want %v", info.Markers, want)
		}
	})
	t.Run("frames", func(t *testing.T) {
		a := must(t, []byte(Slide))
		for _, frame := range []float64{0, 1, 15, 7.5, 29, 3} {
			img := render(t, a, frame, 200, 100)
			if got, want := middle(img)/2, SlideX(frame); math.Abs(got-want) > .3 {
				t.Errorf("frame %v: the square is at %.2f, want %.2f", frame, got, want)
			}
		}
		// Kept within the animation.
		for frame, as := range map[float64]float64{-5: 0, 30: 29, 1e9: 29} {
			if got, want := middle(render(t, a, frame, 200, 100))/2, SlideX(as); math.Abs(got-want) > .3 {
				t.Errorf("frame %v: the square is at %.2f, want that of frame %v, %.2f", frame, got, as, want)
			}
		}
	})
	t.Run("sizes", func(t *testing.T) {
		a := must(t, []byte(Slide))
		for _, size := range []image.Point{{100, 50}, {400, 200}, {31, 77}, {1, 1}, {100, 50}} {
			img := render(t, a, 15, size.X, size.Y)
			if size.X < 20 {
				continue
			}
			if got, want := middle(img)/float64(size.X)*100, SlideX(15); math.Abs(got-want) > 1 {
				t.Errorf("%v: the square is at %.2f, want %.2f", size, got, want)
			}
			if got := img.RGBAAt(size.X/2, size.Y/2); !near(got, color.RGBA{R: 255, A: 255}) {
				t.Errorf("%v: the middle is %v, not red", size, got)
			}
			if got := img.RGBAAt(size.X-1, size.Y-1); got != (color.RGBA{}) {
				t.Errorf("%v: the corner is %v, not clear", size, got)
			}
		}
	})
	t.Run("part of an image", func(t *testing.T) {
		a := must(t, []byte(Slide))
		whole := image.NewRGBA(image.Rect(0, 0, 140, 90))
		for i := range whole.Pix {
			whole.Pix[i] = 7
		}
		part := whole.SubImage(image.Rect(20, 20, 120, 70)).(*image.RGBA)
		if err := a.Render(t.Context(), 15, part); err != nil {
			t.Fatal(err)
		}
		if got := whole.RGBAAt(70, 45); !near(got, color.RGBA{R: 255, A: 255}) {
			t.Errorf("the middle is %v, not red", got)
		}
		for y := range 90 {
			for x := range 140 {
				in := image.Pt(x, y).In(part.Rect)
				if got := whole.RGBAAt(x, y); !in && got != (color.RGBA{7, 7, 7, 7}) {
					t.Fatalf("%d,%d outside the part became %v", x, y, got)
				}
			}
		}
		if got := whole.RGBAAt(21, 21); got != (color.RGBA{}) {
			t.Errorf("what was in the part is left, %v", got)
		}
	})
	t.Run("containers", func(t *testing.T) {
		for name, data := range map[string][]byte{
			"embedded": []byte(Picture()), "v1": Archive(1), "v2": Archive(2), "tgs": Gzip(Picture()),
		} {
			img := render(t, must(t, data), 0, 40, 40)
			if got := img.RGBAAt(20, 20); !near(got, Green) {
				t.Errorf("%s: the image is %v, not green", name, got)
			}
		}
	})
	t.Run("not an animation", func(t *testing.T) {
		for _, data := range []string{"", "{}", "hello", `{"v":"5","layers":[]}`, Slide[:300], "PK\x03\x04", "\x1f\x8b"} {
			if a, err := open([]byte(data)); err == nil {
				t.Errorf("%.20q opened", data)
				a.Close()
			}
		}
		must(t, []byte(Slide)) // and the engine goes on
	})
	t.Run("ended context", func(t *testing.T) {
		a := must(t, []byte(Slide))
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		if err := a.Render(ctx, 0, image.NewRGBA(image.Rect(0, 0, 9, 9))); err != context.Canceled {
			t.Errorf("error %v", err)
		}
		render(t, a, 0, 9, 9)
	})
	t.Run("at the same time", func(t *testing.T) {
		shared := must(t, []byte(Slide))
		var wg sync.WaitGroup
		for i := range 6 {
			wg.Go(func() {
				own, err := open([]byte(Slide))
				if err != nil {
					t.Error(err)
					return
				}
				defer own.Close()
				for n := range 20 {
					frame := float64((i*7 + n) % 30)
					for _, a := range []gglottie.Animation{own, shared} {
						img := image.NewRGBA(image.Rect(0, 0, 100+10*i, 50))
						if err := a.Render(t.Context(), frame, img); err != nil {
							t.Error(err)
							return
						}
						if got, want := middle(img)/float64(100+10*i)*100, SlideX(frame); math.Abs(got-want) > .6 {
							t.Errorf("frame %v: at %.2f, want %.2f", frame, got, want)
						}
					}
				}
			})
		}
		wg.Wait()
	})
	t.Run("closed", func(t *testing.T) {
		a := must(t, []byte(Slide))
		for range 2 {
			if err := a.Close(); err != nil {
				t.Error(err)
			}
		}
		if err := a.Render(t.Context(), 0, image.NewRGBA(image.Rect(0, 0, 9, 9))); err == nil {
			t.Error("a closed animation drew")
		}
	})
}

// middle is the middle, across, of what is drawn in img, by its weight.
func middle(img *image.RGBA) float64 {
	var sum, at float64
	b := img.Bounds()
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			a := float64(img.RGBAAt(x, y).A)
			sum += a
			at += a * (float64(x-b.Min.X) + .5)
		}
	}
	return at / sum
}

func near(a, b color.RGBA) bool {
	d := func(x, y uint8) bool { return max(x, y)-min(x, y) < 4 }
	return d(a.R, b.R) && d(a.G, b.G) && d(a.B, b.B) && d(a.A, b.A)
}
