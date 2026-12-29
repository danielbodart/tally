package config

import (
	"slices"
	"testing"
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

func TestCameraKey(t *testing.T) {
	cfg := mustParse(t, `{"keys": [{"kind": "camera", "host": "10.0.0.227", "device": "ATEM Mini Pro", "label": "Cam",
		"power": {"on": ["studio", "video", "on"], "off": ["studio", "video", "off"], "status": ["studio", "video", "status"]},
		"states": {"ftb": {"blink": false}, "live": {"sub": "On air"}}}]}`)
	k := cfg.Keys[0].(*CameraKey)
	if k.Host != "10.0.0.227" || k.Device != "ATEM Mini Pro" || *k.Face.Label != "Cam" {
		t.Errorf("key %+v", k)
	}
	p := k.Power
	if !slices.Equal(p.On, Argv{"studio", "video", "on"}) || !slices.Equal(p.Off, Argv{"studio", "video", "off"}) ||
		!slices.Equal(p.Status, Argv{"studio", "video", "status"}) {
		t.Errorf("power %+v", p)
	}
	// The power status runs every 30 s by default.
	if len(p.Refresh) != 1 || p.Refresh[0].Topic != "" || p.Refresh[0].Seconds != 30 {
		t.Errorf("refresh %+v", p.Refresh)
	}
	ftb, _ := k.States.Lookup("ftb")
	if ftb.Blink || !ftb.BlinkSet {
		t.Errorf("ftb %+v", ftb)
	}
	if got := cfg.CameraDevices(); !slices.Equal(got, []string{"ATEM Mini Pro"}) {
		t.Errorf("devices %q", got)
	}
	// No device: no check of the use.
	cfg = mustParse(t, `{"keys": [{"kind": "camera", "host": "h", "power": {"on": ["a"], "off": ["b"], "status": ["c"], "refresh": ["audio"]}}]}`)
	if k := cfg.Keys[0].(*CameraKey); k.Device != "" || len(cfg.CameraDevices()) != 0 || k.Power.Refresh[0].Topic != "audio" {
		t.Errorf("no device %+v", k)
	}
}

func TestCameraAndGestureRefusals(t *testing.T) {
	const pw = `"power": {"on": ["a"], "off": ["b"], "status": ["c"]}`
	for _, c := range []struct{ text, want string }{
		{`{"keys": [{"press": ["a"], "longPress": []}]}`, `config.keys[0].longPress: must be a non-empty list of strings, e.g. ["playerctl", "next"]`},
		{`{"keys": [{"press": ["a"], "doubleTap": "x"}]}`, `config.keys[0].doubleTap: must be a command (a list of strings), {"action": name, "args": [...]}, {"all": [...]}, {"then": [...]} or {"wait": {...}}`},
		{`{"keys": [{"kind": "atem-fade-to-black", "host": "h", "longPress": ["a"]}]}`, `config.keys[0].longPress: unknown field; expected one of kind, id, host, states, icon, label, sub, tone, accent`},
		{`{"keys": [{"kind": "camera", "host": "h"}]}`, `config.keys[0].power: is needed: {"on": [command...], "off": [command...], "status": [command...]}`},
		{`{"keys": [{"kind": "camera", ` + pw + `}]}`, `config.keys[0].host: must be a string`},
		{`{"keys": [{"kind": "camera", "host": "", ` + pw + `}]}`, `config.keys[0].host: must be the address of the ATEM`},
		{`{"keys": [{"kind": "camera", "host": "h", "power": {"on": ["a"], "off": ["b"]}}]}`, `config.keys[0].power.status: must be a non-empty list of strings, e.g. ["playerctl", "next"]`},
		{`{"keys": [{"kind": "camera", "host": "h", "power": {"on": ["a"], "status": ["c"]}}]}`, `config.keys[0].power.off: must be a non-empty list of strings, e.g. ["playerctl", "next"]`},
		{`{"keys": [{"kind": "camera", "host": "h", "power": {"toggle": ["a"]}}]}`, `config.keys[0].power.toggle: unknown field; expected one of on, off, status, refresh`},
		{`{"keys": [{"kind": "camera", "host": "h", "device": "", ` + pw + `}]}`, `config.keys[0].device: must be a part of the camera's V4L2 name, such as "ATEM Mini Pro"`},
		{`{"keys": [{"kind": "camera", "host": "h", "press": ["x"], ` + pw + `}]}`, `config.keys[0].press: unknown field; expected one of kind, id, host, power, device, states, icon, label, sub, tone, accent`},
		{`{"keys": [{"kind": "camera", "host": "h", "states": {"black": {}}, ` + pw + `}]}`, `config.keys[0].states.black: unknown state; known: off, unknown, starting, ready, live, ftb, fading`},
	} {
		_, err := parseText((c.text))
		if err == nil || err.Error() != c.want {
			t.Errorf("%s:\n got  %v\n want %s", c.text, err, c.want)
		}
	}
}
