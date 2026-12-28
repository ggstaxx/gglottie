package thorvg

import (
	"strings"

	"github.com/ggstaxx/gglottie"
)

// result is a Tvg_Result.
type result uint32

const (
	success               result = 0
	insufficientCondition result = 2
)

func (r result) err() error {
	if r == success {
		return nil
	}
	return r
}

func (r result) Error() string {
	switch r {
	case 1:
		return "ThorVG: invalid argument"
	case insufficientCondition:
		return "ThorVG: insufficient condition"
	case 3:
		return "ThorVG: failed to allocate memory"
	case 4:
		return "ThorVG: memory corruption"
	case 5:
		return "ThorVG: not a file it can read"
	}
	return "ThorVG: unknown error"
}

// marker is a marker as ThorVG tells of it.
func marker(name string, begin, end float32) gglottie.Marker {
	return gglottie.Marker{
		Name:  strings.ToValidUTF8(name, "\uFFFD"),
		Start: float64(begin),
		End:   float64(max(begin, end)),
	}
}
