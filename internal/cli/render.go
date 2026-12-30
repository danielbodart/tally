package cli

import (
	"bytes"
	"context"
	"encoding/base64"
	"fmt"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/danielbodart/tally/internal/art"
	"github.com/danielbodart/tally/internal/config"
	"github.com/danielbodart/tally/internal/face"
	"github.com/danielbodart/tally/internal/module"
	"github.com/danielbodart/tally/internal/panel"
	"github.com/danielbodart/tally/internal/state"
	"github.com/danielbodart/tally/look/render"
	"github.com/danielbodart/tally/look/view"
)

// `tally render`: every face of a layout as PNG files, to review the
// design without the deck. With --live it also runs the status commands
// once (they only read) and draws what the deck would show now. With
// --config-mode it also draws the configuration mode.

var artDir = art.Dir

func (e *env) render(args []string, path string) error {
	out, ok, err := flag(args, "--out")
	if err != nil {
		return err
	}
	if !ok {
		return usageError("render needs --out DIR")
	}
	mods, done, err := e.modules()
	if err != nil {
		return err
	}
	defer done()
	cfg, err := config.Load(path, mods)
	if err != nil {
		return err
	}
	r, rs, err := drawing()
	if err != nil {
		return err
	}
	o := renderOptions{faces: slices.Contains(args, "--faces"), configMode: slices.Contains(args, "--config-mode"), mods: mods}
	if slices.Contains(args, "--live") {
		o.live = &live{art: art.New(e.artDir(), e.log)}
	}
	files, err := renderAll(cfg, out, r, rs, o)
	if err != nil {
		return err
	}
	e.print(fmt.Sprintf("wrote %d files to %s", len(files), out))
	return nil
}

// live is what render --live gets the covers with. The states come
// from the modules that read their sources once (module.Reader).
type live struct {
	art interface {
		Get(url string, done func(uri string))
	}
}

type renderOptions struct {
	// faces also writes each face alone, without the black margin of
	// the key area, as face-*.png.
	faces bool
	// configMode also writes the panels of the configuration mode, as
	// config-mode-*.png.
	configMode bool
	// live is nil for the sample faces only.
	live *live
	// mods are the modules: they give the sample states of their
	// sources. nil is none.
	mods *module.Registry
	// onSVG sees the SVG and the scale of each file before it is written.
	onSVG func(name, svg string, scale float64)
}

// SampleCover is a stand-in cover for the sample faces of the media key:
// a soft gradient, as a PNG would give.
var SampleCover = "data:image/svg+xml;base64," + base64.StdEncoding.EncodeToString([]byte(
	`<svg xmlns="http://www.w3.org/2000/svg" width="300" height="300"><defs><linearGradient id="g" x1="0" y1="0" x2="1" y2="1"><stop offset="0" stop-color="#1D6FA3"/><stop offset="0.55" stop-color="#7B3FA0"/><stop offset="1" stop-color="#E0663A"/></linearGradient></defs><rect width="300" height="300" fill="url(#g)"/><circle cx="210" cy="95" r="60" fill="#FFD36B" fill-opacity="0.85"/><path d="M0 230 Q75 170 150 220 T300 200 V300 H0z" fill="#10141F" fill-opacity="0.7"/></svg>`))

// holdSamples are the progress of the hold samples: the ring at 30 %,
// 70 % and full.
var holdSamples = []float64{0.3, 0.7, 1}

