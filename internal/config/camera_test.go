package config

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/danielbodart/tally/internal/module"
	"github.com/danielbodart/tally/internal/modules/atem"
	"github.com/danielbodart/tally/internal/modules/camera"
)

// A key can have a long press and a double tap, in each action form.
func TestGestures(t *testing.T) {
	cfg := mustParse(t, `{"keys": [
		{"press": ["a"], "longPress": ["b"], "doubleTap": ["c", "d"]},
		{"status": {"source": "media"}, "longPress": {"action": "media.pause-playing"}},
		{"press": ["x"]}
	]}`)
	k := cfg.Keys[0].(*CommandKey)
	if !slices.Equal(k.LongPress.Args, Argv{"b"}) || !slices.Equal(k.DoubleTap.Args, Argv{"c", "d"}) || k.LongPress.Name != "exec" || !k.Gestures.Any() {
		t.Errorf("command %+v", k.Gestures)
	}
	if m := cfg.Keys[1].(*CommandKey); m.LongPress.Name != "media.pause-playing" || m.DoubleTap != nil {
		t.Errorf("media %+v", m.Gestures)
	}
	if k := cfg.Keys[2].(*CommandKey); k.Gestures.Any() {
		t.Errorf("plain %+v", k.Gestures)
	}
	if g := cfg.Theme.Gestures; g.LongPress != 500 || g.DoubleTap != 250 || g.HoldFrom != 200 {
		t.Errorf("default times %+v", g)
	}
}

// The camera key is a generic key with the "camera" and "atem"
// sections. The sections name the key by its id.
func TestCameraSection(t *testing.T) {
	cfg := mustParse(t, `{"keys": [{"id": "cam", "label": "Cam", "status": {"source": "camera", "args": ["cam"]},
		"press": {"action": "camera.toggle", "args": ["cam"]}, "longPress": {"action": "camera.power", "args": ["cam", "off"]},
		"states": {"ftb": {"blink": false}, "live": {"sub": "On air"}}}],
		"atem": {"switchers": {"studio": {"host": "10.0.0.227"}}},
		"camera": {"cam": {"atem": "studio", "device": "ATEM Mini Pro",
			"power": {"on": ["studio", "video", "on"], "off": ["studio", "video", "off"], "status": ["studio", "video", "status"]}}}}`)
	c := cfg.Sections["camera"].(camera.Config)
	e := c.Entries[0]
	if e.Slot != "cam" || e.Atem != "studio" || e.Device != "ATEM Mini Pro" || e.Every != 30*time.Second ||
		!slices.Equal(e.On, []string{"studio", "video", "on"}) || !slices.Equal(e.Off, []string{"studio", "video", "off"}) ||
		!slices.Equal(e.Status, []string{"studio", "video", "status"}) {
		t.Errorf("entry %+v", e)
	}
	if a := cfg.Sections["atem"].(atem.Config); !slices.Equal(a.Switchers, []atem.Switcher{{Name: "studio", Host: "10.0.0.227"}}) {
		t.Errorf("atem %+v", a)
	}
	// The section uses the commands and the ATEM: their modules mount.
	names := cfg.Names()
	for _, n := range []string{"camera", "camera.toggle", "camera.power", "atem", "atem.fade", "exec"} {
		if !names[n] {
			t.Errorf("names %v lack %s", module.Names(names), n)
		}
	}
	cfg = mustParse(t, `{"keys": [{"id": "cam", "status": {"source": "camera", "args": ["cam"]}}], "atem": {"switchers": {"s": {"host": "h"}}},
		"camera": {"cam": {"atem": "s", "power": {"on": ["a"], "off": ["b"], "status": ["c"], "every": "1m"}}}}`)
	if e := cfg.Sections["camera"].(camera.Config).Entries[0]; e.Device != "" || e.Every != time.Minute {
		t.Errorf("no device %+v", e)
	}
}

