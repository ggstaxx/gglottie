// Command compat-lottiego reports, for each file, what lottie-go cannot draw.
package main

import (
	"fmt"
	"os"
	"strings"

	lottie "github.com/shibukawa/lottie-go"
)

func main() {
	for _, name := range os.Args[1:] {
		f, err := os.Open(name)
		if err != nil {
			panic(err)
		}
		a, err := lottie.Decode(f)
		f.Close()
		if err != nil {
			fmt.Printf("%s\tERR %v\n", name, err)
			continue
		}
		fmt.Printf("%s\t%s\n", name, strings.Join(a.UnsupportedFeatures(), "; "))
	}
}
