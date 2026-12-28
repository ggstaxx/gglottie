package lottieview

import (
	"context"
	"image"
	"math"
	"runtime"
	"time"

	"github.com/ggstaxx/gglottie"
	"github.com/ironpark/ggfx"
	"github.com/ironpark/ggui"
)

// View is the widget that shows the Player: the size the animation was
// made at, or smaller to fit what room there is. In a box of a fixed size
// it is placed as Options.Fit says. A Player may be shown in several
// places at once.
func (p *Player) View() ggui.Widget {
	return ggui.Custom(func(m *ggui.Mount) *view {
		v := newView(m, p.o)
		v.player = p
		return v
	})
}

// Load shows the animation load returns, and nothing until it does. load
// runs on a goroutine of its own, so it is the place to fetch and to open
// a file; its context ends when the widget goes. The animation is the
// widget's, which closes it. ready, unless it is nil, is given the Player
// once there is one, to steer it with.
func Load(load func(context.Context) (gglottie.Animation, error), o Options, ready func(ggui.UI, *Player)) ggui.Widget {
	if load == nil {
		panic("lottieview: Load requires a non-nil function")
	}
	return ggui.Custom(func(m *ggui.Mount) *view {
		v := newView(m, o)
		ctx, cancel := context.WithCancel(context.Background())
		m.OnCleanup(func() {
			cancel()
			if v.player != nil {
				// It may wait for a frame being drawn.
				go v.player.anim.Close()
			}
		})
		go func() {
			anim, err := load(ctx)
			shown := v.port.Post(func(u ggui.UI) {
				if err != nil {
					if o.OnError != nil {
						o.OnError(u, err)
					}
					return
				}
				if v.gone {
					go anim.Close()
					return
				}
				v.player = New(anim, o)
				u.Set(v.loaded, true)
				if ready != nil {
					ready(u, v.player)
				}
			})
			if !shown && err == nil {
				anim.Close()
			}
		}()
		return v
	})
}

// drawTimeout is how long a frame may take to draw. Only an expression that
// does not end takes anywhere near it.
const drawTimeout = 5 * time.Second

// maxSide bounds the pixels of a frame, which is stretched when shown
// larger.
const maxSide = 2048

// drawing holds a place for each frame being drawn, by all the views
// together: it leaves a processor to the UI.
var drawing = make(chan struct{}, max(runtime.GOMAXPROCS(0)-1, 1))

// shot is one picture of the animation.
type shot struct {
	frame float64
	w, h  int
}

// view is a mounted view of a Player.
type view struct {
	o      Options
	port   ggui.Port
	player *Player // nil until it is loaded
	loaded *ggui.StateValue[bool]
	// arrived counts the frames to be shown that no clock asks for.
	arrived *ggui.StateValue[int]
	gone    bool
	// ticking says that the last paint asked for the next one.
	ticking bool

	// texture holds shown, when it is not nil.
	texture *ggfx.Image
	shown   shot
	// next is drawn into, on a goroutine while busy is set, and holds
	// drawn, still to go to the texture, while fresh is.
	next  *image.RGBA
	drawn shot
	busy  bool
	fresh bool
}

func newView(m *ggui.Mount, o Options) *view {
	v := &view{o: o, port: m.Port(), loaded: ggui.State(false), arrived: ggui.State(0)}
	m.OnCleanup(func() {
		v.gone = true
		v.drop()
	})
	return v
}

func (v *view) Layout(lc *ggui.Layout, c ggui.Constraints) ggui.Size {
	lc.Get(v.loaded)
	lc.Present()
	if v.player == nil {
		return c.Constrain(ggui.Size{})
	}
	size := ggui.Sz(v.player.info.W, v.player.info.H)
	if k := min(c.MaxW/size.W, c.MaxH/size.H); k < 1 {
		size = ggui.Sz(size.W*k, size.H*k)
	}
	return c.Constrain(size)
}

