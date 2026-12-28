package lottieview

import (
	"context"
	"errors"
	"image"
	"math"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ggstaxx/gglottie"
	"github.com/ironpark/ggui"
	"github.com/ironpark/ggui/widget"
)

// fake is an animation of 60 frames at 30 a second, 100 by 50, whose every
// pixel holds the number of its frame.
type fake struct {
	err             error
	renders, closes atomic.Int32
}

func (f *fake) Info() gglottie.Info {
	return gglottie.Info{W: 100, H: 50, Frames: 60, FrameRate: 30, Markers: []gglottie.Marker{
		{Name: "middle", Start: 15, End: 30}, {Name: "cue", Start: 45, End: 45},
	}}
}

func (f *fake) Render(_ context.Context, frame float64, dst *image.RGBA) error {
	f.renders.Add(1)
	if f.err != nil {
		return f.err
	}
	for i := 0; i < len(dst.Pix); i += 4 {
		dst.Pix[i], dst.Pix[i+1], dst.Pix[i+2], dst.Pix[i+3] = byte(4*math.Round(frame)), 0, 0, 255
	}
	return nil
}

func (f *fake) Close() error {
	f.closes.Add(1)
	return nil
}

const ms = time.Millisecond

func probe(t *testing.T, w ggui.Widget) *ggui.Probe {
	t.Helper()
	p := ggui.NewProbe(w, ggui.Sz(200, 200))
	t.Cleanup(p.Close)
	return p
}

// run advances by d in frames of 50 ms.
func run(p *ggui.Probe, d time.Duration) {
	for ; d > 0; d -= 50 * ms {
		p.Advance(50 * ms)
	}
}

func (p *Player) expect(t *testing.T, what string, at time.Duration, running bool) {
	t.Helper()
	if d := p.at - at; d < -ms || d > ms || p.running != running {
		t.Errorf("%s: at %v, running %v; want %v, %v", what, p.at, p.running, at, running)
	}
}

func TestLoopsForever(t *testing.T) {
	a := New(&fake{}, Options{})
	p := probe(t, a.View())
	p.Advance(0)
	run(p, 1500*ms)
	a.expect(t, "first round", 1500*ms, true)
	run(p, 1000*ms)
	a.expect(t, "second round", 500*ms, true)
}

func TestPlaysAndEnds(t *testing.T) {
	done := 0
	a := New(&fake{}, Options{Loops: 2, OnDone: func(ggui.UI) { done++ }})
	p := probe(t, a.View())
	p.Advance(0)
	run(p, 3900*ms)
	a.expect(t, "before the end", 1900*ms, true)
	run(p, 500*ms)
	a.expect(t, "after it", 2*time.Second, false)
	if got := a.frame(a.at); got != 59 {
		t.Errorf("it ends on frame %v, not its last", got)
	}
	if done != 1 || p.Read(a.Playing()) {
		t.Errorf("done %d times, playing %v", done, p.Read(a.Playing()))
	}
	// And again.
	p.Do(a.Play)
	p.Advance(0)
	run(p, 100*ms)
	a.expect(t, "played again", 100*ms, true)
}

func TestSteering(t *testing.T) {
	a := New(&fake{}, Options{Paused: true, Speed: 2})
	p := probe(t, a.View())
	at := a.Time()
	p.Advance(0)
	run(p, 500*ms)
	a.expect(t, "paused", 0, false)
	p.Do(a.Toggle)
	p.Advance(0)
	run(p, 500*ms)
	a.expect(t, "at twice the speed", time.Second, true)
	p.Frame() // which says so
	if got := p.Read(at); got != a.at {
		t.Errorf("Time says %v at %v", got, a.at)
	}
	p.Do(a.Pause)
	run(p, 300*ms)
	a.expect(t, "paused again", time.Second, false)
	p.Do(func(u ggui.UI) { a.Seek(u, 700*ms) })
	a.expect(t, "moved", 700*ms, false)
	p.Do(func(u ggui.UI) { a.Seek(u, time.Hour) })
	a.expect(t, "moved past the end", 2*time.Second, false)
	p.Do(func(u ggui.UI) { a.SetSpeed(u, 1); a.SetSpeed(u, -1); a.SetSpeed(u, math.NaN()) })
	p.Do(a.Restart)
	p.Advance(0)
	run(p, 200*ms)
	a.expect(t, "restarted", 200*ms, true)
}

