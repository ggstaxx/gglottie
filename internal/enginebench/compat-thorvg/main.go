// Command compat-thorvg reports, for each file, whether ThorVG loads it.
package main

import (
	"context"
	"fmt"
	"os"

	"github.com/xo/lottie"
)

func main() {
	ctx := context.Background()
	r, err := lottie.New(ctx)
	if err != nil {
		panic(err)
	}
	for _, f := range os.Args[1:] {
		data, err := os.ReadFile(f)
		if err == nil {
			var a *lottie.Animation
			if a, err = r.Load(ctx, data, lottie.Options{Width: 64, Height: 64}); err == nil {
				a.Close(ctx)
			}
		}
		fmt.Printf("%s\t%v\n", f, err)
	}
}