func (v *view) Paint(pc *ggui.Paint) {
	p := v.player
	if p == nil {
		return
	}
	pc.Get(p.changed)
	pc.Get(v.arrived)
	dst, r := pc.Canvas(), pc.Rect()
	if dst == nil {
		return
	}
	if v.o.Alt != "" {
		dst.Leaf(r, ggui.SemanticsNode{Role: ggui.RoleImage, Name: v.o.Alt})
	}
	if dst.Visible(r).Empty() {
		return
	}
	at := v.run(pc.Env())

	// Without a picture to draw on, as in a test, there is only the clock.
	if dst.Image == nil {
		return
	}
	place := v.o.Fit.Place(ggui.Sz(p.info.W, p.info.H), r)
	want := shot{frame: p.frame(at)}
	want.w, want.h = pixels(place.Size, dst.Scale())
	if want.w == 0 {
		return
	}
	v.upload()
	v.draw(want)
	if v.texture == nil {
		return
	}
	if place != r {
		dst = dst.Clip(r)
	}
	dst.DrawImage(v.texture, place, ggui.ImageOptions{Fit: ggui.FitFill})
}

// run moves the Player on to this frame of the window, asks for the next
// one if it goes on, and returns the time in the animation to show.
func (v *view) run(env ggui.Env) time.Duration {
	p := v.player
	v.ticking = false
	if !p.running {
		return p.at
	}
	was, done := p.at, false
	switch {
	case env.ReducedMotion():
		if p.o.Loops <= 0 {
			return min(max(p.o.Still, p.start), p.end)
		}
		p.finish()
		done = true
	case p.o.Loops <= 0 && !p.o.Essential && env.DecorativePausedOr(ggui.DecorativePaused()):
		return p.at
	default:
		done = p.advance(ggui.Paced(p.step()))
		v.ticking = !done
	}
	if done || p.timed && p.at != was {
		v.port.Post(func(u ggui.UI) {
			p.tell(u)
			if done && p.o.OnDone != nil {
				p.o.OnDone(u)
			}
		})
	}
	return p.at
}

// pixels is the size in pixels of a picture shown size large.
func pixels(size ggui.Size, scale float64) (w, h int) {
	if !(scale > 0) {
		scale = 1
	}
	fw, fh := size.W*scale, size.H*scale
	if !(fw > 0 && fh > 0) || math.IsInf(fw+fh, 0) {
		return 0, 0
	}
	if k := maxSide / max(fw, fh); k < 1 {
		fw, fh = fw*k, fh*k
	}
	// Less a hair, for a size that is whole but for its rounding.
	return max(int(math.Ceil(fw-1e-6)), 1), max(int(math.Ceil(fh-1e-6)), 1)
}

// draw starts drawing want, unless it is there already or another is being
// drawn: then the frame of the window after that asks again.
func (v *view) draw(want shot) {
	p := v.player
	if v.busy || p.failed || v.texture != nil && v.shown == want {
		return
	}
	v.busy, v.drawn = true, want
	if v.next == nil || v.next.Rect.Dx() != want.w || v.next.Rect.Dy() != want.h {
		v.next = image.NewRGBA(image.Rect(0, 0, want.w, want.h))
	}
	next := v.next
	go func() {
		drawing <- struct{}{}
		ctx, cancel := context.WithTimeout(context.Background(), drawTimeout)
		err := p.anim.Render(ctx, want.frame, next)
		cancel()
		<-drawing
		v.port.Post(func(u ggui.UI) {
			v.busy, v.fresh = false, err == nil
			if err != nil {
				if !p.failed {
					p.failed = true
					if p.o.OnError != nil {
						p.o.OnError(u, err)
					}
				}
				return
			}
			// While it plays, the next frame of the window shows it.
			if v.texture == nil || !v.ticking {
				u.Set(v.arrived, u.Peek(v.arrived)+1)
			}
		})
	}()
}

// upload takes the picture drawn last to the texture.
func (v *view) upload() {
	if !v.fresh {
		return
	}
	v.fresh = false
	size := v.next.Rect.Size()
	if v.texture != nil && v.texture.Bounds().Size() != size {
		v.drop()
	}
	if v.texture == nil {
		// Out of the atlas, which is not for what changes all the time.
		v.texture = ggfx.NewImageWithOptions(v.next.Rect, &ggfx.NewImageOptions{Unmanaged: true})
		ggui.AccountTexture(ggui.TextureImages, ggui.ImageBytes(size.X, size.Y, ggfx.PixelFormatRGBA))
	}
	v.texture.WritePixels(v.next.Pix)
	v.shown = v.drawn
}

// drop lets go of the texture.
func (v *view) drop() {
	if v.texture == nil {
		return
	}
	size := v.texture.Bounds().Size()
	v.texture.Deallocate()
	v.texture = nil
	ggui.AccountTexture(ggui.TextureImages, -ggui.ImageBytes(size.X, size.Y, ggfx.PixelFormatRGBA))
}
