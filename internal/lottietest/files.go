// Package lottietest makes small Lottie files whose frames are known, for
// the tests of the packages that draw or show them.
package lottietest

import (
	"archive/zip"
	"bytes"
	"compress/gzip"
	"encoding/base64"
	"fmt"
	"image"
	"image/color"
	"image/png"
)

// Slide is 100 by 50 and lasts from frame 10 to 40 at 30 frames a second. A
// red square, 20 on a side, goes at an even speed from the left edge to
// the right over it. The marker "middle" is from frame 20 to 30 of the
// file, 10 to 20 counted from its start.
const Slide = `{"v":"5.7.0","fr":30,"ip":10,"op":40,"w":100,"h":50,"nm":"slide","ddd":0,"assets":[],
"layers":[{"ddd":0,"ind":1,"ty":4,"nm":"square","sr":1,"ks":{"o":{"a":0,"k":100},"r":{"a":0,"k":0},
"p":{"a":1,"k":[{"t":10,"s":[10,25,0],"i":{"x":[1],"y":[1]},"o":{"x":[0],"y":[0]}},{"t":40,"s":[90,25,0]}]},
"a":{"a":0,"k":[0,0,0]},"s":{"a":0,"k":[100,100,100]}},"ao":0,
"shapes":[{"ty":"gr","it":[{"ty":"rc","d":1,"s":{"a":0,"k":[20,20]},"p":{"a":0,"k":[0,0]},"r":{"a":0,"k":0},"nm":"rect"},
{"ty":"fl","c":{"a":0,"k":[1,0,0,1]},"o":{"a":0,"k":100},"r":1,"nm":"fill"},
{"ty":"tr","p":{"a":0,"k":[0,0]},"a":{"a":0,"k":[0,0]},"s":{"a":0,"k":[100,100]},"r":{"a":0,"k":0},"o":{"a":0,"k":100},"sk":{"a":0,"k":0},"sa":{"a":0,"k":0}}],"nm":"group"}],
"ip":10,"op":40,"st":0,"bm":0}],"markers":[{"tm":20,"cm":"middle","dr":10},{"tm":35,"cm":"cue","dr":0}]}`

// SlideX is where the middle of Slide's square is at a frame counted from
// 0, in the animation's units.
func SlideX(frame float64) float64 { return 10 + 80*frame/30 }

// picture is an animation that shows the image asset it names, 40 by 40.
func picture(dir, name string, embedded int) string {
	return fmt.Sprintf(`{"v":"5.7.0","fr":30,"ip":0,"op":30,"w":40,"h":40,"ddd":0,
"assets":[{"id":"image_0","w":40,"h":40,"u":%q,"p":%q,"e":%d}],
"layers":[{"ddd":0,"ind":1,"ty":2,"nm":"image","refId":"image_0","sr":1,"ks":{"o":{"a":0,"k":100},"r":{"a":0,"k":0},
"p":{"a":0,"k":[20,20,0]},"a":{"a":0,"k":[20,20,0]},"s":{"a":0,"k":[100,100,100]}},"ao":0,"ip":0,"op":30,"st":0,"bm":0}]}`,
		dir, name, embedded)
}

// green is a PNG, 40 by 40, all green.
func green() []byte {
	img := image.NewRGBA(image.Rect(0, 0, 40, 40))
	for i := 0; i < len(img.Pix); i += 4 {
		copy(img.Pix[i:], []byte{0, 255, 0, 255})
	}
	var out bytes.Buffer
	if err := png.Encode(&out, img); err != nil {
		panic(err)
	}
	return out.Bytes()
}

// Green is the color of what Picture and the archives' "picture" show.
var Green = color.RGBA{G: 255, A: 255}

// Picture is an animation that is a green image, embedded in it.
func Picture() string {
	return picture("", "data:image/png;base64,"+base64.StdEncoding.EncodeToString(green()), 1)
}

// Endless is Slide with an expression that never ends.
const Endless = `{"v":"5.7.0","fr":30,"ip":0,"op":30,"w":100,"h":50,"ddd":0,"assets":[],
"layers":[{"ddd":0,"ind":1,"ty":4,"nm":"square","sr":1,"ks":{"o":{"a":0,"k":100},
"r":{"a":0,"k":0,"x":"var $bm_rt; while (true) {} $bm_rt = 1;"},
"p":{"a":0,"k":[50,25,0]},"a":{"a":0,"k":[0,0,0]},"s":{"a":0,"k":[100,100,100]}},"ao":0,
"shapes":[{"ty":"rc","d":1,"s":{"a":0,"k":[20,20]},"p":{"a":0,"k":[0,0]},"r":{"a":0,"k":0}},
{"ty":"fl","c":{"a":0,"k":[1,0,0,1]},"o":{"a":0,"k":100},"r":1}],"ip":0,"op":30,"st":0,"bm":0}]}`

// Archive is a dotLottie archive of version 1 or 2 that holds "slide" and
// "picture", whose image is a file of its own, and opens with "picture".
func Archive(version int) []byte {
	manifest := `{"version":"2","generator":"test","initial":{"animation":"picture"},"animations":[{"id":"slide"},{"id":"picture"}]}`
	animations, images := "a/", "i/"
	if version == 1 {
		manifest = `{"version":"1.0","activeAnimationId":"picture","animations":[{"id":"slide"},{"id":"picture"}]}`
		animations, images = "animations/", "images/"
	}
	var out bytes.Buffer
	z := zip.NewWriter(&out)
	for _, f := range []struct{ name, data string }{
		{"manifest.json", manifest},
		{animations + "slide.json", Slide},
		{animations + "picture.json", picture("/images/", "green.png", 0)},
		{images + "green.png", string(green())},
	} {
		w, err := z.Create(f.name)
		if err == nil {
			_, err = w.Write([]byte(f.data))
		}
		if err != nil {
			panic(err)
		}
	}
	if err := z.Close(); err != nil {
		panic(err)
	}
	return out.Bytes()
}

// Gzip is data as a .tgs holds it.
func Gzip(data string) []byte {
	var out bytes.Buffer
	z := gzip.NewWriter(&out)
	z.Write([]byte(data))
	z.Close()
	return out.Bytes()
}
