package config

import (
	"slices"
	"strings"
	"testing"

	"github.com/danielbodart/tally/internal/core"
	"github.com/danielbodart/tally/internal/jsonx"
	"github.com/danielbodart/tally/internal/module"
	"github.com/danielbodart/tally/internal/modules/ir"
	"github.com/danielbodart/tally/look/view"
)

// surfaceOf gives a config with a surface over two sources: tv has a
// navigation, idle has none.
func surfaceOf(surface string) string {
	const a = `["a"]`
	return `{"ir": {"emitters": {"mce": {"device": "/dev/lirc0"}}, "devices": {
		"sky": {"protocol": "rc6-6-28", "frames": 3, "codes": {"left": {"code": "0x008165A", "frames": 5}, "ok": "0x008165C"}},
		"tv": {"protocol": "sirc-12", "codes": {"louder": "0x10012", "other": "0x20012"}},
		"screen": {"protocol": "nec", "codes": {"up": "0x04F2"}}}},
	"keys": [{"id": "TV", "press": ["tv"]}, null, {"id": "Off", "longPress": ["off"]},
		{"press": {"all": [["x"], {"action": "page.show", "args": ["base"]}]}}, {"id": "Clock"}, {"id": "Dim", "press": {"action": "deck.brightness", "args": ["+5"]}}],
	"strip": {"sources": {
		"tv": {"controls": [{"name": "Nav", "navigation": {"up": ["up"], "down": ` + a + `, "left": ` + a + `, "right": ` + a + `, "ok": ` + a + `, "back": ["back"]}}]},
		"idle": {"controls": [{"name": "Main", "blocks": [{"label": "A", "press": ` + a + `}]}]}}},
	"surfaces": {"sofa": ` + surface + `}}`
}

func parseSurface(surface string) (*Config, error) {
	mods, err := module.NewRegistry(append(testMods().Modules(), ir.New(ir.Options{}))...)
	if err != nil {
		return nil, err
	}
	return Parse([]byte(v2(surfaceOf(surface))), mods)
}

