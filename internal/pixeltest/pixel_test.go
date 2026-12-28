// Package pixeltest looks at what lottieview paints. Its tests need an
// OpenGL or Metal that draws, and are run where GGLOTTIE_PIXELS is set.
package pixeltest

import (
	"context"
	"errors"
	"fmt"
	"image"
	"image/color"
	"math"
	"os"
	"testing"
	"time"

	"github.com/ggstaxx/gglottie"
	"github.com/ggstaxx/gglottie/internal/lottietest"
	"github.com/ggstaxx/gglottie/lottieview"
	"github.com/ggstaxx/gglottie/thorvg"
	"github.com/ironpark/ggui"
	"github.com/ironpark/ggui/dev/uitest"
)

func TestMain(m *testing.M) {
	if os.Getenv("GGLOTTIE_PIXELS") == "" {
		fmt.Println("GGLOTTIE_PIXELS is not set")
		return
	}
	uitest.Main(m)
}

func open(t *testing.T) gglottie.Animation {
	t.Helper()
	e, err := thorvg.New(thorvg.Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { e.Close() })
	a, err := e.Open([]byte(lottietest.Slide))
	if err != nil {
		t.Fatal(err)
	}
	return a
}

// wait renders until ok says that what is painted is what it waits for.
func wait(t *testing.T, p *ggui.Probe, size ggui.Size, scale float64, what string, ok func(*image.RGBA) bool) {
	t.Helper()
	var img *image.RGBA
	// Long enough for the engine to be compiled on a busy machine.
	for start := time.Now(); time.Since(start) < 20*time.Second; {
		if img = uitest.Render(p, size, scale); ok(img) {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Errorf("never painted: %s", what)
}

func red(img *image.RGBA, x, y int) bool {
	c := img.RGBAAt(x, y)
	return c.R > 250 && c.G < 5 && c.A > 250
}

// squareAt says that the middle of the square is at x, in the units of
// the animation, drawn from origin at scale.
func squareAt(x, scale float64, origin image.Point) func(*image.RGBA) bool {
	return func(img *image.RGBA) bool {
		at := func(dx float64) int { return origin.X + int(math.Floor((x+dx)*scale)) }
		y := origin.Y + int(25*scale)
		return red(img, at(-8), y) && red(img, at(8), y) &&
			img.RGBAAt(at(-12), y) == (color.RGBA{}) && img.RGBAAt(at(12), y) == (color.RGBA{})
	}
}

func TestPaints(t *testing.T) {
	size := ggui.Sz(100, 50)
	a := lottieview.New(open(t), lottieview.Options{Paused: true})
	p := ggui.NewProbe(a.View(), size)
	defer p.Close()
	seek := func(frame float64) {
		p.Do(func(u ggui.UI) { a.Seek(u, a.Animation().Info().TimeAt(frame)) })
	}
	seek(15)
	wait(t, p, size, 1, "frame 15", squareAt(lottietest.SlideX(15), 1, image.Point{}))
	seek(24)
	wait(t, p, size, 1, "frame 24", squareAt(lottietest.SlideX(24), 1, image.Point{}))
	wait(t, p, size, 2, "a denser screen", squareAt(lottietest.SlideX(24), 2, image.Point{}))
	wait(t, p, ggui.Sz(100, 100), 1, "a taller box, in its middle", squareAt(lottietest.SlideX(24), 1, image.Pt(0, 25)))
}

func TestPlays(t *testing.T) {
	size := ggui.Sz(100, 50)
	a := lottieview.New(open(t), lottieview.Options{Loops: 1})
	p := ggui.NewProbe(a.View(), size)
	defer p.Close()
	uitest.Render(p, size, 1)
	last := squareAt(lottietest.SlideX(29), 1, image.Point{})
	wait(t, p, size, 1, "its last frame, at rest", func(img *image.RGBA) bool {
		return !p.Read(a.Playing()) && last(img)
	})
}

func TestGoesAway(t *testing.T) {
	size := ggui.Sz(100, 50)
	shown := ggui.State(true)
	p := ggui.NewProbe(ggui.If(shown, func() ggui.Widget {
		return lottieview.Load(func(context.Context) (gglottie.Animation, error) { return open(t), nil }, lottieview.Options{}, nil)
	}), size)
	defer p.Close()
	drawn := func(img *image.RGBA) bool {
		for i := 0; i < len(img.Pix); i += 4 {
			if img.Pix[i+3] != 0 {
				return true
			}
		}
		return false
	}
	wait(t, p, size, 1, "the animation", drawn)
	p.Set(shown, false)
	wait(t, p, size, 1, "nothing", func(img *image.RGBA) bool { return !drawn(img) })
}

type broken struct{ gglottie.Animation }

func (broken) Render(context.Context, float64, *image.RGBA) error { return errors.New("broken") }

func TestReportsOnce(t *testing.T) {
	size := ggui.Sz(100, 50)
	n := 0
	p := ggui.NewProbe(lottieview.New(broken{open(t)}, lottieview.Options{
		OnError: func(ggui.UI, error) { n++ },
	}).View(), size)
	defer p.Close()
	for range 30 {
		uitest.Render(p, size, 1)
		time.Sleep(3 * time.Millisecond)
	}
	if n != 1 {
		t.Errorf("reported %d times", n)
	}
}
