// Command viewer plays Lottie animations: files of the .json, .lottie and
// .tgs kinds, given or dropped on its window.
//
//	go run ./examples/viewer
//	go run ./examples/viewer animation.json sticker.lottie
//	go run ./examples/viewer -library /path/to/libthorvg.so animation.json
//
// It shows what an application adds to lottieview: controls bound to a
// Player, and a file opened while the window is up.
package main

import (
	"context"
	_ "embed"
	"flag"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"time"

	"github.com/ggstaxx/gglottie"
	"github.com/ggstaxx/gglottie/lottieview"
	"github.com/ggstaxx/gglottie/thorvg"
	"github.com/ironpark/ggui"
	"github.com/ironpark/ggui/ui"
	"github.com/ironpark/ggui/widget"
)

//go:embed hello.json
var hello []byte

func main() {
	library := flag.String("library", "", "a native ThorVG library to draw with")
	flag.Parse()

	v := &viewer{files: ggui.State(flag.Args()), at: ggui.State(0), message: ggui.State("")}
	engine := make(chan *thorvg.Engine, 1)
	failed := make(chan error, 1)
	go func() {
		// Compiled once for the machine and kept here.
		cache, err := os.UserCacheDir()
		if err == nil {
			cache = filepath.Join(cache, "gglottie")
		}
		e, err := thorvg.New(thorvg.Options{Library: *library, CacheDir: cache})
		if err != nil {
			failed <- err
			return
		}
		engine <- e
	}()
	// The engine starts while the window opens.
	v.open = func(ctx context.Context, data []byte) (gglottie.Animation, error) {
		select {
		case e := <-engine:
			engine <- e
			return e.Open(data)
		case err := <-failed:
			failed <- err
			return nil, err
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}

	err := ggui.NewApp(ggui.AppConfig{
		ID:     "dev.gglottie.viewer",
		Title:  "gglottie",
		Width:  640,
		Height: 720,
	}, v.build).Run()
	if err != nil {
		log.Fatal(err)
	}
}

type viewer struct {
	open func(context.Context, []byte) (gglottie.Animation, error)
	// files are the ones to look through, and at the one that is shown.
	files   *ggui.StateValue[[]string]
	at      *ggui.StateValue[int]
	message *ggui.StateValue[string]
}

func (v *viewer) build(b ggui.Build) ggui.Widget {
	turn := func(by int) ggui.Action {
		return func(u ggui.UI) {
			if n := len(u.Peek(v.files)); n > 0 {
				u.Set(v.at, (u.Peek(v.at)+by+n)%n)
			}
		}
	}
	port := b.Port()
	drop := func(ev ggui.DropEvent) {
		paths := ev.Paths()
		if len(paths) == 0 {
			return
		}
		port.Post(func(u ggui.UI) {
			u.Set(v.at, 0)
			u.Set(v.files, paths)
		})
	}
	name := ggui.Combine(v.files, v.at, func(files []string, at int) string {
		if len(files) == 0 {
			return ""
		}
		return files[min(at, len(files)-1)]
	})
	title := ggui.Map(name, func(name string) string {
		if name == "" {
			return "Drop a Lottie file here"
		}
		return filepath.Base(name)
	})
	return widget.Pointer(widget.Column(
		widget.Box(widget.Row(
			ui.Button("<", turn(-1)).Ghost(),
			ui.Button(">", turn(1)).Ghost(),
			widget.TextOf(title),
			widget.Spacer(),
			widget.TextOf(v.message),
		).Space(1).Align(widget.AlignCenter)).Pad(6, 10),
		ui.Divider(),
		// Another file has a player of its own.
		widget.Expanded(ggui.View(name, v.file)),
	).Stretch()).OnDrop(drop)
}

// file shows one file with its controls.
func (v *viewer) file(name string) ggui.Widget {
	return ggui.Component(func(b ggui.Build) ggui.Widget {
		player := ggui.State((*lottieview.Player)(nil))
		load := func(ctx context.Context) (gglottie.Animation, error) {
			data := hello
			if name != "" {
				var err error
				if data, err = os.ReadFile(name); err != nil {
					return nil, err
				}
			}
			return v.open(ctx, data)
		}
		b.Port().Post(func(u ggui.UI) { u.Set(v.message, "") })
		view := lottieview.Load(load, lottieview.Options{
			Alt:     filepath.Base(name),
			OnError: func(u ggui.UI, err error) { u.Set(v.message, err.Error()) },
		}, func(u ggui.UI, p *lottieview.Player) { u.Set(player, p) })

		return widget.Column(
			widget.Expanded(widget.Center(widget.Box(view).Pad(20))),
			ui.Divider(),
			ggui.View(player, controls),
		).Stretch()
	})
}

// controls steer a player, once there is one.
func controls(p *lottieview.Player) ggui.Widget {
	if p == nil {
		return ggui.Empty()
	}
	info := p.Animation().Info()
	length := info.Duration().Seconds()
	time_ := p.Time()
	at := ggui.Bind(
		func(r ggui.Read) float64 { return r.Get(time_).Seconds() },
		func(u ggui.UI, to float64) { p.Seek(u, time.Duration(to*float64(time.Second))) })
	speed := ggui.State(1.0)
	label := ggui.Map(p.Playing(), func(playing bool) string {
		if playing {
			return "Pause"
		}
		return "Play"
	})
	frame := ggui.Map(time_, func(at time.Duration) string {
		return fmt.Sprintf("%3.0f / %.0f", info.FrameAt(at), info.Frames)
	})
	row := widget.Row(
		ui.ButtonWith(widget.TextOf(label), p.Toggle),
		widget.Expanded(ui.Slider(at, 0, length).Step(length/1000).Name("Time")),
		widget.TextOf(frame),
		ui.Select(speed).Options([]float64{.25, .5, 1, 2, 4}).
			Format(func(s float64) string { return fmt.Sprintf("%g×", s) }).Name("Speed"),
	)
	return ggui.Component(func(b ggui.Build) ggui.Widget {
		b.Watch(speed, func(u ggui.UI, s float64) ggui.Cleanup {
			p.SetSpeed(u, s)
			return nil
		})
		rows := []ggui.Widget{row.Space(2).Align(widget.AlignCenter)}
		if len(info.Markers) > 0 {
			markers := []ggui.Widget{ui.Button("All", func(u ggui.UI) { p.PlayMarker(u, "") }).Ghost()}
			for _, m := range info.Markers[:min(len(info.Markers), 6)] {
				markers = append(markers, ui.Button(m.Name, func(u ggui.UI) { p.PlayMarker(u, m.Name) }).Ghost())
			}
			rows = append(rows, widget.Row(markers...).Space(1))
		}
		return widget.Box(widget.Column(rows...).Space(2).Stretch()).Pad(10, 14)
	})
}