// renderAll writes the PNG files of every face of cfg into out, and the
// deck overview as deck.png, and gives the paths in the order written.
// key-*.png is the 120 px image the deck gets; face-*.png the face alone.
// The faces use the theme of cfg.
func renderAll(cfg *config.Config, out string, r render.Renderer, rs render.Rasterizer, o renderOptions) ([]string, error) {
	r.Layout = cfg.Theme
	if err := os.MkdirAll(out, 0o777); err != nil {
		return nil, err
	}
	var files []string
	write := func(name, svg string, scale float64) error {
		if o.onSVG != nil {
			o.onSVG(name, svg, scale)
		}
		img, err := rs.Rasterize(svg, scale)
		if err != nil {
			return fmt.Errorf("cannot draw %s: %w", name, err)
		}
		var b bytes.Buffer
		if err := png.Encode(&b, img); err != nil {
			return err
		}
		file := filepath.Join(out, name+".png")
		if err := os.WriteFile(file, b.Bytes(), 0o666); err != nil {
			return err
		}
		files = append(files, file)
		return nil
	}
	area := cfg.KeyArea
	drawKey := func(name string, f view.Face) (string, error) {
		image := r.Key(view.Key{Kind: view.KeyFace, Face: f, Area: area})
		if err := write("key-"+name, image, 2); err != nil {
			return "", err
		}
		if o.faces {
			if err := write("face-"+name, r.Face(f, render.FaceSize(area)), 2); err != nil {
				return "", err
			}
		}
		return image, nil
	}
	// now reads a status once, for --live, with the module that gives
	// its source (module.Reader). ok is false without --live, without a
	// status, or for a source that no module reads once.
	now := func(s config.Status) (state.State, bool) {
		if o.live == nil || !s.IsSet() {
			return state.State{}, false
		}
		for _, m := range o.mods.Modules() {
			rd, ok := m.(module.Reader)
			if !ok || !slices.Contains(m.Provides().Sources, s.Name) {
				continue
			}
			return rd.Read(context.Background(), cfg.Sections[m.Section().Key], s.SourceRef)
		}
		return state.State{}, false
	}

	// set writes the files of the keys and dials of one page, with the
	// prefix of the page in their names, and gives their images for the
	// overview. A slot of a page that it does not set shows the image of
	// the config's own slot.
	set := func(prefix string, ks [config.KeyCount]config.Key, ds [config.DialCount]*config.Dial, faces func(i int) keyFaces,
		under *[config.KeyCount]string, underPanels *[config.DialCount]string) ([config.KeyCount]string, [config.DialCount]string, error) {
		var keys [config.KeyCount]string
		var panels [config.DialCount]string
		pageKey := func(name string, f view.Face) (string, error) { return drawKey(prefix+name, f) }
		for i, key := range ks {
			if key == nil && under != nil {
				keys[i] = under[i]
				continue
			}
			first, err := renderKey(i, key, pageKey, now, o.live, samplesOf(o.mods, key), faces(i))
			if err != nil {
				return keys, panels, err
			}
			if first == "" {
				first = r.Key(view.Key{Kind: view.KeyBlank})
			}
			keys[i] = first
		}
		for i, dial := range ds {
			last := i == config.DialCount-1
			if dial == nil && underPanels != nil {
				panels[i] = underPanels[i]
				continue
			}
			blank := r.Panel(view.Panel{Kind: view.PanelBlank, Last: last})
			if dial == nil {
				panels[i] = blank
				if err := write(fmt.Sprintf("%sdial-%d-blank", prefix, i), blank, 2); err != nil {
					return keys, panels, err
				}
				continue
			}
			first := ""
			for _, s := range samplePanels(dial) {
				s.panel.Last = last
				svg := r.Panel(s.panel)
				if first == "" {
					first = svg
				}
				if err := write(fmt.Sprintf("%sdial-%d-%s", prefix, i, s.name), svg, 2); err != nil {
					return keys, panels, err
				}
			}
			if st, ok := now(dial.Status); ok {
				p := panel.View(dial.Panel, st, 0)
				p.Last = last
				first = r.Panel(p)
				if err := write(fmt.Sprintf("%sdial-%d-now", prefix, i), first, 2); err != nil {
					return keys, panels, err
				}
			}
			if first == "" {
				first = blank
			}
			panels[i] = first
		}
		return keys, panels, nil
	}
	keys, panels, err := set("", cfg.Keys, cfg.Dials, func(i int) keyFaces { return faceSamplesOf(o.mods, cfg, i) }, nil, nil)
	if err != nil {
		return nil, err
	}
	if err := write("deck", r.Deck(keys, panels), 2); err != nil {
		return nil, err
	}
	for _, pg := range cfg.Pages {
		prefix := "page-" + slug(pg.ID) + "-"
		pk, pp, err := set(prefix, pg.Keys, pg.Dials, func(int) keyFaces { return keyFaces{} }, &keys, &panels)
		if err != nil {
			return nil, err
		}
		if err := write(prefix+"deck", r.Deck(pk, pp), 2); err != nil {
			return nil, err
		}
	}
	if o.configMode {
		if err := renderConfigMode(cfg, r, write); err != nil {
			return nil, err
		}
	}
	return files, nil
}

