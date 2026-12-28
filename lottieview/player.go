// Package lottieview shows a gglottie.Animation in a ggui application.
//
// A Player is one animation playing: whether it runs, where it is and how
// it goes on at its end. View is the widget that shows it, and Load makes
// one of a file still to be fetched or opened:
//
//	anim, err := engine.Open(data)
//	player := lottieview.New(anim, lottieview.Options{Loops: 1})
//	app := ggui.NewApp(config, func(ggui.Build) ggui.Widget {
//		return player.View()
//	})
//
// Frames are drawn off the UI goroutine, at the pixels of the screen. An
// animation too heavy to be drawn at its rate skips frames and keeps its
// time. One that is out of sight is not drawn and stays where it is.
package lottieview

import (
	"math"
	"time"

	"github.com/ggstaxx/gglottie"
	"github.com/ironpark/ggui"
)

// Options configure a Player. The zero value plays the whole animation
// from the start, over and over.
type Options struct {
	// Loops is how many times the animation plays before it stops at its
	// last frame. Zero plays it without end.
	Loops int
	// Paused has it wait at its first frame for Play.
	Paused bool
	// Speed multiplies the speed it plays at. Zero is 1.
	Speed float64
	// Marker names the part of the animation to play. Empty, or a name the
	// file does not have, plays the whole.
	Marker string

	// Still is the time in the animation shown in place of an endless one
	// where the user asked for reduced motion. One that ends goes to its
	// end at once there.
	Still time.Duration
	// Essential has an endless animation go on where ggui pauses motion
	// that only decorates, in a window left idle: for one that says that
	// work is under way.
	Essential bool

	// Fit places the animation in a box of another shape.
	Fit ggui.ImageFit
	// Alt describes the animation for a screen reader. Without one it
	// only decorates and is left out.
	Alt string

	// OnDone is called when the animation has played Loops times.
	OnDone func(ggui.UI)
	// OnError is called when the animation cannot be loaded or drawn. It
	// stays at the last frame that was.
	OnError func(ggui.UI, error)
}

// Player is one animation playing. Make it and use it on the UI goroutine.
// All its views show the same moment of it. Closing the animation is left
// to its owner, once no window shows the Player any longer.
type Player struct {
	anim gglottie.Animation
	info gglottie.Info
	o    Options

	speed float64
	// start and end bound the part that is played.
	start, end time.Duration
	// at is where in the animation it is, and loops how many times it has
	// come to the end.
	at      time.Duration
	loops   int
	running bool
	// moved is the frame of the window that at was last moved on in, and
	// zero for the next one to start the clock.
	moved time.Time
	// failed says that the animation could not be drawn.
	failed bool

	// changed counts what was done to the Player, for its views to follow.
	changed *ggui.StateValue[int]
	playing *ggui.StateValue[bool]
	time    *ggui.StateValue[time.Duration]
	// timed says that someone follows time.
	timed bool
}

// New prepares anim for playing. It panics if anim is nil.
func New(anim gglottie.Animation, o Options) *Player {
	if anim == nil {
		panic("lottieview: New requires a non-nil animation")
	}
	p := &Player{
		anim:    anim,
		info:    anim.Info(),
		o:       o,
		speed:   1,
		running: !o.Paused,
		changed: ggui.State(0),
		playing: ggui.State(!o.Paused),
	}
	if validSpeed(o.Speed) {
		p.speed = o.Speed
	}
	p.end = p.info.Duration()
	if m, ok := p.info.Marker(o.Marker); ok && o.Marker != "" {
		p.start, p.end = p.info.TimeAt(m.Start), p.info.TimeAt(m.End)
	}
	p.at = p.start
	p.time = ggui.State(p.at)
	return p
}

func validSpeed(speed float64) bool { return speed > 0 && !math.IsInf(speed, 0) }

// Animation is the animation the Player plays.
func (p *Player) Animation() gglottie.Animation { return p.anim }

// Playing says whether the Player runs.
func (p *Player) Playing() ggui.Source[bool] { return p.playing }

// Time is where in the animation the Player is, moving as it plays.
func (p *Player) Time() ggui.Source[time.Duration] {
	p.timed = true
	return p.time
}

