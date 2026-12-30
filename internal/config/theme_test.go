package config

import (
	"testing"

	"github.com/danielbodart/tally/look/theme"
)

func TestThemeAbsentIsTheDefault(t *testing.T) {
	for _, text := range []string{`{}`, `{"theme": {}}`, `{"theme": {"key": {}, "panel": {"nowPlaying": {}}}}`} {
		if got := mustParse(t, text).Theme; got != theme.Defaults() {
			t.Errorf("%s: got %+v", text, got)
		}
	}
}

func TestThemeEveryField(t *testing.T) {
	cfg := mustParse(t, `{"theme": {
		"key": {
			"iconSize": 44, "minIconSize": 20, "iconAloneSize": 60, "labelSize": 19, "minLabelSize": 11, "subSize": 14, "strokeWidth": 2.5,
			"padX": 6, "padY": 5, "iconToLabel": 9, "labelToSub": 6, "linePitch": 1.1, "letterSpacing": 0.05,
			"cornerRadius": 9, "borderWidth": 4, "labelWeight": 700, "subWeight": 600
		},
		"panel": {
			"padTop": 15, "padRight": 17, "padBottom": 12, "padLeft": 16,
			"captionSize": 14, "captionWeight": 700, "captionSpacing": 0.1,
			"bigSize": 32, "valueSize": 24, "figureWeight": 600, "captionToValue": 5, "badgeGap": 8,
			"barHeight": 8, "markerSize": 18, "tickWidth": 3, "tickOverhang": 5,
			"nowPlaying": {
				"padTop": 14, "padRight": 15, "padBottom": 13, "padLeft": 12,
				"titleSize": 20, "titleWeight": 600, "artistSize": 16, "artistWeight": 600,
				"captionToTitle": 9, "titleToArtist": 6,
				"tagSize": 12, "tagWeight": 600, "tagPadX": 4, "tagPadY": 3, "tagRadius": 2, "tagGap": 6, "barHeight": 4
			}
		},
		"blink": {"on": 700, "off": 300},
		"gestures": {"longPress": 600, "doubleTap": 300, "holdFrom": 150},
		"list": {"idleMs": 3000},
		"strip": {"errors": false, "progress": true, "holdMs": 3000, "failMs": 60000}
	}}`)
	want := theme.Layout{
		Key: theme.KeyLayout{
			Icon: 44, MinIcon: 20, IconAlone: 60, Label: 19, MinLabel: 11, Sub: 14, StrokeWidth: 2.5,
			PadX: 6, PadY: 5, IconToLabel: 9, LabelToSub: 6, LinePitch: 1.1, LetterSpacing: 0.05, Radius: 9, Border: 4,
			LabelWeight: 700, SubWeight: 600,
		},
		Panel: theme.PanelLayout{
			PadTop: 15, PadRight: 17, PadBottom: 12, PadLeft: 16,
			Caption: 14, CaptionWeight: 700, CaptionSpacing: 0.1,
			Big: 32, Value: 24, FigureWeight: 600, CaptionToValue: 5, BadgeGap: 8,
			Bar: 8, Marker: 18, TickWidth: 3, TickOverhang: 5,
			Now: theme.NowLayout{
				PadTop: 14, PadRight: 15, PadBottom: 13, PadLeft: 12,
				Title: 20, TitleWeight: 600, Artist: 16, ArtistWeight: 600,
				CaptionToTitle: 9, TitleToArtist: 6,
				Tag: 12, TagWeight: 600, TagPadX: 4, TagPadY: 3, TagRadius: 2, TagGap: 6, Bar: 4,
			},
		},
		Blink:    theme.BlinkLayout{On: 700, Off: 300},
		Gestures: theme.GestureLayout{LongPress: 600, DoubleTap: 300, HoldFrom: 150},
		List:     theme.ListLayout{Idle: 3000},
		Strip:    theme.StripLayout{Errors: false, Progress: true, HoldFor: 3000, FailFor: 60000},
	}
	if cfg.Theme != want {
		t.Errorf("got  %+v\nwant %+v", cfg.Theme, want)
	}
}

