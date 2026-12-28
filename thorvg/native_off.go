//go:build !((linux || darwin || windows) && !android && !ios && (amd64 || arm64))

package thorvg

import (
	"fmt"
	"runtime"
)

// newNative fails: ThorVG is not run natively on this system.
func newNative(Options) (backend, error) {
	return nil, fmt.Errorf("ThorVG is not run natively on %s/%s", runtime.GOOS, runtime.GOARCH)
}