func mustParseSurface(t *testing.T, surface string) *Config {
	t.Helper()
	c, err := parseSurface(surface)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func hardKey(t *testing.T, keys []HardKey, name string) HardKey {
	t.Helper()
	i := slices.IndexFunc(keys, func(k HardKey) bool { return k.Name == name })
	if i < 0 {
		t.Fatalf("no key %q in %+v", name, keys)
	}
	return keys[i]
}

func TestSurfaceDefaults(t *testing.T) {
	s := mustParseSurface(t, `{"kind": "harmony"}`).Surfaces[0]
	// The keys of the deck in order, but those that act on the deck.
	if want := []string{"TV", "Off", "Clock"}; s.Name != "sofa" || s.Listen != DefaultListen || s.Remote != DefaultRemote || !slices.Equal(s.Home, want) {
		t.Errorf("surface %+v, want the home keys %q", s, want)
	}
}

func TestSurfaceHardKeys(t *testing.T) {
	c := mustParseSurface(t, `{"kind": "harmony", "home": ["Off"], "listen": "127.0.0.1:0", "radio": "auto",
		"hard": {"power": {"press": {"key": "Off"}}, "up": {"press": ["surface"]}, "info": {"press": ["info"]},
			"volumeUp": {"press": ["louder"], "repeat": true, "signal": {"device": "tv", "code": "louder"}}},
		"sources": {"tv": {"navigation": true, "hard": {"info": {"press": ["tv-info"], "hold": ["tv-more"]}, "back": {"press": ["leave"]},
			"left": {"signal": {"device": "sky", "code": "left"}}}}}}`)
	s := c.Surfaces[0]
	if s.Radio != RadioAuto {
		t.Errorf("radio %q", s.Radio)
	}
	if k := hardKey(t, s.Hard, "power"); k.Code != 116 || k.Key != "Off" || k.Press != nil {
		t.Errorf("power %+v", k)
	}
	if k := hardKey(t, s.Hard, "volumeUp"); !k.Repeat || *k.Signal != (view.Signal{Protocol: "sony", Code: 0x12, Frames: 3}) {
		t.Errorf("volumeUp %+v", k)
	}
	tv := s.Sources[0]
	if len(tv.Hard) != 9 || tv.Navigation != c.Strip.Sources[0].Controls[0].Navigation {
		t.Fatalf("tv %+v", tv)
	}
	// The navigation wins over the surface, and a key of the source over
	// the navigation. A key with only a signal keeps its step.
	if k := hardKey(t, tv.Hard, "up"); k.Step != "up" || k.Press != nil || !k.Repeat {
		t.Errorf("up %+v", k)
	}
	if k := hardKey(t, tv.Hard, "back"); k.Step != "" || k.Press.Args[0] != "leave" {
		t.Errorf("back %+v", k)
	}
	if k := hardKey(t, tv.Hard, "left"); k.Step != "left" || !k.Repeat || k.Signal.Frames != 5 || k.Signal.Code != 0x8165A {
		t.Errorf("left %+v", k)
	}
	if k := hardKey(t, tv.Hard, "info"); k.Press.Args[0] != "tv-info" || k.Hold.Args[0] != "tv-more" {
		t.Errorf("info %+v", k)
	}
	if k := hardKey(t, tv.Hard, "power"); k.Key != "Off" {
		t.Errorf("power %+v", k)
	}
}

func TestSurfaceItems(t *testing.T) {
	c := mustParseSurface(t, `{"kind": "harmony", "sources": {
		"tv": {"items": [{"label": "Menu", "press": ["menu"]}, {"key": "TV"}, {"kind": "cycle", "status": ["mode"], "values": ["A", "B"], "press": ["set", "{value}"]}]},
		"idle": {"items": [[{"app": "x.pad", "label": "Pad", "icon": "menu"}], [{"key": "Off"}]]}}}`)
	tv, idle := c.Surfaces[0].Sources[0].Groups, c.Surfaces[0].Sources[1].Groups
	if len(tv) != 1 || len(tv[0]) != 3 || tv[0][0].Block.Label != "Menu" || tv[0][1].Key != "TV" || tv[0][2].Block.Kind != view.BlockCycle {
		t.Errorf("tv %+v", tv)
	}
	if len(idle) != 2 || idle[0][0].App != "x.pad" || idle[0][0].Icon != BuiltinIcon("menu") || idle[1][0].Key != "Off" {
		t.Errorf("idle %+v", idle)
	}
	if !c.Names()["x.pad"] {
		t.Error("the name of the app is not in Names")
	}
}

// The action that finds a surface works on each surface.
func TestSurfaceFind(t *testing.T) {
	const find = `{"action": "surface.find", "args": ["sofa"]}`
	mustParseSurface(t, `{"kind": "harmony", "hard": {"up": {"press": `+find+`}}, "items": [{"label": "F", "press": `+find+`}]}`)
	config := strings.Replace(surfaceOf(`{"kind": "harmony"}`), `["tv"]`, find, 1)
	mods, err := module.NewRegistry(append(testMods().Modules(), ir.New(ir.Options{}))...)
	if err != nil {
		t.Fatal(err)
	}
	c, err := Parse([]byte(v2(config)), mods)
	if err != nil || !slices.Contains(c.Surfaces[0].Home, "TV") {
		t.Fatalf("a key of the deck: %v", err)
	}
	surfaceCaps["still"] = core.Caps{Touch: true}
	defer delete(surfaceCaps, "still")
	if _, err := Parse([]byte(v2(strings.Replace(config, `"harmony"`, `"still"`, 1))), mods); err == nil || !strings.Contains(err.Error(), `config.keys[0].press.args: the surface "sofa" cannot vibrate`) {
		t.Errorf("a surface that cannot vibrate: %v", err)
	}
}

// The items of the surface come after those of each source.
func TestItemsOfTheSurface(t *testing.T) {
	s := mustParseSurface(t, `{"kind": "harmony", "progress": "page", "items": [{"key": "Off"}],
		"sources": {"tv": {"items": [{"key": "TV"}]}, "idle": {}}}`).Surfaces[0]
	tv, idle := s.Sources[0].Groups, s.Sources[1].Groups
	if len(tv) != 2 || tv[0][0].Key != "TV" || tv[1][0].Key != "Off" || len(idle) != 1 || idle[0][0].Key != "Off" || !s.ProgressPage {
		t.Errorf("tv %+v, idle %+v", tv, idle)
	}
}

func TestSurfaceErrors(t *testing.T) {
	hard := func(s string) string { return `{"kind": "harmony", "hard": {` + s + `}}` }
	items := func(s string) string { return `{"kind": "harmony", "sources": {"tv": {"items": [` + s + `]}}}` }
	for name, c := range map[string]struct{ surface, want string }{
		"kind":           {`{"kind": "deck"}`, `config.surfaces.sofa.kind: must be "harmony"`},
		"no kind":        {`{}`, `config.surfaces.sofa.kind: must be "harmony"`},
		"listen":         {`{"kind": "harmony", "listen": ":5578"}`, "must be an address and a port"},
		"remote":         {`{"kind": "harmony", "remote": "sofa"}`, `config.surfaces.sofa.remote: must be an address and a port, such as "192.168.2.1:5578"`},
		"update":         {`{"kind": "harmony", "update": "no"}`, `config.surfaces.sofa.update: must be true or false`},
		"progress":       {`{"kind": "harmony", "progress": "no"}`, `config.surfaces.sofa.progress: must be "open" or "page"`},
		"radio":          {`{"kind": "harmony", "radio": "yes"}`, `config.surfaces.sofa.radio: must be "auto" or the device node of the dongle, such as "/dev/hidraw3"`},
		"two surfaces":   {`{"kind": "harmony"}, "bed": {"kind": "harmony"}`, `config.surfaces.bed.listen: the surface "sofa" has the same address`},
		"no port":        {`{"kind": "harmony", "listen": "192.168.2.2"}`, "must be an address and a port"},
		"home":           {`{"kind": "harmony", "home": ["TV", "Radio"]}`, `config.surfaces.sofa.home[1]: no key has the id "Radio"`},
		"deck key":       {`{"kind": "harmony", "home": ["Dim"]}`, `has the action "deck.brightness", which acts on the deck`},
		"hard key":       {hard(`"volume": {"press": ["x"]}`), "no hard key has this name; known: power, up, down"},
		"nothing":        {hard(`"up": {}`), `needs "press", "hold" or "signal"`},
		"repeat only":    {hard(`"up": {"repeat": true, "hold": ["x"]}`), `needs "press"`},
		"repeat, hold":   {hard(`"up": {"repeat": true, "press": ["x"], "hold": ["x"]}`), "cannot have a hold"},
		"press key":      {hard(`"power": {"press": {"key": "Radio"}}`), `config.surfaces.sofa.hard.power.press.key: no key has the id "Radio"`},
		"no press":       {hard(`"power": {"press": {"key": "Clock"}}`), `the key "Clock" has no press and no longPress`},
		"page.show":      {hard(`"up": {"press": {"action": "page.show", "args": ["base"]}}`), `"page.show" acts on the deck: another surface cannot use it`},
		"controls":       {hard(`"up": {"hold": {"then": [["x"], {"action": "controls.next"}]}}`), `"controls.next" acts on the deck`},
		"brightness":     {items(`{"label": "B", "press": {"action": "deck.brightness", "args": ["+5"]}}`), `"deck.brightness" acts on the deck`},
		"signal device":  {hard(`"up": {"signal": {"device": "sly", "code": "ok"}}`), `config.surfaces.sofa.hard.up.signal: no device "sly" in config.ir.devices`},
		"signal code":    {hard(`"up": {"signal": {"device": "sky", "code": "okay"}}`), `config.surfaces.sofa.hard.up.signal: no code "okay" in config.ir.devices.sky.codes`},
		"protocol":       {hard(`"up": {"signal": {"device": "screen", "code": "up"}}`), "the remote cannot send nec 0x04F2: it sends only rc6-6-28, and sirc-12 for device 1"},
		"another tv":     {hard(`"up": {"signal": {"device": "tv", "code": "other"}}`), "the remote cannot send sirc-12 0x20012"},
		"source":         {`{"kind": "harmony", "sources": {"radio": {}}}`, `config.surfaces.sofa.sources.radio: no source of the strip has this id; known: tv, idle`},
		"no navigation":  {`{"kind": "harmony", "sources": {"idle": {"navigation": true}}}`, `the source "idle" of the strip has no navigation`},
		"kind of a item": {items(`{"kind": "text", "text": "x"}`), `must be "button" or "cycle" on a page`},
		"span":           {items(`{"label": "A", "span": 2, "press": ["x"]}`), "an item of a page has no span"},
		"item key":       {items(`{"key": "Radio"}`), `no key has the id "Radio"`},
		"find":           {hard(`"up": {"press": {"then": [["x"], {"action": "surface.find", "args": ["bed"]}]}}`), `config.surfaces.sofa.hard.up.press.then[1].args: no surface has the name "bed"`},
		"find nothing":   {items(`{"label": "F", "press": {"action": "surface.find"}}`), `needs one argument: the name of a surface, such as ["sofa"]`},
		"app":            {items(`{"app": "x.pad"}`), `needs "icon" or "label"`},
	} {
		if _, err := parseSurface(c.surface); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v, want %q", name, err, c.want)
		}
	}
}