// renderKey writes the files of one key and gives the image of the key
// for the overview: its first face, or its face now with --live. It gives
// "" for no key.
func renderKey(i int, key config.Key, drawKey func(string, view.Face) (string, error),
	now func(config.Status) (state.State, bool), l *live, samples []module.Sample, faces keyFaces) (string, error) {
	first := ""
	draw := func(name string, f view.Face) error {
		svg, err := drawKey(fmt.Sprintf("%d-%s", i, name), f)
		if err == nil && first == "" {
			first = svg
		}
		return err
	}
	switch k := key.(type) {
	case nil:
		return "", nil
	case *config.CommandKey:
		// keyFace is the face of a state, with its image: a sample
		// image, or the cover of --live.
		keyFace := func(st state.State) view.Face {
			f := face.Select(k.Face, k.States, st)
			cover := ""
			switch url := face.Image(k.Face, st); {
			case url == module.SampleArt:
				cover = SampleCover
			case url != "" && l != nil:
				cover = getCover(l.art, url)
			}
			if cover != "" {
				f.HasBackground = true
				f.Background = view.Background{Image: cover, Overlay: k.Face.ImageOverlay}
			}
			return f
		}
		live, isLive := now(k.Status)
		var failed view.Face
		var names []string
		switch {
		case len(faces.own) > 0:
			// The module of the key's status gives all its faces: the
			// generic samples, failure and hold faces are not drawn.
			for _, f := range faces.own {
				if err := draw(f.name, f.face); err != nil {
					return "", err
				}
			}
		case len(samples) > 0:
			// A source with samples: each sample, and the failure face
			// over the first sample without its image.
			for _, smp := range samples {
				if err := draw(smp.Name, keyFace(smp.State)); err != nil {
					return "", err
				}
			}
			failed = face.Select(k.Face, k.States, samples[0].State)
		default:
			names = make([]string, 0, len(k.States)+1)
			for _, s := range k.States {
				names = append(names, s.Name)
			}
			if !slices.Contains(names, "default") {
				names = append(names, "default")
			}
			for _, name := range names {
				st := state.State{Name: name, Values: live.Values}
				if name == "default" {
					st.Name = ""
				}
				if err := draw(slug(name), face.Select(k.Face, k.States, st)); err != nil {
					return "", err
				}
			}
			failed = face.Select(k.Face, k.States, state.State{})
		}
		hs := faces.other
		if len(faces.own) == 0 {
			failed.Warn = true
			if err := draw("failed", failed); err != nil {
				return "", err
			}
		}
		if k.LongPress != nil && len(faces.own) == 0 {
			for _, p := range holdSamples {
				f := face.Select(k.Face, k.States, state.State{})
				f.Hold = p
				hs = append(hs, sampleFace{fmt.Sprintf("hold-%d", int(p*100)), f})
			}
		}
		for _, h := range hs {
			if err := draw(h.name, h.face); err != nil {
				return "", err
			}
		}
		if isLive {
			svg, err := drawKey(fmt.Sprintf("%d-now", i), keyFace(live))
			if err != nil {
				return "", err
			}
			first = svg
		}
	}
	return first, nil
}

type sampleFace struct {
	name string
	face view.Face
}

// keyFaces are the sample faces that the modules give a key
// (module.FaceSampler). own are the faces of the module that gives the
// key's status source: they are all the samples of the key. other are
// the faces of the other modules, for example the recording-* and
// needs-missing faces of the audio module: they come after the generic
// samples, in the reverse order of the wiring. The last overlay wins
// over the ones before it, so its faces come first: the headset faces
// of the mic key before the faces of the audio module.
type keyFaces struct {
	own, other []sampleFace
}

func faceSamplesOf(mods *module.Registry, cfg *config.Config, i int) keyFaces {
	var out keyFaces
	k, ok := cfg.Keys[i].(*config.CommandKey)
	if !ok {
		return out
	}
	names := make([]string, 0, len(k.States))
	for _, s := range k.States {
		names = append(names, s.Name)
	}
	key := module.SampleKey{
		Slot:     cfg.KeySlot(i),
		Face:     func(st state.State) view.Face { return face.Select(k.Face, k.States, st) },
		Selected: func(st state.State) string { return face.SelectState(k.States, st) },
		Base:     face.Select(k.Face, nil, state.State{}),
		States:   names,
	}
	var others [][]sampleFace
	for _, m := range mods.Modules() {
		s, ok := m.(module.FaceSampler)
		if !ok {
			continue
		}
		parsed, ok := cfg.Sections[m.Section().Key]
		if !ok {
			continue
		}
		own := k.Status.IsSet() && slices.Contains(m.Provides().Sources, k.Status.Name)
		var faces []sampleFace
		for _, f := range s.SampleFaces(parsed, key) {
			faces = append(faces, sampleFace{slug(f.Name), f.Face})
		}
		if own {
			out.own = append(out.own, faces...)
		} else {
			others = append(others, faces)
		}
	}
	for j := len(others) - 1; j >= 0; j-- {
		out.other = append(out.other, others[j]...)
	}
	return out
}