func TestMarkers(t *testing.T) {
	a := New(&fake{}, Options{Marker: "middle"})
	p := probe(t, a.View())
	p.Advance(0)
	a.expect(t, "at first", 500*ms, true)
	run(p, 600*ms)
	a.expect(t, "round the part", 600*ms, true)
	p.Do(func(u ggui.UI) {
		if a.PlayMarker(u, "none") {
			t.Error("played a marker there is not")
		}
	})
	p.Do(func(u ggui.UI) { a.PlayMarker(u, "cue") })
	p.Advance(0)
	run(p, 100*ms)
	a.expect(t, "a marker of an instant", 1500*ms, false)
	if got := a.frame(a.at); got != 45 {
		t.Errorf("shows frame %v, not the cue's", got)
	}
	p.Do(func(u ggui.UI) { a.PlayMarker(u, "") })
	a.expect(t, "the whole", 0, true)
	// The end of a part is its last frame, not the first after it.
	b := New(&fake{}, Options{Marker: "middle"})
	if got := b.frame(b.end); got != 29 {
		t.Errorf("the part ends on frame %v", got)
	}
}

func TestReducedMotion(t *testing.T) {
	still := New(&fake{}, Options{Still: 700 * ms})
	done := 0
	once := New(&fake{}, Options{Loops: 1, OnDone: func(ggui.UI) { done++ }})
	p := probe(t, widget.Column(still.View(), once.View()))
	p.SetReducedMotion(true)
	p.Advance(0)
	run(p, 300*ms)
	still.expect(t, "endless", 0, true)
	once.expect(t, "finite", 2*time.Second, false)
	if done != 1 {
		t.Errorf("done %d times", done)
	}
	p.SetReducedMotion(false)
	p.Advance(0)
	run(p, 300*ms)
	if still.at < 200*ms {
		t.Errorf("it stands still, at %v, once motion is wanted", still.at)
	}
}

// Two views move their Player once, and time out of sight does not count.
func TestViewsShareAClock(t *testing.T) {
	a := New(&fake{}, Options{})
	p := probe(t, widget.Column(a.View(), a.View()))
	p.Advance(0)
	run(p, 500*ms)
	a.expect(t, "two views", 500*ms, true)
	p.Advance(time.Minute)
	a.expect(t, "after a long frame", 500*ms, true)
}

func TestLayout(t *testing.T) {
	a := New(&fake{}, Options{Paused: true, Alt: "A square"})
	p := probe(t, widget.Center(a.View()))
	p.Frame()
	got, ok := p.FindSemantics(ggui.RoleImage, "A square")
	if !ok {
		t.Fatal("not described")
	}
	if got.Rect.Size != ggui.Sz(100, 50) {
		t.Errorf("natural size %v", got.Rect.Size)
	}
	p.Resize(ggui.Sz(40, 200))
	p.Frame()
	if got, _ = p.FindSemantics(ggui.RoleImage, "A square"); got.Rect.Size != ggui.Sz(40, 20) {
		t.Errorf("in 40 wide %v", got.Rect.Size)
	}
}

func TestLoad(t *testing.T) {
	f := &fake{}
	var player *Player
	p := ggui.NewProbe(Load(func(context.Context) (gglottie.Animation, error) { return f, nil },
		Options{}, func(_ ggui.UI, a *Player) { player = a }), ggui.Sz(200, 200))
	if !p.WaitFor(func() bool { return player != nil }, 5*time.Second) {
		t.Fatal("never ready")
	}
	p.Advance(0)
	run(p, 200*ms)
	player.expect(t, "loaded", 200*ms, true)
	p.Close()
	closed(t, f)
}

func closed(t *testing.T, f *fake) {
	t.Helper()
	for range 500 {
		if f.closes.Load() == 1 {
			return
		}
		time.Sleep(ms)
	}
	t.Errorf("closed %d times", f.closes.Load())
}

func TestLoadFails(t *testing.T) {
	bad := errors.New("bad file")
	var got error
	p := probe(t, Load(func(context.Context) (gglottie.Animation, error) { return nil, bad },
		Options{OnError: func(_ ggui.UI, err error) { got = err }}, nil))
	if !p.WaitFor(func() bool { return got != nil }, 5*time.Second) || got != bad {
		t.Errorf("error %v", got)
	}
}

// What comes once the widget is gone is closed.
func TestLoadTooLate(t *testing.T) {
	f := &fake{}
	p := ggui.NewProbe(Load(func(ctx context.Context) (gglottie.Animation, error) {
		<-ctx.Done()
		return f, nil
	}, Options{}, func(ggui.UI, *Player) { t.Error("ready") }), ggui.Sz(200, 200))
	p.Frame()
	p.Close()
	closed(t, f)
}