func TestCameraAndGestureRefusals(t *testing.T) {
	const pw = `"power": {"on": ["a"], "off": ["b"], "status": ["c"]}`
	const cam = `{"id": "cam", "status": {"source": "camera", "args": ["cam"]}}`
	const key = `"keys": [` + cam + `], "atem": {"switchers": {"s": {"host": "h"}}}`
	for _, c := range []struct{ text, want string }{
		{`{"keys": [{"press": ["a"], "longPress": []}]}`, `config.keys[0].longPress: must be a non-empty list of strings, e.g. ["playerctl", "next"]`},
		{`{"keys": [{"press": ["a"], "doubleTap": "x"}]}`, `config.keys[0].doubleTap: must be a command (a list of strings), {"action": name, "args": [...]}, {"all": [...]}, {"then": [...]}, {"wait": {...}} or {"if": {...}, "then": action, "else": action}`},
		{`{"keys": [{"kind": "camera", "host": "h"}]}`, `config.keys[0].kind: moved; use a key with an "id" and the "camera" section`},
		{`{"keys": [{"host": "h"}]}`, `config.keys[0].host: moved; use the "host" of a switcher in the "atem" section`},
		{`{"keys": [{"power": {}}]}`, `config.keys[0].power: moved; use the "power" of the key's entry in the "camera" section`},
		{`{"keys": [{"device": "d"}]}`, `config.keys[0].device: moved; use the "device" of the key's entry in the "camera" section`},
		{`{"atem": {}}`, `config.atem.switchers: must be an object from a name to a switcher`},
		{`{"atem": {"switchers": {"s": {"host": ""}}}}`, `config.atem.switchers.s.host: must be the address of the ATEM`},
		{`{"atem": {"switchers": {"s t": {"host": "h"}}}}`, `config.atem.switchers.s t: must be letters, digits, _, . or -`},
		{`{"atem": {"switchers": {"s": {"host": "h", "me": 2}}}}`, `config.atem.switchers.s.me: unknown field`},
		{`{` + key + `, "camera": {"other": {"atem": "s", ` + pw + `}}}`, `config.camera.other: "other" is not the id of a key`},
		{`{` + key + `, "camera": {"cam": {` + pw + `}}}`, `config.camera.cam.atem: must be a string`},
		{`{` + key + `, "camera": {"cam": {"atem": "s"}}}`, `config.camera.cam.power: is needed: {"on": [command...], "off": [command...], "status": [command...]}`},
		{`{` + key + `, "camera": {"cam": {"atem": "s", "power": {"on": ["a"], "off": ["b"]}}}}`, `config.camera.cam.power.status: must be a non-empty list of strings, e.g. ["playerctl", "next"]`},
		{`{` + key + `, "camera": {"cam": {"atem": "s", "power": {"toggle": ["a"]}}}}`, `config.camera.cam.power.toggle: unknown field; expected one of on, off, status, every`},
		{`{` + key + `, "camera": {"cam": {"atem": "s", "device": "", ` + pw + `}}}`, `config.camera.cam.device: must be a part of the camera's V4L2 name, such as "ATEM Mini Pro"`},
		{`{` + key + `, "camera": {"cam": {"atem": "s", "power": {"on": ["a"], "off": ["b"], "status": ["c"], "every": "0s"}}}}`, `config.camera.cam.power.every: must be a time such as "30s"`},
		// What the section names in the keys and in the "atem" section.
		{`{"keys": [{"id": "cam", "press": ["p"]}], "camera": {"cam": {"atem": "s", ` + pw + `}}}`, `config.camera.cam: the key "cam" needs "status": {"source": "camera", "args": ["cam"]}`},
		{`{"keys": [{"id": "cam", "status": {"source": "camera", "args": ["other"]}}], "camera": {"cam": {"atem": "s", ` + pw + `}}}`, `config.camera.cam: the key "cam" needs "status": {"source": "camera", "args": ["cam"]}`},
		{`{` + key + `, "camera": {"cam": {"atem": "studio", ` + pw + `}}}`, `config.camera.cam.atem: "studio" is not a switcher in the "atem" section`},
		{`{"keys": [` + cam + `], "camera": {"cam": {"atem": "s", ` + pw + `}}}`, `config.camera.cam.atem: "s" is not a switcher in the "atem" section`},
	} {
		_, err := parseText((c.text))
		if err == nil || !strings.HasPrefix(err.Error(), c.want) {
			t.Errorf("%s:\n got  %v\n want %s", c.text, err, c.want)
		}
	}
}
