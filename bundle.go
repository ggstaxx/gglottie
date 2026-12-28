package gglottie

import (
	"archive/zip"
	"bytes"
	"compress/gzip"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"path"
	"slices"
	"strings"
)

// maxUnpacked bounds what a container may unpack to, all its files
// together, so that a small hostile one does not fill the memory.
const maxUnpacked = 64 << 20

var errTooLarge = fmt.Errorf("gglottie: unpacks to more than %d MiB", maxUnpacked>>20)

// Unpack returns the Lottie JSON of an animation file: data itself when it
// is JSON, what is compressed in a .tgs, and the animation a .lottie
// archive opens with. Backends call it on what they are given to open.
func Unpack(data []byte) ([]byte, error) {
	switch {
	case bytes.HasPrefix(data, []byte("PK\x03\x04")):
		b, err := OpenBundle(data)
		if err != nil {
			return nil, err
		}
		return b.Animation(b.Initial())
	case bytes.HasPrefix(data, []byte{0x1f, 0x8b}):
		r, err := gzip.NewReader(bytes.NewReader(data))
		if err != nil {
			return nil, fmt.Errorf("gglottie: %w", err)
		}
		out, err := io.ReadAll(io.LimitReader(r, maxUnpacked+1))
		if err != nil {
			return nil, fmt.Errorf("gglottie: %w", err)
		}
		if len(out) > maxUnpacked {
			return nil, errTooLarge
		}
		return checkJSON(out)
	}
	return checkJSON(data)
}

// checkJSON returns data without the byte order mark some exporters write,
// or an error when it is plainly no Lottie file.
func checkJSON(data []byte) ([]byte, error) {
	data = bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))
	if !bytes.HasPrefix(bytes.TrimLeft(data, " \t\r\n"), []byte("{")) {
		return nil, errors.New("gglottie: not a Lottie animation")
	}
	return data, nil
}

// Bundle is a dotLottie archive, of version 1 or 2: one or more animations
// with the images they share. Its themes and state machines are not read.
type Bundle struct {
	files   map[string]*zip.File
	ids     []string
	initial string
	v2      bool
}

// OpenBundle reads the contents of a .lottie archive.
func OpenBundle(data []byte) (*Bundle, error) {
	r, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, fmt.Errorf("gglottie: %w", err)
	}
	b := &Bundle{files: map[string]*zip.File{}}
	var total uint64
	for _, f := range r.File {
		if total += f.UncompressedSize64; f.UncompressedSize64 > maxUnpacked || total > maxUnpacked {
			return nil, errTooLarge
		}
		b.files[strings.TrimPrefix(path.Clean("/"+f.Name), "/")] = f
	}
	raw, err := b.read("manifest.json")
	if err != nil {
		return nil, err
	}
	var manifest struct {
		// Version 1 archives write their own version here, "1.0" or
		// others; what tells them apart is where the animations are.
		ActiveAnimationID string `json:"activeAnimationId"`
		Initial           struct {
			Animation string `json:"animation"`
		} `json:"initial"`
		Animations []struct {
			ID string `json:"id"`
		} `json:"animations"`
	}
	if err := json.Unmarshal(raw, &manifest); err != nil {
		return nil, fmt.Errorf("gglottie: manifest.json: %w", err)
	}
	for _, a := range manifest.Animations {
		if _, ok := b.files["a/"+a.ID+".json"]; ok {
			b.v2 = true
		} else if _, ok := b.files["animations/"+a.ID+".json"]; !ok {
			continue
		}
		b.ids = append(b.ids, a.ID)
	}
	if len(b.ids) == 0 {
		return nil, errors.New("gglottie: the archive holds no animation")
	}
	b.initial = b.ids[0]
	for _, id := range []string{manifest.Initial.Animation, manifest.ActiveAnimationID} {
		if slices.Contains(b.ids, id) {
			b.initial = id
			break
		}
	}
	return b, nil
}

// Animations are the ids of the animations, in the archive's order.
func (b *Bundle) Animations() []string { return slices.Clone(b.ids) }

// Initial is the id of the animation the archive opens with.
func (b *Bundle) Initial() string { return b.initial }

// Animation is the Lottie JSON of an animation, with the images it takes
// from the archive embedded in it.
func (b *Bundle) Animation(id string) ([]byte, error) {
	if !slices.Contains(b.ids, id) {
		return nil, fmt.Errorf("gglottie: no animation %q in the archive", id)
	}
	animations, images := "animations/", "images/"
	if b.v2 {
		animations, images = "a/", "i/"
	}
	data, err := b.read(animations + id + ".json")
	if err != nil {
		return nil, err
	}
	if data, err = checkJSON(data); err != nil {
		return nil, err
	}
	return b.embed(data, images)
}

func (b *Bundle) read(name string) ([]byte, error) {
	f, ok := b.files[name]
	if !ok {
		return nil, fmt.Errorf("gglottie: no %s in the archive", name)
	}
	r, err := f.Open()
	if err != nil {
		return nil, fmt.Errorf("gglottie: %s: %w", name, err)
	}
	defer r.Close()
	// archive/zip ends the file at the size it declares, counted above.
	data, err := io.ReadAll(r)
	if err != nil {
		return nil, fmt.Errorf("gglottie: %s: %w", name, err)
	}
	return data, nil
}

// embed puts the images under dir that data names into it as data URLs.
// The rest of the file is left as it is written.
func (b *Bundle) embed(data []byte, dir string) ([]byte, error) {
	var file struct {
		Assets []json.RawMessage `json:"assets"`
	}
	if err := json.Unmarshal(data, &file); err != nil {
		return nil, fmt.Errorf("gglottie: %w", err)
	}
	total := len(data)
	for _, raw := range file.Assets {
		var asset struct {
			ID     string          `json:"id"`
			Name   string          `json:"p"`
			W      float64         `json:"w"`
			H      float64         `json:"h"`
			Layers json.RawMessage `json:"layers"`
		}
		if json.Unmarshal(raw, &asset) != nil || asset.Layers != nil ||
			asset.Name == "" || strings.HasPrefix(asset.Name, "data:") {
			continue
		}
		name := dir + path.Base(asset.Name)
		if _, ok := b.files[name]; !ok {
			continue // left for the engine to go without
		}
		image, err := b.read(name)
		if err != nil {
			return nil, err
		}
		if total += base64.StdEncoding.EncodedLen(len(image)); total > 2*maxUnpacked {
			return nil, errTooLarge
		}
		embedded, err := json.Marshal(struct {
			ID   string  `json:"id"`
			W    float64 `json:"w"`
			H    float64 `json:"h"`
			Dir  string  `json:"u"`
			Data string  `json:"p"`
			E    int     `json:"e"`
		}{asset.ID, asset.W, asset.H, "",
			"data:" + http.DetectContentType(image) + ";base64," + base64.StdEncoding.EncodeToString(image), 1})
		if err != nil {
			return nil, fmt.Errorf("gglottie: %w", err)
		}
		data = bytes.Replace(data, raw, embedded, 1)
	}
	return data, nil
}
