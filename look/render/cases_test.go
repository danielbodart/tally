package render

import (
	"encoding/base64"
	"fmt"
	"os"
	"testing"

	"github.com/danielbodart/tally/internal/golden"
	"github.com/danielbodart/tally/jsfmt"
	"github.com/danielbodart/tally/look/theme"
	"github.com/danielbodart/tally/look/view"
)

// The views of the golden cases, as scripts/golden.ts made them. The
// cases of `tally render` (render/...) need the config and the engine, so
// unit U6 checks them (G5).

// SampleCover is the stand-in cover of `tally render` (SAMPLE_COVER in src/render.ts).
var sampleCover = "data:image/svg+xml;base64," + base64.StdEncoding.EncodeToString([]byte(
	`<svg xmlns="http://www.w3.org/2000/svg" width="300" height="300"><defs><linearGradient id="g" x1="0" y1="0" x2="1" y2="1"><stop offset="0" stop-color="#1D6FA3"/><stop offset="0.55" stop-color="#7B3FA0"/><stop offset="1" stop-color="#E0663A"/></linearGradient></defs><rect width="300" height="300" fill="url(#g)"/><circle cx="210" cy="95" r="60" fill="#FFD36B" fill-opacity="0.85"/><path d="M0 230 Q75 170 150 220 T300 200 V300 H0z" fill="#10141F" fill-opacity="0.7"/></svg>`))

// redCover is the red cover of test/media.test.ts.
var redCover = "data:image/svg+xml;base64," + base64.StdEncoding.EncodeToString([]byte(
	`<svg xmlns="http://www.w3.org/2000/svg" width="10" height="10"><rect width="10" height="10" fill="#FF0000"/></svg>`))

func fileURI(t testing.TB, mime, name string) string {
	data, err := os.ReadFile(golden.Path(name))
	if err != nil {
		t.Fatal(err)
	}
	return "data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(data)
}

func icon(name string) *theme.Icon {
	i, ok := theme.IconOf(name)
	if !ok {
		panic("unknown icon " + name)
	}
	return &i
}

func bg(image string, overlay float64) (bool, view.Background) {
	return true, view.Background{Image: image, Overlay: overlay}
}

type svgCase struct {
	name string
	svg  func(Renderer) string
}

func keyCase(name string, f view.Face, a view.KeyArea) svgCase {
	return svgCase{"keys/" + name, func(r Renderer) string { return r.Key(view.Key{Kind: view.KeyFace, Face: f, Area: a}) }}
}

func panelCase(name string, p view.Panel) svgCase {
	return svgCase{"panels/" + name, func(r Renderer) string { return r.Panel(p) }}
}

var (
	zeroArea = view.KeyArea{}
	danArea  = view.KeyArea{Inset: 3, X: -3, Y: -3}
)

