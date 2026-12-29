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
	"github.com/danielbodart/tally/internal/core"
	"github.com/danielbodart/tally/internal/face"
	"github.com/danielbodart/tally/internal/module"
	"github.com/danielbodart/tally/internal/modules/command"
	"github.com/danielbodart/tally/internal/modules/media"
	"github.com/danielbodart/tally/internal/panel"
	"github.com/danielbodart/tally/internal/platform"
	"github.com/danielbodart/tally/internal/provider"
	"github.com/danielbodart/tally/internal/render"
	"github.com/danielbodart/tally/internal/state"
	"github.com/danielbodart/tally/internal/status"
	"github.com/danielbodart/tally/internal/view"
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
	set := platform.Set{}
	isLive := slices.Contains(args, "--live")
	if isLive {
		set = e.platform(e.log)
		if set.Close != nil {
			defer set.Close()
		}
	}
	mods, err := modules(e.commands, set)
	if err != nil {
		return err
	}
	cfg, err := config.Load(path, mods)
	if err != nil {
		return err
	}
	r, rs, err := drawing()
	if err != nil {
		return err
	}
	o := renderOptions{faces: slices.Contains(args, "--faces"), configMode: slices.Contains(args, "--config-mode"), mods: mods}
	if isLive {
		run := e.commands.Run
		if run == nil {
			run = command.Run
		}
		o.live = &live{run: run, media: set.Media.Media, art: art.New(e.artDir(), e.log)}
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
	run   func(argv []string) command.Output
	media media.Media
	art   interface {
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

// fadeSamples are the progress of the fade samples: the start, 30 %,
// 70 % and full.
var fadeSamples = []float64{0, 0.3, 0.7, 1}

// waitSamples are the points of the waiting ring's lap in the samples.
var waitSamples = []float64{0.3, 0.7}

// atemStates are the ATEM key's states, in the order of the files.
var atemStates = []provider.FadeState{provider.FadeLive, provider.FadeBlack, provider.FadeTransition, provider.FadeOffline}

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
	// now reads a status once, for --live: a command, or the media
	// source. ok is false without --live, without a status, or for
	// another source.
	now := func(s config.Status) (state.State, bool) {
		if o.live == nil || !s.IsSet() {
			return state.State{}, false
		}
		switch s.Name {
		case core.ExecSource:
			out := o.live.run(s.Args)
			if out.Code != 0 {
				return state.State{}, true
			}
			return command.Parse(out.Stdout), true
		case media.Source:
			hosts, _ := cfg.Sections[media.Name].(map[string]string)
			if hosts == nil {
				hosts = media.DefaultHosts()
			}
			st, _ := media.Read(context.Background(), o.live.media, hosts)
			return st, true
		}
		return state.State{}, false
	}

	var keys [config.KeyCount]string
	for i, key := range cfg.Keys {
		first, err := renderKey(i, key, drawKey, now, o.live, samplesOf(o.mods, key))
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
		if st, ok := now(dial.Status); ok {
			p := panel.View(dial.Panel, st, 0)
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
	now func(config.Status) (state.State, bool), l *live, samples []module.Sample) (string, error) {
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
		failed := face.Select(status.AtemBase(k), nil, state.State{})
		failed.Warn = true
		if err := draw("failed", failed); err != nil {
			return "", err
		}
	case *config.CameraKey:
		for _, state := range config.CameraStates() {
			if state == "fading" {
				continue // see the fading samples below
			}
			if err := draw(state, status.CameraFace(k, state, provider.CameraUse{}, 0)); err != nil {
				return "", err
			}
		}
		failed := face.Select(status.CameraBase(k), nil, state.State{})
		failed.Warn = true
		samples := []sampleFace{
			{"live-app", status.CameraFace(k, "live", provider.CameraUse{On: true, App: "Zoom"}, 0)},
			{"failed", failed},
		}
		for _, state := range []string{"ready", "ftb"} {
			for _, p := range holdSamples {
				samples = append(samples, sampleFace{fmt.Sprintf("%s-hold-%d", state, int(p*100)), status.CameraFace(k, state, provider.CameraUse{}, p)})
			}
		}
		for _, p := range waitSamples {
			f := status.CameraFace(k, "starting", provider.CameraUse{}, 0)
			f.Hold = p
			samples = append(samples, sampleFace{fmt.Sprintf("starting-wait-%d", int(p*100)), f})
		}
		for _, target := range []string{"ftb", "ready", "live"} {
			for _, p := range fadeSamples {
				samples = append(samples, sampleFace{fmt.Sprintf("fading-%s-%d", target, int(p*100)), status.CameraFading(k, target, p)})
			}
		}
		for _, s := range samples {
			if err := draw(s.name, s.face); err != nil {
				return "", err
			}
		}
	case *config.CommandKey:
		// keyFace is the face of a state, with its image: a sample
		// image, or the cover of --live.
		keyFace := func(st state.State) view.Face {
			f := status.KeyFace(k, st, false, provider.Recording{})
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
		if len(samples) > 0 {
			// A source with samples: each sample, and the failure face
			// over the first sample without its image.
			for _, smp := range samples {
				if err := draw(smp.Name, keyFace(smp.State)); err != nil {
					return "", err
				}
			}
			failed = status.KeyFace(k, samples[0].State, false, provider.Recording{})
		} else {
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
		failed.Warn = true
		if err := draw("failed", failed); err != nil {
			return "", err
		}
		hs := append(append(headsetSamples(k, names), recordingSamples(k)...), needsSamples(k)...)
		if k.LongPress != nil {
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

// headsetSamples are the sample faces of a key with a "headset" object,
// as headset-*: for the output key, each state with the battery at 66%,
// and for the active state also charging, low, critical and Bluetooth;
// then Bluetooth when not active, and the headset off. For the mic key,
// the switch muted, Bluetooth mode, the headset off and the flash.
func headsetSamples(k *config.CommandKey, names []string) []sampleFace {
	on := provider.HeadsetState{Present: true, Connected: true, Battery: 66, Charge: provider.ChargeBattery, Mic: provider.MicLive}
	var out []sampleFace
	switch k.Headset.Role {
	case config.HeadsetOutput:
		active := ""
		for _, name := range names {
			line := name
			if name == "default" {
				line = ""
			} else if active == "" {
				active = name
			}
			out = append(out, sampleFace{"headset-" + slug(name), status.HeadsetFace(k, state.New(line), on)})
		}
		with := func(f func(*provider.HeadsetState)) provider.HeadsetState {
			s := on
			f(&s)
			return s
		}
		for _, s := range []struct {
			name, line string
			state      provider.HeadsetState
		}{
			{"charging", active, with(func(s *provider.HeadsetState) { s.Charge = provider.ChargeCharging })},
			{"low", active, with(func(s *provider.HeadsetState) { s.Battery = k.Headset.BatteryLow })},
			{"critical", active, with(func(s *provider.HeadsetState) { s.Battery = k.Headset.BatteryCritical })},
			{"bluetooth", active, with(func(s *provider.HeadsetState) { s.Bluetooth = true })},
			{"bluetooth-idle", "", with(func(s *provider.HeadsetState) { s.Bluetooth = true })},
			{"off", active, provider.HeadsetState{Present: true, Battery: -1}},
		} {
			if s.line == "" && s.name != "bluetooth-idle" {
				continue
			}
			out = append(out, sampleFace{"headset-" + s.name, status.HeadsetFace(k, state.New(s.line), s.state)})
		}
		base := status.HeadsetFace(k, state.New(active), on)
		out = append(out, sampleFace{"headset-hint-off", status.HeadsetOff(base)}, sampleFace{"headset-hint-bluetooth", status.BluetoothMode(base)})
	case config.HeadsetMic:
		muted := on
		muted.Mic = provider.MicMuted
		bt := on
		bt.Bluetooth = true
		none := provider.Recording{}
		out = append(out,
			sampleFace{"headset-muted", status.MicFace(k, state.New("muted"), muted, true, false, false, none)},
			sampleFace{"headset-bluetooth", status.MicFace(k, state.New("live"), bt, true, false, false, none)},
			sampleFace{"headset-off", status.MicFace(k, state.New(""), provider.HeadsetState{Present: true, Battery: -1}, true, false, false, none)},
			sampleFace{"headset-press", status.MicFace(k, state.New(""), muted, true, true, false, none)})
	}
	return out
}

// recordingSamples are the sample faces of a key with "recording", as
// recording-*: Firefox records, a program with no name, a name that is
// too wide, and nothing records.
func recordingSamples(k *config.CommandKey) []sampleFace {
	if !k.Recording {
		return nil
	}
	var out []sampleFace
	for _, s := range []struct {
		name string
		rec  provider.Recording
	}{
		{"firefox", provider.Recording{On: true, App: "Firefox"}},
		{"no-name", provider.Recording{On: true}},
		{"too-wide", provider.Recording{On: true, App: "Microsoft Teams (Preview)"}},
		{"ready", provider.Recording{}},
	} {
		out = append(out, sampleFace{"recording-" + s.name, status.CommandFace(k, state.New("live"), s.rec)})
	}
	return out
}

// needsSamples are the sample faces of a key with "needs", as
// needs-missing: the input that it needs is not there.
func needsSamples(k *config.CommandKey) []sampleFace {
	if len(k.Needs) == 0 {
		return nil
	}
	return []sampleFace{{"needs-missing", status.KeyFace(k, state.New("live"), true, provider.Recording{On: true})}}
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