// A short form sets both of its long forms.
func TestThemeShortForms(t *testing.T) {
	cfg := mustParse(t, `{"theme": {"key": {"padding": 6}, "panel": {"padX": 16, "padY": 12, "nowPlaying": {"padX": 14, "padY": 15}}}}`)
	l := cfg.Theme
	if l.Key.PadX != 6 || l.Key.PadY != 6 {
		t.Errorf("key %+v", l.Key)
	}
	if p := l.Panel; p.PadLeft != 16 || p.PadRight != 16 || p.PadTop != 12 || p.PadBottom != 12 {
		t.Errorf("panel %+v", p)
	}
	if n := l.Panel.Now; n.PadLeft != 14 || n.PadRight != 14 || n.PadTop != 15 || n.PadBottom != 15 {
		t.Errorf("now playing %+v", n)
	}
	// A short form and a long form of another side go together.
	cfg = mustParse(t, `{"theme": {"panel": {"padX": 16, "padTop": 10}}}`)
	if p := cfg.Theme.Panel; p.PadLeft != 16 || p.PadRight != 16 || p.PadTop != 10 || p.PadBottom != 14 {
		t.Errorf("mixed %+v", p)
	}
}

func TestThemeFieldsHaveLabelsAndSteps(t *testing.T) {
	for _, f := range ThemeFields() {
		if f.Label == "" || f.Step <= 0 || f.Min >= f.Max {
			t.Errorf("%s.%s: %+v", f.Section, f.Name, f)
		}
		d := theme.Defaults()
		if v := f.Get(&d); v < f.Min || v > f.Max {
			t.Errorf("%s.%s: default %v is out of %v..%v", f.Section, f.Name, v, f.Min, f.Max)
		}
	}
}

func TestThemeOneFieldKeepsTheOthers(t *testing.T) {
	want := theme.Defaults()
	want.Key.Label = 20
	want.Panel.Now.Title = 22
	if got := mustParse(t, `{"theme": {"key": {"labelSize": 20}, "panel": {"nowPlaying": {"titleSize": 22}}}}`).Theme; got != want {
		t.Errorf("got %+v", got)
	}
}

