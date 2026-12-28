package thorvg_test

import (
	"context"
	"errors"
	"image"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/ggstaxx/gglottie/internal/lottietest"
	"github.com/ggstaxx/gglottie/thorvg"
)

// engine is a new WebAssembly engine, compiled once for all the tests.
func engine(tb testing.TB, o thorvg.Options) *thorvg.Engine {
	tb.Helper()
	if o.Library == "" {
		o.CacheDir = cache
	}
	e, err := thorvg.New(o)
	if err != nil {
		tb.Fatal(err)
	}
	tb.Cleanup(func() {
		if err := e.Close(); err != nil {
			tb.Error(err)
		}
	})
	return e
}

var cache string

func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "gglottie")
	if err != nil {
		panic(err)
	}
	cache = dir
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}

func TestWebAssembly(t *testing.T) {
	lottietest.Conformance(t, engine(t, thorvg.Options{}).Open)
}

func TestNative(t *testing.T) {
	library := os.Getenv("GGLOTTIE_THORVG_LIBRARY")
	if library == "" {
		t.Skip("GGLOTTIE_THORVG_LIBRARY names no library")
	}
	lottietest.Conformance(t, engine(t, thorvg.Options{Library: library, Quality: 80}).Open)
}

// An expression without end is stopped with its context, and takes only its
// own animation with it.
func TestEndlessExpression(t *testing.T) {
	e := engine(t, thorvg.Options{})
	good, err := e.Open([]byte(lottietest.Slide))
	if err != nil {
		t.Fatal(err)
	}
	img := image.NewRGBA(image.Rect(0, 0, 100, 50))
	// JSON writes a key in more ways than one.
	for _, key := range []string{`"x":`, "\"x\" \r\n\t: ", `"\u0078":`} {
		bad, err := e.Open([]byte(strings.Replace(lottietest.Endless, `"x":`, key, 1)))
		if err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
		err = bad.Render(ctx, 0, img)
		cancel()
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("%q: error %v", key, err)
		}
		if err := bad.Render(t.Context(), 1, img); err == nil {
			t.Error("a stopped animation drew")
		}
	}
	if err := good.Render(t.Context(), 0, img); err != nil {
		t.Error(err)
	}
}

func TestEngineClose(t *testing.T) {
	e, err := thorvg.New(thorvg.Options{CacheDir: cache})
	if err != nil {
		t.Fatal(err)
	}
	a, err := e.Open([]byte(lottietest.Slide))
	if err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := e.Close(); err != nil {
			t.Error(err)
		}
	}
	if err := a.Render(t.Context(), 0, image.NewRGBA(image.Rect(0, 0, 9, 9))); err == nil {
		t.Error("an animation outlived its engine")
	}
	if _, err := e.Open([]byte(lottietest.Slide)); err == nil {
		t.Error("a closed engine opened an animation")
	}
	if err := a.Close(); err != nil {
		t.Error(err)
	}
}

func TestOptions(t *testing.T) {
	for _, o := range []thorvg.Options{{Quality: 101}, {Quality: -1}, {Library: "/no/such/library"}} {
		if e, err := thorvg.New(o); err == nil {
			t.Errorf("%+v started", o)
			e.Close()
		}
	}
}

func benchmark(b *testing.B, o thorvg.Options, file string) {
	data := []byte(lottietest.Slide)
	if file != "" {
		var err error
		if data, err = os.ReadFile(file); err != nil {
			b.Fatal(err)
		}
	}
	e := engine(b, o)
	b.Run("open", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			a, err := e.Open(data)
			if err != nil {
				b.Fatal(err)
			}
			a.Close()
		}
	})
	a, err := e.Open(data)
	if err != nil {
		b.Fatal(err)
	}
	b.Run("render", func(b *testing.B) {
		b.ReportAllocs()
		info := a.Info()
		img := image.NewRGBA(image.Rect(0, 0, 320, int(320*info.H/info.W)))
		for i := 0; b.Loop(); i++ {
			if err := a.Render(context.Background(), float64(i%int(info.Frames)), img); err != nil {
				b.Fatal(err)
			}
		}
	})
}

// GGLOTTIE_BENCH names the file to draw, in place of a small one.
func BenchmarkWebAssembly(b *testing.B) {
	benchmark(b, thorvg.Options{}, os.Getenv("GGLOTTIE_BENCH"))
}

func BenchmarkNative(b *testing.B) {
	library := os.Getenv("GGLOTTIE_THORVG_LIBRARY")
	if library == "" {
		b.Skip("GGLOTTIE_THORVG_LIBRARY names no library")
	}
	benchmark(b, thorvg.Options{Library: library}, os.Getenv("GGLOTTIE_BENCH"))
}