func goldenCases(t testing.TB) []svgCase {
	var cs []svgCase
	key := func(name string, f view.Face, a view.KeyArea) { cs = append(cs, keyCase(name, f, a)) }
	for _, tone := range theme.ToneNames() {
		name := tone
		if tone == theme.RunningTone {
			name = "pending" // its name in the TypeScript tally
		}
		// The icons of the TS tally: the first 13.
		for _, ic := range theme.IconNames()[:13] {
			key("tone-"+name+"-"+ic, view.Face{Icon: icon(ic), Label: "Label", Sub: "Sub", Tone: tone}, zeroArea)
		}
	}
	key("blank", view.Face{Tone: "idle"}, zeroArea)
	cs = append(cs, svgCase{"keys/blank-key", func(r Renderer) string { return r.Key(view.Key{}) }})
	labels := [][2]string{
		{"mic", "Mic"}, {"speakers", "Speakers"}, {"fade", "Fade to black"}, {"fox", "The quick brown fox jumps"},
		{"one-word-overflow", "Supercalifragilisticexpialidocious"}, {"many-words-overflow", "Alpha Bravo Charlie Delta Echo Foxtrot Golf"},
		{"arctis", "Arctis Nova 3X"}, {"wide", "WWWW MMMM WWWW"}, {"even-split", "Left side Right side"},
		{"spaces", "  Spaced   out  "}, {"kern", "AVATAR To Ya"}, {"ligatures", "Office fluff"}, {"digits", "0123456789"},
	}
	for _, l := range labels {
		key("label-"+l[0], view.Face{Icon: icon("speaker"), Label: l[1], Sub: "Sub", Tone: "idle"}, zeroArea)
		key("label-"+l[0]+"-noicon", view.Face{Label: l[1], Tone: "idle"}, zeroArea)
		f := view.Face{Icon: icon("pause"), Label: l[1], Sub: "Playing", Tone: "idle"}
		f.HasBackground, f.Background = bg(redCover, 0.55)
		key("label-"+l[0]+"-cover", f, zeroArea)
	}
	key("parts-icon-only", view.Face{Icon: icon("mic"), Tone: "idle"}, zeroArea)
	key("parts-label-only", view.Face{Label: "Label", Tone: "idle"}, zeroArea)
	key("parts-sub-only", view.Face{Sub: "Only sub", Tone: "idle"}, zeroArea)
	key("parts-icon-sub", view.Face{Icon: icon("camera"), Sub: "On", Tone: "on"}, zeroArea)
	key("parts-label-sub", view.Face{Label: "Label", Sub: "Sub", Tone: "active"}, zeroArea)
	key("parts-long-sub", view.Face{Icon: icon("mic"), Label: "Mic", Sub: "A long state word here", Tone: "idle"}, zeroArea)
	key("custom-icon", view.Face{Icon: &theme.Icon{D: "M4 4h16v16H4z M8 8l8 8"}, Label: "Custom", Tone: "idle"}, zeroArea)
	key("custom-icon-filled", view.Face{Icon: &theme.Icon{D: "M12 2l10 20H2z", Filled: true}, Label: "Filled", Tone: "alert"}, zeroArea)
	key("custom-icon-solid", view.Face{Icon: &theme.Icon{D: "M12 3a9 9 0 1 1 0 18a9 9 0 1 1 0-18z", Solid: "M12 3a9 9 0 0 1 0 18z"}, Label: "Solid", Tone: "live"}, zeroArea)
	key("text-escape", view.Face{Label: "R&B <live>", Sub: `Say "hi" it's`, Tone: "idle"}, zeroArea)
	key("text-sharp-s", view.Face{Label: "Straße", Sub: "ß", Tone: "idle"}, zeroArea)
	key("text-accents", view.Face{Label: "Café crème", Sub: "Éé", Tone: "idle"}, zeroArea)
	key("text-ellipsis-char", view.Face{Label: "Wait…", Sub: "–", Tone: "idle"}, zeroArea)
	key("text-not-in-font", view.Face{Label: "日本 OK", Tone: "idle"}, zeroArea)
	key("warn-command", view.Face{Icon: icon("mic"), Label: "Mic", Sub: "Live", Tone: "live", Warn: true}, zeroArea)
	key("warn-active", view.Face{Icon: icon("speaker"), Label: "Speakers", Sub: "Active", Tone: "active", Warn: true}, danArea)
	wc := view.Face{Icon: icon("pause"), Label: "Spotify", Sub: "Playing", Tone: "idle", Warn: true}
	wc.HasBackground, wc.Background = bg(redCover, 0.55)
	key("warn-cover", wc, zeroArea)
	pngCover := fileURI(t, "image/png", "covers/cover.png")
	jpegCover := fileURI(t, "image/jpeg", "covers/cover.jpg")
	for _, c := range [][2]string{{"sample", sampleCover}, {"red", redCover}, {"png", pngCover}, {"jpeg", jpegCover}} {
		for _, o := range []float64{0, 0.5, 0.55, 1} {
			f := view.Face{Icon: icon("pause"), Label: "Spotify", Sub: "Playing", Tone: "idle"}
			f.HasBackground, f.Background = bg(c[1], o)
			key(fmt.Sprintf("cover-%s-%s", c[0], jsfmt.String(o)), f, danArea)
		}
	}
	for _, o := range [][2]any{{"2", 2.0}, {"neg", -1.0}} {
		f := view.Face{Icon: icon("play"), Label: "Clamp", Tone: "idle"}
		f.HasBackground, f.Background = bg(redCover, o[1].(float64))
		key("cover-overlay-"+o[0].(string), f, zeroArea)
	}
	cz := view.Face{Icon: icon("pause"), Label: "Spotify", Sub: "Playing", Tone: "idle"}
	cz.HasBackground, cz.Background = bg(jpegCover, 0.55)
	key("cover-zero-area", cz, zeroArea)
	areas := []struct {
		name string
		a    view.KeyArea
	}{
		{"zero", zeroArea}, {"dan", danArea}, {"test", view.KeyArea{Inset: 3, X: -3}},
		{"i5x2y-5", view.KeyArea{Inset: 5, X: 2, Y: -5}}, {"i7", view.KeyArea{Inset: 7}},
		{"i40", view.KeyArea{Inset: 40}}, {"i40x40y-40", view.KeyArea{Inset: 40, X: 40, Y: -40}},
	}
	for _, a := range areas {
		key("area-"+a.name, view.Face{Icon: icon("speaker"), Label: "Speakers", Sub: "Active", Tone: "active"}, a.a)
		size := FaceSize(a.a)
		cs = append(cs, svgCase{"keys/face-" + a.name, func(r Renderer) string {
			return r.Face(view.Face{Icon: icon("mic"), Label: "Mic", Sub: "Live", Tone: "live"}, size)
		}})
	}
	// The media key and the ATEM key, as the engine builds their faces.
	for _, mk := range []struct {
		name, label, tone, pausedSub string
		overlay                      float64
	}{{"default", "Spotify", "idle", "Paused", 0.55}, {"tuned", "Music", "on", "Hold", 0.3}} {
		for _, s := range []struct{ status, icon, sub string }{{"playing", "pause", "Playing"}, {"paused", "play", mk.pausedSub}, {"stopped", "play", "Stopped"}} {
			f := view.Face{Icon: icon(s.icon), Label: mk.label, Sub: s.sub, Tone: mk.tone}
			key("media-"+mk.name+"-"+s.status, f, danArea)
			f.HasBackground, f.Background = bg(sampleCover, mk.overlay)
			key("media-"+mk.name+"-"+s.status+"-art", f, danArea)
		}
		key("media-"+mk.name+"-none", view.Face{Icon: icon("play"), Label: "Media", Sub: "No player", Tone: "dim"}, danArea)
	}
	for _, s := range [][3]string{{"live", "Live", "idle"}, {"black", "Black", "alert"}, {"transition", "Fading", theme.RunningTone}, {"offline", "Offline", "dim"}} {
		key("atem-"+s[0], view.Face{Icon: icon("fade-to-black"), Label: "Fade to black", Sub: s[1], Tone: s[2]}, danArea)
	}

	// Panels.
	panel := func(name string, p view.Panel) { cs = append(cs, panelCase(name, p)) }
	panel("blank", view.Panel{})
	panel("blank-last", view.Panel{Last: true})
	lv := func(l view.Level) view.Panel { return view.Panel{Kind: view.PanelLevel, Level: l} }
	for _, v := range []float64{0, 16, 40, 99.5, 100, 150, -5, 0.4} {
		panel("level-"+jsfmt.String(v), lv(view.Level{Label: "Volume", Value: v, HasValue: true}))
	}
	panel("level-unknown", lv(view.Level{Label: "Volume"}))
	panel("level-muted", lv(view.Level{Label: "Mic", Value: 100, HasValue: true, Muted: true, Badge: true}))
	panel("level-muted-nobadge", lv(view.Level{Label: "Mic", Value: 40, HasValue: true, Muted: true}))
	panel("level-badge", lv(view.Level{Label: "Mic", Value: 100, HasValue: true, Badge: true}))
	panel("level-badge-unknown", lv(view.Level{Label: "Mic", Badge: true}))
	panel("level-colour", lv(view.Level{Label: "Music", Value: 70, HasValue: true, Color: "#4dA3ff"}))
	panel("level-long-label", lv(view.Level{Label: "A very long caption for a level", Value: 55, HasValue: true}))
	vol16 := lv(view.Level{Label: "Volume", Value: 16, HasValue: true})
	p := vol16
	p.Last = true
	panel("level-last", p)
	p = vol16
	p.Warn = true
	panel("level-warn", p)
	p.Last = true
	panel("level-warn-last", p)
	bal := func(b view.Balance) view.Panel { return view.Panel{Kind: view.PanelBalance, Balance: b} }
	for _, pos := range []float64{-100, -30, -0.5, 0, 0.5, 30, 60, 100} {
		panel("balance-"+jsfmt.String(pos), bal(view.Balance{Left: "Voices", Right: "Music", Position: pos, HasPosition: true, LeftColor: "#FFB000", RightColor: "#4DA3FF"}))
	}
	panel("balance-unknown", bal(view.Balance{Left: "Voices", Right: "Music"}))
	panel("balance-default-colours", bal(view.Balance{Left: "Music", Right: "Voices", Position: -30, HasPosition: true}))
	np := func(t view.Track) view.Panel {
		return view.Panel{Kind: view.PanelNowPlaying, NowPlaying: view.NowPlaying{HasTrack: true, Track: t}}
	}
	song := "Everything In Its Right Place (Remastered)"
	playing := np(view.Track{Status: "playing", Source: "Spotify", Title: song, Artist: "Radiohead", Progress: 0.35, HasProgress: true})
	for _, c := range []struct {
		name string
		p    view.Panel
	}{
		{"playing", playing},
		{"paused", np(view.Track{Status: "paused", Source: "YouTube", Title: "Live at the BBC", Artist: "Radiohead", Progress: 0.7, HasProgress: true})},
		{"stopped", np(view.Track{Status: "stopped", Source: "vlc", HasProgress: true})},
		{"no-player", view.Panel{Kind: view.PanelNowPlaying}},
		{"no-progress", np(view.Track{Status: "playing", Source: "Firefox", Title: "Short", Artist: "Someone"})},
		{"progress-tiny", np(view.Track{Status: "playing", Source: "Spotify", Title: "T", Artist: "A", Progress: 0.001, HasProgress: true})},
		{"progress-full", np(view.Track{Status: "playing", Source: "Spotify", Title: "T", Artist: "A", Progress: 1, HasProgress: true})},
		{"progress-over", np(view.Track{Status: "playing", Source: "Spotify", Title: "T", Artist: "A", Progress: 2.5, HasProgress: true})},
		{"long-source-paused", np(view.Track{Status: "paused", Source: "A very long source name for the tag", Title: song, Artist: "Radiohead and friends and more friends", Progress: 0.5, HasProgress: true})},
		{"escape", np(view.Track{Status: "playing", Source: "R&B <fm>", Title: `"Quotes" & 'apostrophes'`, Artist: "<b>", Progress: 0.2, HasProgress: true})},
		{"unicode", np(view.Track{Status: "playing", Source: "Straße", Title: "Café Straße …", Artist: "Björk", Progress: 0.2, HasProgress: true})},
		{"spaces-cut", np(view.Track{Status: "playing", Source: "Spotify", Title: "Word word word word word word word word", Artist: "x", Progress: 0.2, HasProgress: true})},
	} {
		panel("now-"+c.name, c.p)
	}
	p = playing
	p.Last = true
	panel("now-playing-last", p)
	p.Warn = true
	panel("now-playing-warn-last", p)

	// Calibration: the key pattern and the four panels.
	for _, a := range []struct {
		name string
		a    view.KeyArea
	}{{"zero", zeroArea}, {"dan", danArea}, {"i7", view.KeyArea{Inset: 7}}, {"test", view.KeyArea{Inset: 3, X: -3}}} {
		a := a
		cs = append(cs, svgCase{"calibration/key-" + a.name, func(r Renderer) string { return r.Key(view.Key{Kind: view.KeyCalibration, Area: a.a}) }})
		for i := 0; i < 4; i++ {
			i := i
			cs = append(cs, svgCase{fmt.Sprintf("calibration/panel-%s-%d", a.name, i), func(r Renderer) string {
				return r.Panel(view.Panel{Kind: view.PanelCalibration, Calibration: view.Calibration{Index: i, Area: a.a}})
			}})
		}
	}

	// The README picture: the same faces as scripts/docs-image.ts.
	cs = append(cs, svgCase{"docs/deck", func(r Renderer) string {
		k := func(f view.Face) string { return r.Key(view.Key{Kind: view.KeyFace, Face: f}) }
		spot := view.Face{Icon: icon("pause"), Label: "Spotify", Sub: "Playing", Tone: "idle"}
		spot.HasBackground, spot.Background = bg(sampleCover, 0.55)
		keys := [8]string{
			k(view.Face{Icon: icon("mic"), Label: "Mic", Sub: "Live", Tone: "live"}),
			k(view.Face{Icon: icon("speaker"), Label: "Speakers", Sub: "Active", Tone: "active"}),
			k(view.Face{Icon: icon("headset"), Label: "Headset", Sub: "Ready", Tone: "idle"}),
			k(view.Face{Icon: icon("camera"), Label: "Camera", Sub: "On", Tone: "on"}),
			k(view.Face{Icon: icon("previous"), Label: "Previous", Tone: "idle"}),
			k(spot),
			k(view.Face{Icon: icon("next"), Label: "Next", Tone: "idle"}),
			k(view.Face{Icon: icon("fade-to-black"), Label: "Fade to black", Sub: "Live", Tone: "idle"}),
		}
		panels := [4]string{
			r.Panel(lv(view.Level{Label: "Mic", Value: 100, HasValue: true, Badge: true})),
			r.Panel(vol16),
			r.Panel(bal(view.Balance{Left: "Voices", Right: "Music", Position: 30, HasPosition: true, LeftColor: "#FFB000", RightColor: "#4DA3FF"})),
			r.Panel(view.Panel{Kind: view.PanelNowPlaying, Last: true, NowPlaying: view.NowPlaying{HasTrack: true, Track: view.Track{
				Status: "playing", Source: "Spotify", Title: "Everything In Its Right Place", Artist: "Radiohead", Progress: 0.42, HasProgress: true}}}),
		}
		return r.Deck(keys, panels)
	}})
	return cs
}
