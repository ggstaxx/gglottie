<div align="center">

# GGLOTTIE

Lottie animations for [GGUI](https://github.com/ironpark/ggui).

</div>

Play `.json`, `.lottie` and `.tgs` files. No cgo, no WebView and no library to install.

## Quickstart

```go
engine, err := thorvg.New(thorvg.Options{})
if err != nil {
	log.Fatal(err)
}
defer engine.Close()

anim, err := engine.Open(data)
if err != nil {
	log.Fatal(err)
}
player := lottieview.New(anim, lottieview.Options{})
ggui.NewApp(ggui.AppConfig{Title: "Hello", Width: 400, Height: 400},
	func(ggui.Build) ggui.Widget { return player.View() }).Run()
```

## Packages

| Package | Description |
| --- | --- |
| `gglottie` | `Animation`, the interface a backend implements, and the reading of `.lottie` and `.tgs` files. It imports neither ggui nor an engine. |
| `gglottie/thorvg` | The backend: [ThorVG](https://github.com/thorvg/thorvg) 1.1, compiled to WebAssembly and run by wazero, or a native ThorVG library. |
| `gglottie/lottieview` | The ggui widget, and the `Player` that steers it. |

`examples/viewer` puts them together: play and pause, a time slider, the
speed, the file's markers, and files dropped on the window.

```sh
go run ./examples/viewer
go run ./examples/viewer animation.json sticker.lottie
```

## Showing an animation

A `lottieview.Player` is one animation playing. It can be shown in several
places, which then show the same moment.

```go
player := lottieview.New(anim, lottieview.Options{
	Loops:  1,        // zero plays without end
	Marker: "intro",  // a part of the animation; empty is the whole
	Alt:    "A parcel being opened",
	OnDone: func(u ggui.UI) { ... },
})

player.View()                 // the widget
player.Play(u)                // and Pause, Toggle, Restart
player.Seek(u, time.Second)
player.SetSpeed(u, 1.5)
player.PlayMarker(u, "outro")
player.Playing()              // ggui.Source[bool]
player.Time()                 // ggui.Source[time.Duration]
```

`lottieview.Load` is for a file that is still to be fetched or opened, such
as a sticker in a list. It loads on a goroutine of its own, shows nothing
until it is done, and closes the animation when the widget goes:

```go
lottieview.Load(func(ctx context.Context) (gglottie.Animation, error) {
	data, err := fetch(ctx, url)
	if err != nil {
		return nil, err
	}
	return engine.Open(data)
}, lottieview.Options{}, nil)
```

Frames are drawn off the UI goroutine at the pixels of the screen. An
animation too heavy for its rate skips frames and keeps its time. One out
of sight is not drawn, and stays where it is.

Where the user asked for reduced motion, an endless animation shows
`Options.Still`, and one that ends goes to its end at once. ggui also
pauses endless ones in an idle window, unless they are `Essential`.

## The engine

Make one `thorvg.Engine` for the application. Without a `CacheDir`, every
start compiles the module, which took 0.6 s of CPU time on the machine
below; with one, only the first start does.

Text that the file carries as text, not as shapes, needs its fonts:

```go
thorvg.New(thorvg.Options{Fonts: []thorvg.Font{{Name: "Roboto-Bold", Data: ttf}}})
```

### Running ThorVG natively

An application that ships a ThorVG library can run it natively through
purego, still without cgo:

```go
engine, err := thorvg.New(thorvg.Options{Library: "/path/to/libthorvg.so"})
```

| | WebAssembly | Native |
| --- | --- | --- |
| Drawing | 2.9 ms a frame | 1.3 ms a frame |
| Opening | 54 ms | 9 ms |
| Several animations | Drawn side by side | Drawn one at a time |
| Memory | A few MiB for each animation | Shared |
| A file that crashes ThorVG | Ends its own animation | Crashes the application |
| An expression without end | Is stopped with its context | Hangs every animation |
| Shipping | Nothing | A library for each system, on amd64 or arm64 |

The times are for one 60 fps sticker of 346 KiB at 320×320 pixels, on one core of a
busy Neoverse-N1 server.
Use WebAssembly for files from others.

`thorvg/build/build.sh` builds the embedded module, and native libraries
for other systems, from ThorVG's released source.

## What it does not do

- Themes and state machines of dotLottie files are not read.
- Images that a plain `.json` file refers to by name are left out; those
  embedded in it or in a `.lottie` archive are drawn.
- Files with expressions draw about four times slower in WebAssembly than
  files without, as the engine then looks out for ones without end.
- A frame is drawn at 2048 pixels on its longer side at most, and stretched
  beyond.

## Development

```sh
go test ./...
```

Some tests run only when told what to run on:

| Variable | |
| --- | --- |
| `GGLOTTIE_THORVG_LIBRARY` | A native ThorVG library to test as well |
| `GGLOTTIE_CORPUS` | A directory of Lottie files to draw, and to compare between the two |
| `GGLOTTIE_PIXELS=1` | Look at what the widget paints, which needs OpenGL or Metal |

`internal/enginebench` holds the programs that ThorVG was chosen with, over
okage and lottie-go.

## License

MIT. The embedded module holds ThorVG and other libraries, whose licenses,
in [`thorvg/LICENSES.txt`](thorvg/LICENSES.txt), an application that uses it
distributes too.
