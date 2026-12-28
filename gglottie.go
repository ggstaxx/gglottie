// Package gglottie plays Lottie animations in a ggui application.
//
// It holds no engine of its own. An Animation comes from a backend, such as
// the thorvg package beside this one, and everything above it, the widget
// of package lottieview among it, is written against Animation alone.
//
// Unpack and OpenBundle read the containers an animation comes in: plain
// Lottie JSON, a dotLottie archive (.lottie) and a Telegram sticker (.tgs).
package gglottie

import (
	"context"
	"image"
	"math"
	"time"
)

// Animation is an open Lottie animation. Its methods may be called from any
// goroutine; calls on one Animation wait for one another.
type Animation interface {
	// Info describes the animation. It is the same on every call.
	Info() Info
	// Render draws a frame over the whole of dst, stretched to it, on
	// transparent. What dst held is replaced. frame counts from 0, is
	// interpolated between whole numbers and is kept within the
	// animation. A backend that cannot stop midway at least does not
	// start once ctx has ended.
	Render(ctx context.Context, frame float64, dst *image.RGBA) error
	// Close lets go of the animation. Calls made after it fail.
	Close() error
}

// Info describes an animation.
type Info struct {
	// W and H are the size the animation was made at, in its own units,
	// which are shown as logical pixels.
	W, H float64
	// Frames is how many frames it lasts, not always a whole number.
	Frames float64
	// FrameRate is how many frames it plays in a second.
	FrameRate float64
	// Markers are the named stretches the file declares, in its order.
	Markers []Marker
}

// Marker is a named stretch of an animation, in frames counted from 0. One
// that marks an instant ends where it starts.
type Marker struct {
	Name       string
	Start, End float64
}

// Duration is how long the animation plays, once through.
func (i Info) Duration() time.Duration { return i.TimeAt(i.Frames) }

// TimeAt is when a frame starts.
func (i Info) TimeAt(frame float64) time.Duration {
	if i.FrameRate <= 0 {
		return 0
	}
	return time.Duration(math.Round(frame / i.FrameRate * float64(time.Second)))
}

// FrameAt is the whole frame shown at t, within the animation: before the
// start the first one, and from the end on the last.
func (i Info) FrameAt(t time.Duration) float64 {
	// A frame starts at its time rounded to a nanosecond, which is not to
	// fall in the frame before it.
	frame := math.Floor(t.Seconds()*i.FrameRate + 1e-6)
	return max(min(frame, math.Ceil(i.Frames)-1), 0)
}

// Marker finds a marker by its name.
func (i Info) Marker(name string) (Marker, bool) {
	for _, m := range i.Markers {
		if m.Name == name {
			return m, true
		}
	}
	return Marker{}, false
}
