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
	"github.com/danielbodart/tally/internal/provider"
	"github.com/danielbodart/tally/internal/render"
	"github.com/danielbodart/tally/internal/status"
	"github.com/danielbodart/tally/internal/theme"
	"github.com/danielbodart/tally/internal/view"
)

// `tally render`: every face of a layout as PNG files, to review the
// design without the deck. With --live it also runs the status commands
// once (they only read) and draws what the deck would show now.

var artDir = art.Dir

func (e *env) render(args []string, path string) error {
	out, ok, err := flag(args, "--out")
	if err != nil {
		return err
	}
	if !ok {
		return usageError("render needs --out DIR")
	}
	cfg, err := config.Load(path)
	if err != nil {
		return err
	}
	r, rs, err := drawing()
	if err != nil {
		return err
	}
	o := renderOptions{faces: slices.Contains(args, "--faces")}
	if slices.Contains(args, "--live") {
		set := e.platform(e.log)
		if set.Close != nil {
			defer set.Close()
		}
		o.live = &live{runner: set.Runner, media: set.Media, art: art.New(e.artDir(), e.log)}
	}
	files, err := renderAll(cfg, out, r, rs, o)
	if err != nil {
		return err
	}
	e.print(fmt.Sprintf("wrote %d files to %s", len(files), out))
	return nil
}

// live is what render --live reads the state with.
type live struct {
	runner provider.Runner
	media  provider.Media
	art    interface {
		Get(url string, done func(uri string))
	}
}

type renderOptions struct {
	// faces also writes each face alone, without the black margin of
	// the key area, as face-*.png.
	faces bool
	// live is nil for the sample faces only.
	live *live
	// onSVG sees the SVG and the scale of each file before it is written.
	onSVG func(name, svg string, scale float64)
}

// SampleCover is a stand-in cover for the sample faces of the media key:
// a soft gradient, as a PNG would give.
var SampleCover = "data:image/svg+xml;base64," + base64.StdEncoding.EncodeToString([]byte(
	`<svg xmlns="http://www.w3.org/2000/svg" width="300" height="300"><defs><linearGradient id="g" x1="0" y1="0" x2="1" y2="1"><stop offset="0" stop-color="#1D6FA3"/><stop offset="0.55" stop-color="#7B3FA0"/><stop offset="1" stop-color="#E0663A"/></linearGradient></defs><rect width="300" height="300" fill="url(#g)"/><circle cx="210" cy="95" r="60" fill="#FFD36B" fill-opacity="0.85"/><path d="M0 230 Q75 170 150 220 T300 200 V300 H0z" fill="#10141F" fill-opacity="0.7"/></svg>`))

// atemStates are the ATEM key's states, in the order of the files.
var atemStates = []provider.FadeState{provider.FadeLive, provider.FadeBlack, provider.FadeTransition, provider.FadeOffline}

// renderAll writes the PNG files of every face of cfg into out, and the
// deck overview as deck.png, and gives the paths in the order written.
// key-*.png is the 120 px image the deck gets; face-*.png the face alone.
func renderAll(cfg *config.Config, out string, r render.Renderer, rs render.Rasterizer, o renderOptions) ([]string, error) {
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
			if err := write("face-"+name, r.Face(f, theme.Key.Size-2*area.Inset), 2); err != nil {
				return "", err
			}
		}
		return image, nil
	}
	// now runs a status once, for --live. ok is false without --live or
	// without a status.
	now := func(s config.Status) (string, bool) {
		if o.live == nil || !s.IsSet() {
			return "", false
		}
		return status.Run(context.Background(), s, o.live.runner, o.live.media).Stdout, true
	}

	var keys [config.KeyCount]string
	for i, key := range cfg.Keys {
		first, err := renderKey(i, key, drawKey, now, o.live)
		if err != nil {
			return nil, err
		}
		if first == "" {
			first = r.Key(view.Key{Kind: view.KeyBlank})
		}
		keys[i] = first
	}

	var panels [config.DialCount]string
	for i, dial := range cfg.Dials {
		last := i == config.DialCount-1
		blank := r.Panel(view.Panel{Kind: view.PanelBlank, Last: last})
		if dial == nil {
			panels[i] = blank
			if err := write(fmt.Sprintf("dial-%d-blank", i), blank, 2); err != nil {
				return nil, err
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
			if err := write(fmt.Sprintf("dial-%d-%s", i, s.name), svg, 2); err != nil {
				return nil, err
			}
		}
		if stdout, ok := now(dial.Status); ok {
			p := livePanel(dial, stdout)
			p.Last = last
			first = r.Panel(p)
			if err := write(fmt.Sprintf("dial-%d-now", i), first, 2); err != nil {
				return nil, err
			}
		}
		if first == "" {
			first = blank
		}
		panels[i] = first
	}
	if err := write("deck", r.Deck(keys, panels), 2); err != nil {
		return nil, err
	}
	return files, nil
}

