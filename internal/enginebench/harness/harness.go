// Package harness times a Lottie engine over a directory of files, in CPU
// time rather than wall time so that a busy machine does not blur it.
package harness

import (
	"flag"
	"fmt"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"golang.org/x/sys/unix"
)

// Anim is one loaded file at one size.
type Anim interface {
	Frames() int
	// Draw renders frame n. The time it takes is what is measured.
	Draw(n int) error
	// Image returns what the last Draw rendered, premultiplied.
	Image() *image.RGBA
	Close()
}

type Loader func(data []byte, size int) (Anim, error)

var (
	Corpus = flag.String("corpus", "", "directory of <group>/<name>.json")
	Out    = flag.String("out", "", "write sampled frames here as PNG")
	Match  = flag.String("match", "*", "only the groups this glob matches")
	Sizes  = []int{160, 320}

	samples = flag.Int("samples", 24, "frames measured of each file")
	rounds  = flag.Int("rounds", 3, "times each frame is drawn; the fastest counts")
	pngOnly = flag.Bool("png-only", false, "draw only the frames -out writes")
	every   = flag.Int("every", 6, "write one of this many frames measured")
)

// Clock is the CPU time measured: by default all the process has used, its
// GC included.
var Clock int32 = unix.CLOCK_PROCESS_CPUTIME_ID

// Settle, if set, runs after each measured Draw, outside the measurement.
var Settle func(Anim)

// CPU reads Clock.
func CPU() time.Duration {
	var ts unix.Timespec
	if err := unix.ClockGettime(Clock, &ts); err != nil {
		panic(err)
	}
	return time.Duration(ts.Nano())
}

func Files() []string {
	files, _ := filepath.Glob(filepath.Join(*Corpus, *Match, "*.json"))
	slices.Sort(files)
	return files
}

// Run prints one tab-separated row per file and size:
// engine group/name size load mean max (ms), or the error.
func Run(engine string, load Loader) {
	for _, f := range Files() {
		for _, size := range Sizes {
			RunOne(engine, f, size, load)
		}
	}
}

func RunOne(engine, file string, size int, load Loader) {
	name := filepath.Base(filepath.Dir(file)) + "/" + strings.TrimSuffix(filepath.Base(file), ".json")
	defer func() {
		if r := recover(); r != nil {
			fmt.Printf("%s\t%s\t%d\tERR\tpanic: %v\n", engine, name, size, r)
		}
	}()
	data, err := os.ReadFile(file)
	if err != nil {
		panic(err)
	}
	t := CPU()
	a, err := load(data, size)
	if err != nil {
		fmt.Printf("%s\t%s\t%d\tERR\t%v\n", engine, name, size, err)
		return
	}
	loadTime := CPU() - t
	defer a.Close()

	n := min(*samples, a.Frames())
	best := make([]time.Duration, n)
	for r := range *rounds {
		for i := range n {
			if *pngOnly && (size != 320 || i%*every != *every/2) {
				continue
			}
			t := CPU()
			err := a.Draw(i * a.Frames() / n)
			d := CPU() - t
			if Settle != nil {
				Settle(a)
			}
			if err != nil {
				fmt.Printf("%s\t%s\t%d\tERR\t%v\n", engine, name, size, err)
				return
			}
			if r == 0 || d < best[i] {
				best[i] = d
			}
			if r == 0 && *Out != "" && size == 320 && i%*every == *every/2 {
				save(a.Image(), filepath.Join(*Out, engine, strings.ReplaceAll(name, "/", "_")+fmt.Sprintf("_%02d.png", i)))
			}
		}
	}
	var sum time.Duration
	for _, d := range best {
		sum += d
	}
	ms := func(d time.Duration) float64 { return float64(d) / 1e6 }
	fmt.Printf("%s\t%s\t%d\t%.3f\t%.3f\t%.3f\n", engine, name, size, ms(loadTime), ms(sum)/float64(n), ms(slices.Max(best)))
}

func save(img *image.RGBA, path string) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		panic(err)
	}
	f, err := os.Create(path)
	if err != nil {
		panic(err)
	}
	defer f.Close()
	if err := png.Encode(f, img); err != nil {
		panic(err)
	}
}
