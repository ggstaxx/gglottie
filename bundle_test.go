package gglottie_test

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"math"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/ggstaxx/gglottie"
	"github.com/ggstaxx/gglottie/internal/lottietest"
)

func TestInfoTimes(t *testing.T) {
	for _, rate := range []float64{23.976, 29.97, 30, 60} {
		info := gglottie.Info{Frames: 100, FrameRate: rate}
		for frame := range 100 {
			if got := info.FrameAt(info.TimeAt(float64(frame))); got != float64(frame) {
				t.Errorf("at %v a second, frame %d comes back as %v", rate, frame, got)
			}
		}
		if got := info.FrameAt(info.Duration()); got != 99 {
			t.Errorf("the end shows frame %v", got)
		}
		if got := info.FrameAt(-time.Second); got != 0 {
			t.Errorf("before the start shows frame %v", got)
		}
	}
	// One that lasts part of a frame more shows that frame too.
	if got := (gglottie.Info{Frames: 1.5, FrameRate: 30}).FrameAt(time.Hour); got != 1 {
		t.Errorf("frame %v", got)
	}
	if d := (gglottie.Info{Frames: 9}).Duration(); d != 0 || math.Signbit(d.Seconds()) {
		t.Errorf("without a rate it lasts %v", d)
	}
}

func TestBundle(t *testing.T) {
	for _, version := range []int{1, 2} {
		b, err := gglottie.OpenBundle(lottietest.Archive(version))
		if err != nil {
			t.Fatal(err)
		}
		if got := b.Animations(); !slices.Equal(got, []string{"slide", "picture"}) || b.Initial() != "picture" {
			t.Errorf("version %d: holds %v, opens with %q", version, got, b.Initial())
		}
		slide, err := b.Animation("slide")
		if err != nil || string(slide) != lottietest.Slide {
			t.Errorf("version %d: slide is changed, or %v", version, err)
		}
		picture, err := b.Animation("picture")
		if err != nil || !json.Valid(picture) || !strings.Contains(string(picture), `"p":"data:image/png;base64,`) {
			t.Errorf("version %d: the image is not embedded: %v", version, err)
		}
		if _, err := b.Animation("../manifest"); err == nil {
			t.Error("read what is no animation")
		}
	}
}

func archive(t *testing.T, files ...string) []byte {
	var out bytes.Buffer
	z := zip.NewWriter(&out)
	for i := 0; i < len(files); i += 2 {
		w, err := z.Create(files[i])
		if err != nil {
			t.Fatal(err)
		}
		w.Write([]byte(files[i+1]))
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

func TestUnpackRefuses(t *testing.T) {
	big := strings.Repeat(" ", 65<<20)
	for name, data := range map[string][]byte{
		"no manifest":           archive(t, "a/x.json", "{}"),
		"bad manifest":          archive(t, "manifest.json", "["),
		"no animation":          archive(t, "manifest.json", `{"animations":[{"id":"x"}]}`),
		"too large an archive":  archive(t, "manifest.json", `{"animations":[{"id":"x"}]}`, "a/x.json", big),
		"too large when gunzip": lottietest.Gzip("{" + big),
		"cut archive":           lottietest.Archive(2)[:200],
		"text":                  []byte("hello"),
		"nothing":               nil,
	} {
		if _, err := gglottie.Unpack(data); err == nil {
			t.Errorf("%s: unpacked", name)
		}
	}
	if got, err := gglottie.Unpack([]byte("\xef\xbb\xbf{}")); err != nil || string(got) != "{}" {
		t.Errorf("with a byte order mark: %q, %v", got, err)
	}
}

func FuzzUnpack(f *testing.F) {
	f.Add(lottietest.Archive(1))
	f.Add(lottietest.Archive(2))
	f.Add(lottietest.Gzip("{}"))
	f.Fuzz(func(t *testing.T, data []byte) { gglottie.Unpack(data) })
}