func TestThemeRefusals(t *testing.T) {
	for _, c := range []struct{ text, want string }{
		{`{"theme": 1}`, "config.theme: must be an object"},
		{`{"theme": null}`, "config.theme: must be an object"},
		{`{"theme": {"colours": {}}}`, "config.theme.colours: unknown field; expected one of preset, key, panel, blink, gestures, list, strip, colors"},
		{`{"theme": {"colors": []}}`, "config.theme.colors: must be an object"},
		{`{"theme": {"strip": {"errorMs": 4000}}}`, `config.theme.strip.errorMs: removed; the steps of a failed press stay until a new press`},
		{`{"theme": {"colors": {"pending": "#2BD46A"}}}`, `config.theme.colors.pending: moved; use "running"`},
		{`{"theme": {"colors": {"activ": "#2BD46A"}}}`, "config.theme.colors.activ: unknown field; expected one of idle, active, on, live, alert, dim, running, bluetooth, bluetoothIdle, level, muted, left, right, progress, track, warn, batteryLow, batteryCritical"},
		{`{"theme": {"colors": {"active": "#2BD46"}}}`, "config.theme.colors.active: must be a colour like #2BD46A"},
		{`{"theme": {"colors": {"active": "green"}}}`, "config.theme.colors.active: must be a colour like #2BD46A"},
		{`{"theme": {"colors": {"level": 2}}}`, "config.theme.colors.level: must be a string"},
		{`{"theme": {"blink": {"rate": 2}}}`, "config.theme.blink.rate: unknown field; expected one of on, off"},
		{`{"theme": {"blink": {"on": 50}}}`, "config.theme.blink.on: must be from 100 to 2000"},
		{`{"theme": {"blink": {"off": 2500}}}`, "config.theme.blink.off: must be from 100 to 2000"},
		{`{"theme": {"gestures": {"hold": 2}}}`, "config.theme.gestures.hold: unknown field; expected one of longPress, doubleTap, holdFrom"},
		{`{"theme": {"gestures": {"longPress": 100}}}`, "config.theme.gestures.longPress: must be from 200 to 2000"},
		{`{"theme": {"gestures": {"doubleTap": 1500}}}`, "config.theme.gestures.doubleTap: must be from 100 to 1000"},
		{`{"theme": {"gestures": {"longPress": 300, "holdFrom": 300}}}`, "config.theme.gestures.holdFrom: 300 is not shorter than longPress (300): the ring must start before the long press acts"},
		{`{"theme": {"key": []}}`, "config.theme.key: must be an object"},
		{`{"theme": {"key": {"iconAloneSize": 100}}}`, "config.theme.key: iconAloneSize 100 does not fit: an icon alone, iconToLabel and a state word need 119.9 px, but the face is 104 px high inside padY (120 − 2 × 8)"},
		{`{"theme": {"key": {"size": 120}}}`, "config.theme.key.size: unknown field; expected one of iconSize, minIconSize, iconAloneSize, labelSize, minLabelSize, subSize, strokeWidth, padX, padY, iconToLabel, labelToSub, linePitch, letterSpacing, cornerRadius, borderWidth, labelWeight, subWeight, padding, liveStyle, onStyle, liveDot"},
		{`{"theme": {"panel": {"width": 200}}}`, "config.theme.panel.width: unknown field; expected one of padTop, padRight, padBottom, padLeft, captionSize, captionWeight, captionSpacing, bigSize, valueSize, figureWeight, captionToValue, badgeGap, barHeight, markerSize, tickWidth, tickOverhang, padX, padY, nowPlaying"},
		{`{"theme": {"panel": {"nowPlaying": {"fill": "#FFFFFF"}}}}`, "config.theme.panel.nowPlaying.fill: unknown field; expected one of padTop, padRight, padBottom, padLeft, titleSize, titleWeight, artistSize, artistWeight, captionToTitle, titleToArtist, tagSize, tagWeight, tagPadX, tagPadY, tagRadius, tagGap, barHeight, padX, padY"},
		{`{"theme": {"key": {"labelSize": "20"}}}`, "config.theme.key.labelSize: must be a number"},
		{`{"theme": {"key": {"labelSize": 0}}}`, "config.theme.key.labelSize: must be from 8 to 40"},
		{`{"theme": {"key": {"iconSize": -40}}}`, "config.theme.key.iconSize: must be from 8 to 100"},
		{`{"theme": {"key": {"strokeWidth": 0}}}`, "config.theme.key.strokeWidth: must be from 0.5 to 6"},
		{`{"theme": {"key": {"linePitch": 3}}}`, "config.theme.key.linePitch: must be from 0.8 to 2"},
		{`{"theme": {"key": {"cornerRadius": -1}}}`, "config.theme.key.cornerRadius: must be from 0 to 30"},
		{`{"theme": {"key": {"labelWeight": 800}}}`, "config.theme.key.labelWeight: must be 500, 600 or 700: the fonts have only these weights"},
		{`{"theme": {"key": {"subWeight": "bold"}}}`, "config.theme.key.subWeight: must be 500, 600 or 700: the fonts have only these weights"},
		{`{"theme": {"key": {"labelSize": 10}}}`, "config.theme.key: minLabelSize (12) must not be more than labelSize (10)"},
		{`{"theme": {"key": {"padding": 20, "iconSize": 90}}}`, "config.theme.key: iconSize 90 does not fit: the face is 80 px wide inside padX (120 − 2 × 20)"},
		{`{"theme": {"key": {"labelSize": 40, "subSize": 30, "iconToLabel": 20}}}`, "config.theme.key: does not fit: an icon, two lines of label and a state word need 143 px, but the face is 104 px high inside padY (120 − 2 × 8)"},
		{`{"theme": {"panel": {"bigSize": 60, "padY": 25}}}`, "config.theme.panel: the level panel does not fit: its text ends at 67 px, but its bar starts at 65.75 px; it needs 2 px between them"},
		{`{"theme": {"panel": {"captionSize": 30, "bigSize": 8, "padY": 0}}}`, "config.theme.panel: the level panel does not fit: its caption starts at -15.4 px, above the panel"},
		{`{"theme": {"panel": {"valueSize": 50, "padY": 20}}}`, "config.theme.panel: the balance panel does not fit: its text ends at 71.5 px, but its bar starts at 68 px; it needs 2 px between them"},
		{`{"theme": {"panel": {"padY": 0}}}`, "config.theme.panel: the level panel does not fit: its badge ends at 101.25 px, below the panel (100 px)"},
		{`{"theme": {"panel": {"markerSize": 40, "padY": 2}}}`, "config.theme.panel: the balance panel does not fit: its bar ends at 114 px, below the panel (100 px)"},
		{`{"theme": {"panel": {"nowPlaying": {"titleSize": 40, "artistSize": 30}}}}`, "config.theme.panel: the now-playing panel does not fit: its text ends at 90.5 px, but its bar starts at 78 px; it needs 2 px between them"},
		{`{"theme": {"panel": {"nowPlaying": {"padTop": 7, "tagSize": 30}}}}`, "config.theme.panel: the now-playing panel does not fit: its tag starts at -2.25 px, above the panel"},
		{`{"theme": {"panel": {"padY": 30, "bigSize": 8, "captionSize": 30}}}`, "config.theme.panel: the balance panel does not fit: its text ends at 72.4 px, but its bar starts at 58 px; it needs 2 px between them"},
		{`{"theme": {"key": {"padding": 6, "padY": 5}}}`, "config.theme.key.padY: cannot be set with padding: padding sets padX and padY; use one or the other"},
		{`{"theme": {"panel": {"padX": 6, "padLeft": 5}}}`, "config.theme.panel.padLeft: cannot be set with padX: padX sets padLeft and padRight; use one or the other"},
		{`{"theme": {"panel": {"nowPlaying": {"padY": 6, "padBottom": 5}}}}`, "config.theme.panel.nowPlaying.padBottom: cannot be set with padY: padY sets padTop and padBottom; use one or the other"},
		{`{"theme": {"panel": {"padY": 41}}}`, "config.theme.panel.padY: must be from 0 to 40"},
	} {
		_, err := parseText((c.text))
		if err == nil || err.Error() != c.want {
			t.Errorf("%s:\n got  %v\n want %s", c.text, err, c.want)
		}
	}
}

