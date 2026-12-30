package config

import (
	"strings"
	"testing"

	"github.com/danielbodart/tally/look/theme"
	"github.com/danielbodart/tally/look/view"
)

func TestOverridesGoOnTopOfTheConfig(t *testing.T) {
	cfg := mustParse(t, `{"brightness": 60, "keyArea": {"inset": 3, "offset": {"x": -2}}, "theme": {"panel": {"padX": 20}}}`)
	l, err := ParseOverrides([]byte(`{"keyArea": {"inset": 4}, "theme": {"panel": {"padLeft": 16}, "key": {"labelSize": 18}}}`), cfg.Look())
	if err != nil {
		t.Fatal(err)
	}
	// The config's padX and the override's padLeft are in other objects,
	// so they go together. The key area is replaced as a whole.
	if l.Brightness != 60 || l.KeyArea != (view.KeyArea{Inset: 4}) || l.Theme.Panel.PadLeft != 16 || l.Theme.Panel.PadRight != 20 || l.Theme.Key.Label != 18 {
		t.Errorf("look %+v", l)
	}
	if got := cfg.WithLook(l); got.Theme != l.Theme || got.Keys != cfg.Keys {
		t.Errorf("with look %+v", got)
	}
}

func TestOverrideRefusals(t *testing.T) {
	base := mustParse(t, `{}`).Look()
	for _, c := range []struct{ text, want string }{
		{`[]`, "overrides: must be an object"},
		{`{"keys": []}`, "overrides.keys: unknown field; expected one of brightness, keyArea, theme"},
		{`{"brightness": 101}`, "overrides.brightness: must be from 0 to 100"},
		{`{"theme": {"panel": {"padY": 5, "padTop": 4}}}`, "overrides.theme.panel.padTop: cannot be set with padY: padY sets padTop and padBottom; use one or the other"},
		{`{"keyArea": {"inset": 1, "offset": {"x": 2}}}`, "overrides.keyArea.offset.x: 2 moves the face out of the key: with an inset of 1, the offset must be from -1 to 1"},
		{`not json`, "overrides: not JSON: "},
	} {
		_, err := ParseOverrides([]byte(c.text), base)
		if err == nil || len(err.Error()) < len(c.want) || err.Error()[:len(c.want)] != c.want {
			t.Errorf("%s:\n got  %v\n want %s", c.text, err, c.want)
		}
	}
	// Overrides that do not fit a base that changed since the save.
	small := mustParse(t, `{"theme": {"key": {"padY": 10}}}`).Look()
	_, err := ParseOverrides([]byte(`{"theme": {"key": {"labelSize": 30}}}`), small)
	if err == nil || err.Error()[:22] != "overrides.theme.key: d" {
		t.Errorf("got %v", err)
	}
}

func TestOverridesJSON(t *testing.T) {
	base := mustParse(t, `{}`).Look()
	if got := string(OverridesJSON(base, base)); got != "{}\n" {
		t.Errorf("none: %q", got)
	}
	l := base
	l.Brightness = 55
	l.KeyArea = view.KeyArea{Inset: 2, X: 1}
	l.Theme.Key.LabelWeight = 700
	l.Theme.Panel.Now.PadTop = 12
	l.Theme.Blink.Off = 250
	l.Theme.Colors.Active = "#14C8B4"
	l.Theme.Colors.BatteryLow = "#FF7A1A"
	want := `{
  "brightness": 55,
  "keyArea": {
    "inset": 2,
    "offset": {
      "x": 1,
      "y": 0
    }
  },
  "theme": {
    "key": {
      "labelWeight": 700
    },
    "panel": {
      "nowPlaying": {
        "padTop": 12
      }
    },
    "blink": {
      "off": 250
    },
    "colors": {
      "active": "#14C8B4",
      "batteryLow": "#FF7A1A"
    }
  }
}
`
	if got := string(OverridesJSON(base, l)); got != want {
		t.Errorf("got\n%s", got)
	}
	back, err := ParseOverrides(OverridesJSON(base, l), base)
	if err != nil || back != l {
		t.Errorf("round trip %+v %v", back, err)
	}
}

