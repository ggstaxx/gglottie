// Command compare scores the PNGs of each engine against a reference engine's:
// the root mean square difference over both, on white, and the share of
// pixels that differ by more than an edge's antialiasing does.
package main

import (
	"fmt"
	"image"
	"image/draw"
	_ "image/png"
	"math"
	"os"
	"path/filepath"
)

func load(p string) *image.RGBA {
	f, err := os.Open(p)
	if err != nil {
		return nil
	}
	defer f.Close()
	m, _, err := image.Decode(f)
	if err != nil {
		return nil
	}
	out := image.NewRGBA(m.Bounds())
	draw.Draw(out, out.Bounds(), image.White, image.Point{}, draw.Src)
	draw.Draw(out, out.Bounds(), m, m.Bounds().Min, draw.Over)
	return out
}

func main() {
	dir, ref := os.Args[1], os.Args[2]
	files, _ := filepath.Glob(filepath.Join(dir, ref, "*.png"))
	for _, e := range os.Args[3:] {
		for _, f := range files {
			a, b := load(f), load(filepath.Join(dir, e, filepath.Base(f)))
			if b == nil || a.Bounds() != b.Bounds() {
				fmt.Printf("%s\t%s\tMISSING\n", e, filepath.Base(f))
				continue
			}
			var sq float64
			far := 0
			for i := 0; i < len(a.Pix); i += 4 {
				worst := 0.0
				for c := range 3 {
					d := math.Abs(float64(a.Pix[i+c]) - float64(b.Pix[i+c]))
					sq += d * d
					worst = max(worst, d)
				}
				if worst > 64 {
					far++
				}
			}
			n := float64(len(a.Pix) / 4)
			fmt.Printf("%s\t%s\t%.2f\t%.3f\n", e, filepath.Base(f), math.Sqrt(sq/n/3), 100*float64(far)/n)
		}
	}
}