// appModule gives one app.
type appModule struct{ module.Module }

func (appModule) Name() string            { return "x" }
func (appModule) Section() module.Section { return module.Section{} }
func (appModule) Provides() module.Provides {
	return module.Provides{Apps: []module.App{{Name: "x.pad", Needs: core.Caps{Touch: true, Tilt: true}}}}
}

func TestSurfaceApps(t *testing.T) {
	mods, err := module.NewRegistry(appModule{})
	if err != nil {
		t.Fatal(err)
	}
	check := func(name string, caps core.Caps) (err error) {
		defer jsonx.Catch(&err)
		(&checker{mods: mods}).checkApp(name, "p", caps)
		return nil
	}
	if err := check("x.pad", surfaceCaps[Harmony]); err != nil {
		t.Error(err)
	}
	if err := check("x.pod", surfaceCaps[Harmony]); err == nil || err.Error() != `p: unknown app "x.pod"; known: x.pad` {
		t.Errorf("wrong name: %v", err)
	}
	for _, caps := range []core.Caps{{}, {Touch: true}, {Tilt: true}} {
		if err := check("x.pad", caps); err == nil || !strings.Contains(err.Error(), "cannot run the app") {
			t.Errorf("%+v: %v", caps, err)
		}
	}
	if got := mods.Used(map[string]bool{"x.pad": true}); len(got) != 1 {
		t.Errorf("the name of an app mounts %d modules", len(got))
	}
}
