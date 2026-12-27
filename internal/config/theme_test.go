package config

import (
	"testing"

	"github.com/danielbodart/tally/internal/theme"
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
			"iconSize": 44, "labelSize": 19, "minLabelSize": 11, "subSize": 14, "strokeWidth": 2.5,
			"padding": 6, "iconToLabel": 9, "labelToSub": 6, "linePitch": 1.1, "cornerRadius": 9,
			"labelWeight": 700, "subWeight": 600
		},
		"panel": {
			"padX": 16, "padY": 12, "captionSize": 14, "bigSize": 32, "valueSize": 24,
			"barHeight": 8, "markerSize": 18,
			"nowPlaying": {"padX": 14, "titleSize": 20, "artistSize": 16, "tagSize": 12, "barHeight": 4}
		}
	}}`)
	want := theme.Layout{
		Key: theme.KeyLayout{
			Icon: 44, Label: 19, MinLabel: 11, Sub: 14, StrokeWidth: 2.5,
			Padding: 6, IconToLabel: 9, LabelToSub: 6, LinePitch: 1.1, Radius: 9,
			LabelWeight: 700, SubWeight: 600,
		},
		Panel: theme.PanelLayout{
			PadX: 16, PadY: 12, Caption: 14, Big: 32, Value: 24, Bar: 8, Marker: 18,
			Now: theme.NowLayout{PadX: 14, Title: 20, Artist: 16, Tag: 12, Bar: 4},
		},
	}
	if cfg.Theme != want {
		t.Errorf("got  %+v\nwant %+v", cfg.Theme, want)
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
		{`{"theme": {"colours": {}}}`, "config.theme.colours: unknown field; expected one of key, panel"},
		{`{"theme": {"key": []}}`, "config.theme.key: must be an object"},
		{`{"theme": {"key": {"size": 120}}}`, "config.theme.key.size: unknown field; expected one of iconSize, labelSize, minLabelSize, subSize, strokeWidth, padding, iconToLabel, labelToSub, linePitch, cornerRadius, labelWeight, subWeight"},
		{`{"theme": {"panel": {"width": 200}}}`, "config.theme.panel.width: unknown field; expected one of padX, padY, captionSize, bigSize, valueSize, barHeight, markerSize, nowPlaying"},
		{`{"theme": {"panel": {"nowPlaying": {"fill": "#FFFFFF"}}}}`, "config.theme.panel.nowPlaying.fill: unknown field; expected one of padX, titleSize, artistSize, tagSize, barHeight"},
		{`{"theme": {"key": {"labelSize": "20"}}}`, "config.theme.key.labelSize: must be a number"},
		{`{"theme": {"key": {"labelSize": 0}}}`, "config.theme.key.labelSize: must be from 8 to 40"},
		{`{"theme": {"key": {"iconSize": -40}}}`, "config.theme.key.iconSize: must be from 8 to 100"},
		{`{"theme": {"key": {"strokeWidth": 0}}}`, "config.theme.key.strokeWidth: must be from 0.5 to 6"},
		{`{"theme": {"key": {"linePitch": 3}}}`, "config.theme.key.linePitch: must be from 0.8 to 2"},
		{`{"theme": {"key": {"cornerRadius": -1}}}`, "config.theme.key.cornerRadius: must be from 0 to 30"},
		{`{"theme": {"key": {"labelWeight": 800}}}`, "config.theme.key.labelWeight: must be 500, 600 or 700: the fonts have only these weights"},
		{`{"theme": {"key": {"subWeight": "bold"}}}`, "config.theme.key.subWeight: must be 500, 600 or 700: the fonts have only these weights"},
		{`{"theme": {"key": {"labelSize": 10}}}`, "config.theme.key: minLabelSize (12) must not be more than labelSize (10)"},
		{`{"theme": {"key": {"padding": 20, "iconSize": 90}}}`, "config.theme.key: iconSize 90 does not fit: the face has 80 px inside the padding (120 − 2 × 20)"},
		{`{"theme": {"key": {"labelSize": 40, "subSize": 30, "iconToLabel": 20}}}`, "config.theme.key: does not fit: an icon, two lines of label and a state word need 143 px, but the face has 104 px inside the padding (120 − 2 × 8)"},
		{`{"theme": {"panel": {"bigSize": 60, "padY": 25}}}`, "config.theme.panel: the level panel does not fit: its text ends at 71 px, but its bar starts at 67.45 px; it needs 2 px between them"},
		{`{"theme": {"panel": {"captionSize": 30, "bigSize": 8, "padY": 0}}}`, "config.theme.panel: the level panel does not fit: its caption starts at -11.4 px, above the panel"},
		{`{"theme": {"panel": {"valueSize": 50, "padY": 20}}}`, "config.theme.panel: the balance panel does not fit: its text ends at 74.1 px, but its bar starts at 69 px; it needs 2 px between them"},
		{`{"theme": {"panel": {"padY": 0}}}`, "config.theme.panel: the level panel does not fit: its badge ends at 101.55 px, below the panel (100 px)"},
		{`{"theme": {"panel": {"markerSize": 40, "padY": 2}}}`, "config.theme.panel: the balance panel does not fit: its bar ends at 115 px, below the panel (100 px)"},
		{`{"theme": {"panel": {"nowPlaying": {"titleSize": 40, "artistSize": 30}}}}`, "config.theme.panel: the now-playing panel does not fit: its text ends at 91.1 px, but its bar starts at 83 px; it needs 2 px between them"},
		{`{"theme": {"panel": {"padY": 5, "nowPlaying": {"tagSize": 30}}}}`, "config.theme.panel: the now-playing panel does not fit: its tag starts at -2.95 px, above the panel"},
		{`{"theme": {"panel": {"padY": 30, "bigSize": 8, "captionSize": 30}}}`, "config.theme.panel: the balance panel does not fit: its text ends at 76.4 px, but its bar starts at 59 px; it needs 2 px between them"},
		{`{"theme": {"panel": {"padY": 18, "barHeight": 1, "captionSize": 30, "bigSize": 60, "nowPlaying": {"titleSize": 8, "artistSize": 6}}}}`,
			"config.theme.panel: the calibrate panel does not fit: its figure ends at 64 px, but its caption starts at 61 px; it needs 2 px between them"},
	} {
		_, err := Parse([]byte(c.text))
		if err == nil || err.Error() != c.want {
			t.Errorf("%s:\n got  %v\n want %s", c.text, err, c.want)
		}
	}
}

func TestThemeIsCheckedAfterTheDials(t *testing.T) {
	_, err := Parse([]byte(`{"theme": {"key": {"labelSize": 0}}, "dials": [{"step": -1}]}`))
	if err == nil || err.Error() != "config.dials[0].step: must be from 0 to 1000" {
		t.Errorf("got %v", err)
	}
}

func TestTopLevelMessageListsTheme(t *testing.T) {
	_, err := Parse([]byte(`{"themes": {}}`))
	if err == nil || err.Error() != "config.themes: unknown field; expected one of $schema, brightness, keyArea, keys, dials, theme" {
		t.Errorf("got %v", err)
	}
}