// getCover waits for a cover, as the TS awaited it. It gives "" for none.
func getCover(c interface {
	Get(url string, done func(uri string))
}, url string) string {
	got := make(chan string, 1)
	c.Get(url, func(uri string) { got <- uri })
	return <-got
}

type samplePanel struct {
	name  string
	panel view.Panel
}

// samplesOf gives the sample states of a key's source, from the module
// that gives the source, or none.
func samplesOf(mods *module.Registry, key config.Key) []module.Sample {
	k, ok := key.(*config.CommandKey)
	if !ok || !k.Status.IsSet() {
		return nil
	}
	for _, m := range mods.Modules() {
		if s, ok := m.(module.Sampler); ok {
			if out := s.Samples(k.Status.Name); len(out) > 0 {
				return out
			}
		}
	}
	return nil
}

// samplePanels are the sample views of a dial's panel.
func samplePanels(d *config.Dial) []samplePanel {
	p := d.Panel
	out := func(s state.State) view.Panel { return panel.View(p, s, 0) }
	switch p.Kind {
	case panel.Level:
		return []samplePanel{{"live", out(state.New("live", "level", "40"))}, {"muted", out(state.New("muted", "level", "40"))},
			{"unknown", out(state.State{})}}
	case panel.Balance:
		pos := func(v string) view.Panel { return out(state.New("", "position", v)) }
		return []samplePanel{{"centre", pos("0")}, {"right-louder", pos("-30")},
			{"left-louder", pos("60")}, {"unknown", out(state.State{})}}
	case panel.List:
		l := p.List
		items := state.New("ready", "count", "4", l.CurrentField, "0",
			l.ItemField+".0", "First item", l.ValueField+".0", "1",
			l.ItemField+".1", "Second item", l.ValueField+".1", "2",
			l.ItemField+".2", "Third item", l.ValueField+".2", "3",
			l.ItemField+".3", "Fourth item", l.ValueField+".3", "4")
		list := func(cursor int, browsing bool) view.Panel {
			return view.Panel{Kind: view.PanelList, List: panel.ListView(p, items, cursor, browsing, nil)}
		}
		return []samplePanel{{"now", list(0, false)}, {"browsing", list(2, true)},
			{"empty", out(state.New("offline"))}}
	case panel.Text:
		return []samplePanel{{"text", out(state.State{})}}
	case panel.NowPlaying:
		return []samplePanel{
			{"playing", out(state.New("playing", "source", "Spotify",
				"title", "Everything In Its Right Place (Remastered)", "artist", "Radiohead",
				"position", "35", "length", "100"))},
			{"paused", out(state.New("paused", "source", "YouTube", "title", "Live at the BBC",
				"artist", "Radiohead", "position", "70", "length", "100"))},
			{"no-player", out(state.State{})},
		}
	}
	return []samplePanel{{"blank", view.Panel{Kind: view.PanelBlank}}}
}

// slug gives a file name part of a state name, as the TS did: lower
// case, each run of other characters than a-z and 0-9 as "-", no "-" at
// the ends, and "state" for none.
func slug(s string) string {
	// JavaScript's toLowerCase gives "i" and a combining dot for U+0130;
	// Go gives "i" only.
	s = strings.ToLower(strings.ReplaceAll(s, "\u0130", "i\u0307"))
	var b strings.Builder
	dash := false
	for _, c := range s {
		if c >= 'a' && c <= 'z' || c >= '0' && c <= '9' {
			if dash && b.Len() > 0 {
				b.WriteByte('-')
			}
			dash = false
			b.WriteRune(c)
		} else {
			dash = true
		}
	}
	if b.Len() == 0 {
		return "state"
	}
	return b.String()
}