// The panels of `tally calibrate` do not limit the theme: only that tool
// shows them.
func TestCalibratePanelDoesNotLimitTheTheme(t *testing.T) {
	text := `{"theme": {"panel": {"padY": 18, "barHeight": 1, "captionSize": 30, "bigSize": 60, "nowPlaying": {"titleSize": 8, "artistSize": 6}}}}`
	if _, err := parseText((text)); err != nil {
		t.Fatalf("%s: %v", text, err)
	}
}

func TestThemeIsCheckedAfterTheDials(t *testing.T) {
	_, err := parseText((`{"theme": {"key": {"labelSize": 0}}, "dials": [{"step": -1}]}`))
	if err == nil || err.Error() != "config.dials[0].step: must be from 0 to 1000" {
		t.Errorf("got %v", err)
	}
}

func TestTopLevelMessageListsTheme(t *testing.T) {
	_, err := parseText((`{"themes": {}}`))
	if err == nil || err.Error() != "config.themes: unknown field; expected one of $schema, version, brightness, keyArea, keys, dials, pages, strip, theme, sleep, audio, media, atem, camera" {
		t.Errorf("got %v", err)
	}
}

// theme.colors keeps a colour in capitals, and the design's colour as
// the zero value, so a config that names it draws as one with none.
func TestThemeColors(t *testing.T) {
	c := mustParse(t, `{"theme": {"colors": {"active": "#14c8b4", "on": "#FFB000", "level": "#22B8E6"}}}`)
	want := theme.Colors{Active: "#14C8B4", Level: "#22B8E6"}
	if c.Theme.Colors != want {
		t.Errorf("colors %+v, want %+v", c.Theme.Colors, want)
	}
	if l := c.Theme; l.Key != theme.Defaults().Key || l.Panel != theme.Defaults().Panel {
		t.Error("colors changed the sizes")
	}
}