// renderKey writes the files of one key and gives the image of the key
// for the overview: its first face, or its face now with --live. It gives
// "" for no key.
func renderKey(i int, key config.Key, drawKey func(string, view.Face) (string, error),
	now func(config.Status) (string, bool), l *live) (string, error) {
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
	case *config.AtemKey:
		for _, state := range atemStates {
			if err := draw(string(state), status.AtemFace(k, state)); err != nil {
				return "", err
			}
		}
		base := status.Merge(config.Face{
			Icon:     config.BuiltinIcon("fade-to-black"),
			IconName: "fade-to-black",
			Label:    ptr("Fade to black"),
		}, k.Face)
		failed := status.SelectFace(base, nil, "")
		failed.Warn = true
		if err := draw("failed", failed); err != nil {
			return "", err
		}
	case *config.MediaKey:
		sample := func(state string) *status.Track {
			return &status.Track{Status: state, Source: "Spotify", Title: "Below zero", Artist: "Kimo Sounds"}
		}
		failed := status.MediaFace(k, sample("playing"), "")
		failed.Warn = true
		for _, s := range []struct {
			name string
			face view.Face
		}{
			{"playing-art", status.MediaFace(k, sample("playing"), SampleCover)},
			{"paused-art", status.MediaFace(k, sample("paused"), SampleCover)},
			{"playing", status.MediaFace(k, sample("playing"), "")},
			{"no-player", status.MediaFace(k, nil, "")},
			{"failed", failed},
		} {
			if err := draw(s.name, s.face); err != nil {
				return "", err
			}
		}
		if stdout, ok := now(k.Status); ok {
			var track *status.Track
			cover := ""
			if t, ok := status.ParseTrack(stdout, k.Hosts); ok {
				track = &t
				if t.Art != "" && k.Art {
					cover = getCover(l.art, t.Art)
				}
			}
			svg, err := drawKey(fmt.Sprintf("%d-now", i), status.MediaFace(k, track, cover))
			if err != nil {
				return "", err
			}
			first = svg
		}
	case *config.CommandKey:
		stdout, isLive := now(k.Status)
		var extra []string
		if isLive {
			if lines := status.OutputLines(stdout); len(lines) > 1 {
				extra = lines[1:]
			}
		}
		names := make([]string, 0, len(k.States)+1)
		for _, s := range k.States {
			names = append(names, s.Name)
		}
		if !slices.Contains(names, "default") {
			names = append(names, "default")
		}
		for _, name := range names {
			line := name
			if name == "default" {
				line = ""
			}
			out := strings.Join(append([]string{line}, extra...), "\n")
			if err := draw(slug(name), status.SelectFace(k.Face, k.States, out)); err != nil {
				return "", err
			}
		}
		failed := status.SelectFace(k.Face, k.States, "")
		failed.Warn = true
		if err := draw("failed", failed); err != nil {
			return "", err
		}
		if isLive {
			svg, err := drawKey(fmt.Sprintf("%d-now", i), status.SelectFace(k.Face, k.States, stdout))
			if err != nil {
				return "", err
			}
			first = svg
		}
	}
	return first, nil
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

// samplePanels are the sample views of a dial's panel.
func samplePanels(d *config.Dial) []samplePanel {
	p := d.Panel
	switch p.Kind {
	case config.PanelLevel:
		level := func(value float64, has, muted bool) view.Panel {
			return view.Panel{Kind: view.PanelLevel, Level: view.Level{Label: p.Label, Value: value, HasValue: has,
				Muted: muted, Badge: p.Badge, Color: p.Color}}
		}
		return []samplePanel{{"live", level(40, true, false)}, {"muted", level(40, true, true)}, {"unknown", level(0, false, false)}}
	case config.PanelBalance:
		balance := func(position float64, has bool) view.Panel {
			return view.Panel{Kind: view.PanelBalance, Balance: view.Balance{Left: p.Left, Right: p.Right,
				Position: position, HasPosition: has, LeftColor: p.LeftColor, RightColor: p.RightColor}}
		}
		return []samplePanel{{"centre", balance(0, true)}, {"right-louder", balance(-30, true)},
			{"left-louder", balance(60, true)}, {"unknown", balance(0, false)}}
	case config.PanelNowPlaying:
		playing := func(t view.Track) view.Panel {
			return view.Panel{Kind: view.PanelNowPlaying, NowPlaying: view.NowPlaying{HasTrack: true, Track: t}}
		}
		return []samplePanel{
			{"playing", playing(view.Track{Status: "playing", Source: "Spotify",
				Title: "Everything In Its Right Place (Remastered)", Artist: "Radiohead", Progress: 0.35, HasProgress: true})},
			{"paused", playing(view.Track{Status: "paused", Source: "YouTube", Title: "Live at the BBC",
				Artist: "Radiohead", Progress: 0.7, HasProgress: true})},
			{"no-player", view.Panel{Kind: view.PanelNowPlaying}},
		}
	}
	return []samplePanel{{"blank", view.Panel{Kind: view.PanelBlank}}}
}

// livePanel is a dial's panel for a status output.
func livePanel(d *config.Dial, stdout string) view.Panel {
	p := d.Panel
	switch p.Kind {
	case config.PanelLevel:
		v, muted, ok := status.ParseLevel(stdout)
		return view.Panel{Kind: view.PanelLevel, Level: view.Level{Label: p.Label, Value: v, HasValue: ok,
			Muted: ok && muted, Badge: p.Badge, Color: p.Color}}
	case config.PanelBalance:
		pos, ok := status.ParseBalance(stdout)
		return view.Panel{Kind: view.PanelBalance, Balance: view.Balance{Left: p.Left, Right: p.Right,
			Position: pos, HasPosition: ok, LeftColor: p.LeftColor, RightColor: p.RightColor}}
	case config.PanelNowPlaying:
		t, ok := status.ParseTrack(stdout, p.Hosts)
		if !ok {
			return view.Panel{Kind: view.PanelNowPlaying}
		}
		track := view.Track{Status: t.Status, Source: t.Source, Title: t.Title, Artist: t.Artist}
		if t.HasPosition && t.HasLength {
			track.Progress, track.HasProgress = t.Position/t.Length, true
		}
		return view.Panel{Kind: view.PanelNowPlaying, NowPlaying: view.NowPlaying{HasTrack: true, Track: track}}
	}
	return view.Panel{Kind: view.PanelBlank}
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

func ptr(s string) *string { return &s }