// Play starts the Player, or has it go on from where it was paused. One
// that has played to its end starts over.
func (p *Player) Play(u ggui.UI) {
	if p.running {
		return
	}
	if p.at >= p.end {
		p.at, p.loops = p.start, 0
	}
	p.running = true
	p.touch(u)
}

// Pause holds the Player where it is.
func (p *Player) Pause(u ggui.UI) {
	if !p.running {
		return
	}
	p.running = false
	p.touch(u)
}

// Toggle pauses the Player if it runs, and plays it if it does not.
func (p *Player) Toggle(u ggui.UI) {
	if p.running {
		p.Pause(u)
	} else {
		p.Play(u)
	}
}

// Restart plays the Player from the start of its part, its Loops not yet
// played.
func (p *Player) Restart(u ggui.UI) {
	p.at, p.loops, p.running = p.start, 0, true
	p.touch(u)
}

// Seek moves the Player to t in the animation, within the part it plays,
// and leaves it running or paused as it is.
func (p *Player) Seek(u ggui.UI, t time.Duration) {
	p.at = min(max(t, p.start), p.end)
	p.touch(u)
}

// SetSpeed multiplies the speed of the animation, 1 being its own. What is
// not above zero is ignored: Pause holds the Player.
func (p *Player) SetSpeed(u ggui.UI, speed float64) {
	if !validSpeed(speed) {
		return
	}
	p.speed = speed
	p.touch(u)
}

// PlayMarker plays the part of the animation a marker names from its
// start, and with an empty name the whole. It reports whether the file has
// the marker, without which nothing changes. Loops counts anew.
func (p *Player) PlayMarker(u ggui.UI, name string) bool {
	start, end := time.Duration(0), p.info.Duration()
	if name != "" {
		m, ok := p.info.Marker(name)
		if !ok {
			return false
		}
		start, end = p.info.TimeAt(m.Start), p.info.TimeAt(m.End)
	}
	p.start, p.end = start, end
	p.Restart(u)
	return true
}

// touch has the views follow a change. The clock starts anew with it.
func (p *Player) touch(u ggui.UI) {
	p.moved = time.Time{}
	u.Set(p.changed, u.Peek(p.changed)+1)
	p.tell(u)
}

// tell has the sources say what the fields do.
func (p *Player) tell(u ggui.UI) {
	u.Set(p.playing, p.running)
	if p.timed {
		u.Set(p.time, p.at)
	}
}

// frame is the frame to show. The end of a part belongs to what comes
// after it, so what is shown there is the last frame before it.
func (p *Player) frame(at time.Duration) float64 {
	frame := p.info.FrameAt(at)
	if at >= p.end && p.end > p.start {
		last := math.Ceil(p.end.Seconds()*p.info.FrameRate-1e-6) - 1
		frame = max(min(frame, last), p.info.FrameAt(p.start))
	}
	return frame
}

// step is how long a frame is shown for: no shorter than one of a display
// at 60 a second.
func (p *Player) step() time.Duration {
	rate := p.info.FrameRate * p.speed
	if !(rate > 0 && rate < 60) {
		rate = 60
	}
	return time.Duration(float64(time.Second) / rate)
}

// lull is the longest a Player moves on by at once. After longer it was out
// of sight, or its window was, and goes on from where it was.
const lull = 250 * time.Millisecond

// advance moves a running Player on to now, and reports whether that ended
// it. Views that show it in the same frame of the window move it once.
func (p *Player) advance(now time.Time) (done bool) {
	past := now.Sub(p.moved)
	if p.moved.IsZero() || past > max(lull, 2*p.step()) {
		past = 0
	}
	p.moved = now
	if past <= 0 {
		return false
	}
	return p.move(time.Duration(float64(past) * p.speed))
}

// move moves the Player on by d of the animation, round its loop.
func (p *Player) move(d time.Duration) (done bool) {
	p.at += d
	if p.at < p.end {
		return false
	}
	length := p.end - p.start
	if length <= 0 {
		// A marker of an instant is played as soon as it is shown.
		p.finish()
		return true
	}
	rounds := int((p.at - p.start) / length)
	p.loops += rounds
	if p.o.Loops > 0 && p.loops >= p.o.Loops {
		p.finish()
		return true
	}
	p.at = p.start + (p.at-p.start)%length
	return false
}

// finish leaves the Player at its end.
func (p *Player) finish() {
	p.at, p.running = p.end, false
}
