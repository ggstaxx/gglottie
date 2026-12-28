// Command compat-okage reports, for each file, whether okage parses it.
package main

import (
	"fmt"
	"os"

	"github.com/xo/okage/lottie"
)

func main() {
	for _, f := range os.Args[1:] {
		data, err := os.ReadFile(f)
		if err == nil {
			_, err = lottie.Load(data)
		}
		fmt.Printf("%s\t%v\n", f, err)
	}
}