// A preset is stored by its name; native, the default, as "". The
// colours and the live style of the theme go on top of it, as changes
// to it: the preset's own colour is stored as "".
func TestThemePreset(t *testing.T) {
	c := mustParse(t, `{"theme": {"preset": "night", "key": {"liveStyle": "outline"}, "colors": {"active": "#F0962E", "on": "#14C8B4"}}}`)
	want := theme.Defaults()
	want.Colors = theme.Colors{Preset: "night", On: "#14C8B4"}
	if c.Theme != want {
		t.Errorf("theme %+v, want %+v", c.Theme, want)
	}
	if s := c.Theme.LiveStyle(); s != theme.LiveOutline {
		t.Errorf("live style %q", s)
	}
	if c := mustParse(t, `{"theme": {"preset": "native"}}`); c.Theme != theme.Defaults() {
		t.Errorf("native %+v", c.Theme)
	}
	f := mustParse(t, `{"theme": {"key": {"liveStyle": "outline"}}}`)
	if f.Theme.Key.LiveStyle != theme.LiveOutline || f.Theme.LiveStyle() != theme.LiveOutline {
		t.Errorf("outline %+v", f.Theme.Key)
	}
	if d := mustParse(t, `{"theme": {"key": {"liveDot": true}}}`); !d.Theme.Key.LiveDot {
		t.Errorf("live dot %+v", d.Theme.Key)
	}
	// The night preset has corners; "corners" with night is stored as "".
	if o := mustParse(t, `{"theme": {"key": {"onStyle": "corners"}}}`); o.Theme.Key.OnStyle != theme.OnCorners {
		t.Errorf("on style %+v", o.Theme.Key)
	}
	if o := mustParse(t, `{"theme": {"preset": "night", "key": {"onStyle": "corners"}}}`); o.Theme.Key.OnStyle != "" ||
		o.Theme.OnStyle() != theme.OnCorners {
		t.Errorf("night on style %+v", o.Theme.Key)
	}
	if o := mustParse(t, `{"theme": {"preset": "night", "key": {"onStyle": "tone"}}}`); o.Theme.OnStyle() != theme.OnTone {
		t.Errorf("night tone %+v", o.Theme.Key)
	}
	for _, c := range []struct{ text, want string }{
		{`{"theme": {"preset": "dark"}}`, `config.theme.preset: unknown preset "dark"; known: native, night, colours`},
		{`{"theme": {"preset": ""}}`, `config.theme.preset: unknown preset ""; known: native, night, colours`},
		{`{"theme": {"preset": 1}}`, "config.theme.preset: must be a string"},
		{`{"theme": {"key": {"liveStyle": "line"}}}`, `config.theme.key.liveStyle: must be "fill" or "outline"`},
		{`{"theme": {"key": {"onStyle": "wavy"}}}`, `config.theme.key.onStyle: must be "tone" or "corners"`},
		{`{"theme": {"key": {"liveDot": "yes"}}}`, `config.theme.key.liveDot: must be true or false`},
	} {
		_, err := parseText((c.text))
		if err == nil || err.Error() != c.want {
			t.Errorf("%s:\n got  %v\n want %s", c.text, err, c.want)
		}
	}
}

// A key and a state can have an accent colour. It is checked as the
// theme's colours are, and kept in capitals.
func TestKeyAccent(t *testing.T) {
	c := mustParse(t, `{"keys": [{"label": "Sky", "accent": "#4da3ff", "status": ["s"], "states": {"on": {"accent": "#14C8B4"}}}]}`)
	k := c.Keys[0].(*CommandKey)
	if k.Face.Accent != "#4DA3FF" || k.States[0].Face.Accent != "#14C8B4" {
		t.Errorf("accent %q %q", k.Face.Accent, k.States[0].Face.Accent)
	}
	for _, c := range []struct{ text, want string }{
		{`{"keys": [{"accent": "blue"}]}`, "config.keys[0].accent: must be a colour like #2BD46A"},
		{`{"keys": [{"status": {"source": "media"}, "accent": 2}]}`, "config.keys[0].accent: must be a string"},
		{`{"keys": [{"status": ["s"], "states": {"a": {"accent": "#12"}}}]}`, "config.keys[0].states.a.accent: must be a colour like #2BD46A"},
	} {
		_, err := parseText((c.text))
		if err == nil || err.Error() != c.want {
			t.Errorf("%s:\n got  %v\n want %s", c.text, err, c.want)
		}
	}
}