// A colour of the config that goes back to the design's colour is an
// override too: it is written as the design's colour.
func TestOverridesJSONColourBackToTheDesign(t *testing.T) {
	base := mustParse(t, `{"theme": {"colors": {"active": "#14C8B4"}}}`).Look()
	l := base
	l.Theme.Colors.Active = ""
	want := "{\n  \"theme\": {\n    \"colors\": {\n      \"active\": \"#2BD46A\"\n    }\n  }\n}\n"
	if got := string(OverridesJSON(base, l)); got != want {
		t.Errorf("got\n%s", got)
	}
	back, err := ParseOverrides(OverridesJSON(base, l), base)
	if err != nil || back != l {
		t.Errorf("round trip %+v %v", back, err)
	}
	if _, err := ParseOverrides([]byte(`{"theme": {"colors": {"dim": "#12"}}}`), base); err == nil || err.Error() != "overrides.theme.colors.dim: must be a colour like #2BD46A" {
		t.Errorf("got %v", err)
	}
}

// The preset is saved by name, and a colour or a live style is saved
// when the preset would not give it: a reload gives the same look.
func TestOverridesJSONPreset(t *testing.T) {
	base := mustParse(t, `{"theme": {"colors": {"active": "#14C8B4"}}}`).Look()
	l := base
	l.Theme.Colors.Preset = "night"
	want := "{\n  \"theme\": {\n    \"preset\": \"night\"\n  }\n}\n"
	if got := string(OverridesJSON(base, l)); got != want {
		t.Errorf("got\n%s", got)
	}
	back, err := ParseOverrides(OverridesJSON(base, l), base)
	if err != nil || back != l {
		t.Errorf("round trip %+v %v", back, err)
	}
	// Night with the fill style and the native idle colour: both differ
	// from what night gives.
	l.Theme.SetLiveStyle(theme.LiveFill)
	theme.ColorFields()[0].Set(&l.Theme.Colors, "#26282C")
	want = "{\n  \"theme\": {\n    \"preset\": \"night\",\n    \"key\": {\n      \"liveStyle\": \"fill\"\n    },\n    \"colors\": {\n      \"idle\": \"#26282C\"\n    }\n  }\n}\n"
	if got := string(OverridesJSON(base, l)); got != want {
		t.Errorf("got\n%s", got)
	}
	back, err = ParseOverrides(OverridesJSON(base, l), base)
	if err != nil || back != l {
		t.Errorf("round trip %+v\n %+v %v", back, l, err)
	}
	// The live dot is saved when it differs from base.
	dot := l
	dot.Theme.Key.LiveDot = true
	if got := string(OverridesJSON(base, dot)); !strings.Contains(got, `"liveDot": true`) {
		t.Errorf("no live dot:\n%s", got)
	}
	if back, err := ParseOverrides(OverridesJSON(base, dot), base); err != nil || back != dot {
		t.Errorf("live dot round trip %+v %v", back, err)
	}
	// Night with the tone on style: it differs from night's corners.
	l.Theme.SetOnStyle(theme.OnTone)
	want = "{\n  \"theme\": {\n    \"preset\": \"night\",\n    \"key\": {\n      \"liveStyle\": \"fill\",\n      \"onStyle\": \"tone\"\n    },\n    \"colors\": {\n      \"idle\": \"#26282C\"\n    }\n  }\n}\n"
	if got := string(OverridesJSON(base, l)); got != want {
		t.Errorf("got\n%s", got)
	}
	back, err = ParseOverrides(OverridesJSON(base, l), base)
	if err != nil || back != l {
		t.Errorf("round trip %+v\n %+v %v", back, l, err)
	}
	// Back to native from a night config.
	night := mustParse(t, `{"theme": {"preset": "night"}}`).Look()
	n := night
	n.Theme.Colors.Preset = ""
	want = "{\n  \"theme\": {\n    \"preset\": \"native\"\n  }\n}\n"
	if got := string(OverridesJSON(night, n)); got != want {
		t.Errorf("got\n%s", got)
	}
	back, err = ParseOverrides(OverridesJSON(night, n), night)
	if err != nil || back != n {
		t.Errorf("round trip %+v %v", back, err)
	}
}

// The list and strip values are overrides too, with the switches of the
// strip as true and false.
func TestOverridesJSONListAndStrip(t *testing.T) {
	base := mustParse(t, `{}`).Look()
	l := base
	l.Theme.List.Idle = 2000
	l.Theme.Strip.Progress = true
	l.Theme.Strip.ErrorFor = 5000
	want := `{
  "theme": {
    "list": {
      "idleMs": 2000
    },
    "strip": {
      "errorMs": 5000,
      "progress": true
    }
  }
}
`
	if got := string(OverridesJSON(base, l)); got != want {
		t.Errorf("got\n%s", got)
	}
	back, err := ParseOverrides(OverridesJSON(base, l), base)
	if err != nil || back != l {
		t.Errorf("round trip %+v %v", back, err)
	}
}
