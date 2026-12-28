// Command sheet lays frames out side by side, one row a frame, one column an
// engine: sheet out.png dir engine,engine... frame...
package main

import (
	"image"
	"image/draw"
	"image/png"
	"os"
	"path/filepath"
	"strings"

	xdraw "golang.org/x/image/draw"
)

func main() {
	const cell = 200
	engines := strings.Split(os.Args[3], ",")
	frames := os.Args[4:]
	out := image.NewRGBA(image.Rect(0, 0, cell*len(engines), cell*len(frames)))
	draw.Draw(out, out.Bounds(), image.White, image.Point{}, draw.Src)
	for y, name := range frames {
		for x, e := range engines {
			f, err := os.Open(filepath.Join(os.Args[2], e, name+".png"))
			if err != nil {
				continue
			}
			m, err := png.Decode(f)
			f.Close()
			if err != nil {
				panic(err)
			}
			at := image.Rect(x*cell, y*cell, (x+1)*cell-4, (y+1)*cell-4)
			xdraw.BiLinear.Scale(out, at, m, m.Bounds(), draw.Over, nil)
		}
	}
	f, err := os.Create(os.Args[1])
	if err != nil {
		panic(err)
	}
	defer f.Close()
	if err := png.Encode(f, out); err != nil {
		panic(err)
	}
}
