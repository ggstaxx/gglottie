package thorvg_test

import (
	"image"
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"github.com/ggstaxx/gglottie/thorvg"
)

// TestCorpus draws the files under GGLOTTIE_CORPUS, and compares what the
// two ways to run ThorVG draw where there is a library as well.
func TestCorpus(t *testing.T) {
	dir := os.Getenv("GGLOTTIE_CORPUS")
	if dir == "" {
		t.Skip("GGLOTTIE_CORPUS names no directory")
	}
	wasm := engine(t, thorvg.Options{})
	var native *thorvg.Engine
	if library := os.Getenv("GGLOTTIE_THORVG_LIBRARY"); library != "" {
		native = engine(t, thorvg.Options{Library: library})
	}
	files, empty, worst := 0, 0, 0.0
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		a, err := wasm.Open(data)
		if err != nil {
			t.Errorf("%s: %v", path, err)
			return nil
		}
		defer a.Close()
		files++
		info, drew := a.Info(), false
		for _, part := range []float64{0, .37, .5, 1} {
			img := image.NewRGBA(image.Rect(0, 0, 160, 160))
			if err := a.Render(t.Context(), info.Frames*part, img); err != nil {
				t.Errorf("%s at %v: %v", path, part, err)
				return nil
			}
			for i := 3; i < len(img.Pix); i += 4 {
				drew = drew || img.Pix[i] != 0
			}
			if native == nil {
				continue
			}
			b, err := native.Open(data)
			if err != nil {
				t.Errorf("%s: native: %v", path, err)
				return nil
			}
			other := image.NewRGBA(img.Rect)
			err = b.Render(t.Context(), info.Frames*part, other)
			b.Close()
			if err != nil {
				t.Errorf("%s: native: %v", path, err)
				return nil
			}
			sum := 0.0
			for i := range img.Pix {
				sum += float64(max(img.Pix[i], other.Pix[i]) - min(img.Pix[i], other.Pix[i]))
			}
			mean := sum / float64(len(img.Pix))
			worst = max(worst, mean)
			if mean > 1 {
				t.Errorf("%s at %v: native differs by %.2f of 255", path, part, mean)
			}
		}
		if !drew {
			empty++
			t.Logf("%s: nothing drawn", path)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("%d files, %d of them empty; the ways differ by %.3f of 255 at most", files, empty, worst)
}
