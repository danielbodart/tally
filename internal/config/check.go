package config

import (
	"errors"
	"io/fs"
	"os"
	"regexp"
	"strings"

	"github.com/danielbodart/tally/internal/face"
	"github.com/danielbodart/tally/internal/jsfmt"
	"github.com/danielbodart/tally/internal/jsonx"
	"github.com/danielbodart/tally/internal/panel"
	"github.com/danielbodart/tally/internal/theme"
	"github.com/danielbodart/tally/internal/view"
)

// Load reads and checks the config file at path.
//
// Errors: "<path>: cannot read: <reason>", "<path>: not JSON: <reason>",
// or a check's *Error. The reasons are Go's, not Bun's.
func Load(path string) (*Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		var pe *fs.PathError
		if errors.As(err, &pe) {
			err = pe.Err
		}
		return nil, &Error{Path: path, Message: "cannot read: " + err.Error()}
	}
	v, err := jsonx.Parse(jsfmt.DecodeText(data))
	if err != nil {
		return nil, &Error{Path: path, Message: "not JSON: " + err.Error()}
	}
	return check(v)
}

// Parse checks the JSON text of a config. Text that is not JSON gives an
// *Error with the path "config".
func Parse(data []byte) (*Config, error) {
	v, err := jsonx.Parse(jsfmt.DecodeText(data))
	if err != nil {
		return nil, &Error{Path: "config", Message: "not JSON: " + err.Error()}
	}
	return check(v)
}

// CheckKeyArea checks a key area as `tally calibrate` gives it from its
// flags (JavaScript Number() of each flag), with the messages of the
// keyArea field under path (for example "calibrate").
func CheckKeyArea(inset, x, y float64, path string) (_ view.KeyArea, err error) {
	defer jsonx.Catch(&err)
	o := jsonx.NewObject()
	o.Set("inset", inset)
	off := jsonx.NewObject()
	off.Set("x", x)
	off.Set("y", y)
	o.Set("offset", off)
	return keyArea(o, path), nil
}

// BuiltinIcon gives the built-in icon of a name, or nil. The pointer is
// the same for each call with a name, so faces with the same icon
// compare equal.
func BuiltinIcon(name string) *theme.Icon { return builtinIcons[name] }

var builtinIcons = func() map[string]*theme.Icon {
	m := map[string]*theme.Icon{}
	for _, n := range theme.IconNames() {
		i, _ := theme.IconOf(n)
		m[n] = &i
	}
	return m
}()

func check(v any) (_ *Config, err error) {
	defer jsonx.Catch(&err)
	o := jsonx.Obj(v, "config", "$schema", "brightness", "keyArea", "keys", "dials", "theme", "sleep")
	cfg := &Config{Brightness: 70}
	if b := o.Get("brightness"); jsonx.Defined(b) {
		cfg.Brightness = jsonx.Num(b, "config.brightness", 0, 100)
	}
	cfg.KeyArea = keyArea(o.Get("keyArea"), "config.keyArea")
	keys := list(o.Get("keys"), "config.keys", KeyCount)
	for i, k := range keys {
		cfg.Keys[i] = key(k, "config.keys["+itoa(i)+"]")
	}
	dials := list(o.Get("dials"), "config.dials", DialCount)
	for i, d := range dials {
		cfg.Dials[i] = dial(d, "config.dials["+itoa(i)+"]")
	}
	headsetRoles(cfg)
	cfg.Theme = layout(o.Get("theme"), "config.theme", theme.Defaults())
	cfg.Sleep = sleep(o.Get("sleep"), "config.sleep")
	return cfg, nil
}

func sleep(v any, path string) Sleep {
	s := DefaultSleep()
	if !jsonx.Defined(v) {
		return s
	}
	o := jsonx.Obj(v, path, "enabled", "quietMs", "quietGapMs", "quietMaxMs")
	if e := o.Get("enabled"); jsonx.Defined(e) {
		s.Enabled = jsonx.Bool(e, path+".enabled")
	}
	if q := o.Get("quietMs"); jsonx.Defined(q) {
		s.QuietMs = millis(q, path+".quietMs", 0, 5000)
	}
	if g := o.Get("quietGapMs"); jsonx.Defined(g) {
		s.QuietGapMs = millis(g, path+".quietGapMs", 0, 1000)
	}
	if m := o.Get("quietMaxMs"); jsonx.Defined(m) {
		s.QuietMaxMs = millis(m, path+".quietMaxMs", 0, 10000)
	}
	if s.QuietMaxMs < s.QuietMs {
		jsonx.Fail(path+".quietMaxMs", itoa(s.QuietMaxMs)+" is shorter than quietMs: it must be from "+itoa(s.QuietMs)+" to 10000")
	}
	return s
}

func millis(v any, path string, min, max float64) int {
	return jsonx.Whole(v, path, min, max, "milliseconds")
}

func itoa(i int) string { return jsfmt.String(float64(i)) }

func status(v any, path string) Status {
	if v == "media" {
		return Status{Media: true}
	}
	if _, ok := v.(string); ok {
		jsonx.Fail(path, `must be a command (a list of strings) or "media"`)
	}
	return Status{Argv: jsonx.OptArgv(v, path)}
}

func hostMap(v any, path string) map[string]string {
	hosts := DefaultHosts()
	if !jsonx.Defined(v) {
		return hosts
	}
	o, ok := v.(*jsonx.Object)
	if !ok {
		jsonx.Fail(path, "must be an object from host name to site name")
	}
	for _, h := range o.Keys() {
		hosts[jsLower(h)] = jsonx.Str(o.Get(h), path+"."+h)
	}
	return hosts
}

var colourRE = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)

func colour(v any, path string) string {
	if !jsonx.Defined(v) {
		return ""
	}
	c := jsonx.Str(v, path)
	if !colourRE.MatchString(c) {
		jsonx.Fail(path, "must be a colour like #2BD46A")
	}
	return c
}

func icon(v any, path string, f *face.Spec) {
	if !jsonx.Defined(v) {
		return
	}
	if name, ok := v.(string); ok {
		i := BuiltinIcon(name)
		if i == nil {
			jsonx.Fail(path, `unknown icon "`+name+`"; known: `+strings.Join(theme.IconNames(), ", "))
		}
		f.Icon, f.IconName = i, name
		return
	}
	o := jsonx.Obj(v, path, "d", "filled", "solid")
	i := &theme.Icon{D: jsonx.Str(o.Get("d"), path+".d")}
	i.Filled = jsonx.Bool(o.Get("filled"), path+".filled")
	if s := jsonx.OptStr(o.Get("solid"), path+".solid"); s != nil {
		i.Solid = *s
	}
	f.Icon = i
}

var faceFields = []string{"icon", "label", "sub", "tone"}

// stateFields are the fields of a state: a face, and blink.
var stateFields = []string{"icon", "label", "sub", "tone", "blink"}

func faceSpec(o *jsonx.Object, path string) face.Spec {
	var f face.Spec
	icon(o.Get("icon"), path+".icon", &f)
	f.Label = jsonx.OptStr(o.Get("label"), path+".label")
	f.Sub = jsonx.OptStr(o.Get("sub"), path+".sub")
	if t := o.Get("tone"); jsonx.Defined(t) {
		s := jsonx.Str(t, path+".tone")
		if _, ok := theme.ToneOf(s); !ok {
			jsonx.Fail(path+".tone", `unknown tone "`+s+`"; known: `+strings.Join(theme.ToneNames(), ", "))
		}
		f.Tone = s
	}
	return f
}

func states(v any, path string) face.States {
	if !jsonx.Defined(v) {
		return nil
	}
	o, ok := v.(*jsonx.Object)
	if !ok {
		jsonx.Fail(path, "must be an object from status output to a face")
	}
	out := make(face.States, 0, o.Len())
	for _, k := range o.Keys() {
		p := path + "." + k
		so := jsonx.Obj(o.Get(k), p, stateFields...)
		f := faceSpec(so, p)
		f.Blink = jsonx.Bool(so.Get("blink"), p+".blink")
		f.BlinkSet = so.Has("blink")
		out = append(out, face.State{Name: k, Face: f})
	}
	return out
}

func trigger(v any, path string) Trigger {
	switch v {
	case "audio":
		return Trigger{Kind: TriggerAudio}
	case "player":
		return Trigger{Kind: TriggerPlayer}
	}
	if o, ok := v.(*jsonx.Object); ok {
		if o.Has("interval") {
			jsonx.Obj(o, path, "interval")
			return Trigger{Kind: TriggerInterval, Seconds: jsonx.Num(o.Get("interval"), path+".interval", 0.1, 86400)}
		}
		if o.Has("follow") {
			jsonx.Obj(o, path, "follow")
			return Trigger{Kind: TriggerFollow, Argv: jsonx.Argv(o.Get("follow"), path+".follow")}
		}
	}
	jsonx.Fail(path, `must be "audio", "player", {"interval": seconds} or {"follow": [command...]}`)
	return Trigger{}
}

func triggers(v any, path string) []Trigger {
	if !jsonx.Defined(v) {
		return nil
	}
	l, ok := v.([]any)
	if !ok {
		jsonx.Fail(path, "must be a list")
	}
	out := make([]Trigger, len(l))
	for i, t := range l {
		out[i] = trigger(t, path+"["+itoa(i)+"]")
	}
	return out
}

func withFace(extra ...string) []string {
	return append(extra, faceFields...)
}

func key(v any, path string) Key {
	if v == nil {
		return nil
	}
	o, ok := v.(*jsonx.Object)
	if !ok {
		jsonx.Fail(path, "must be an object or null")
	}
	switch o.Get("kind") {
	case "atem-fade-to-black":
		jsonx.Obj(o, path, withFace("kind", "host", "states")...)
		k := &AtemKey{Host: jsonx.Str(o.Get("host"), path+".host")}
		k.Face = faceSpec(o, path)
		k.States = states(o.Get("states"), path+".states")
		return k
	case "camera":
		jsonx.Obj(o, path, withFace("kind", "host", "power", "device", "states")...)
		k := &CameraKey{Host: jsonx.Str(o.Get("host"), path+".host")}
		if k.Host == "" {
			jsonx.Fail(path+".host", "must be the address of the ATEM")
		}
		k.Power = power(o.Get("power"), path+".power")
		if d := jsonx.OptStr(o.Get("device"), path+".device"); d != nil {
			if *d == "" {
				jsonx.Fail(path+".device", "must be a part of the camera's V4L2 name, such as \"ATEM Mini Pro\"")
			}
			k.Device = *d
		}
		k.Face = faceSpec(o, path)
		k.States = states(o.Get("states"), path+".states")
		for _, st := range k.States {
			if !contains(cameraStates, st.Name) {
				jsonx.Fail(path+".states."+st.Name, "unknown state; known: "+strings.Join(cameraStates, ", "))
			}
		}
		return k
	case "media":
		jsonx.Obj(o, path, withFace("kind", "press", "longPress", "doubleTap", "status", "states", "refresh", "art", "artOverlay", "hosts")...)
		art := jsonx.Bool(o.Get("art"), path+".art")
		k := &MediaKey{Press: jsonx.OptArgv(o.Get("press"), path+".press")}
		k.Gestures = gestures(o, path)
		k.Status = status(o.Get("status"), path+".status")
		if !k.Status.IsSet() {
			k.Status = Status{Media: true}
		}
		k.Face = faceSpec(o, path)
		k.States = states(o.Get("states"), path+".states")
		if r := o.Get("refresh"); !jsonx.Defined(r) {
			k.Refresh = []Trigger{{Kind: TriggerPlayer}}
		} else {
			k.Refresh = triggers(r, path+".refresh")
		}
		k.Art = art || !jsonx.Defined(o.Get("art"))
		k.ArtOverlay = 0.55
		if a := o.Get("artOverlay"); jsonx.Defined(a) {
			k.ArtOverlay = jsonx.Num(a, path+".artOverlay", 0, 1)
		}
		k.Hosts = hostMap(o.Get("hosts"), path+".hosts")
		return k
	case jsonx.Undefined{}, "command":
	default:
		jsonx.Fail(path+".kind", `must be "command", "media", "atem-fade-to-black" or "camera"`)
	}
	jsonx.Obj(o, path, withFace("kind", "press", "longPress", "doubleTap", "status", "states", "refresh", "headset", "recording", "needs")...)
	k := &CommandKey{Press: jsonx.OptArgv(o.Get("press"), path+".press")}
	k.Gestures = gestures(o, path)
	k.Status = status(o.Get("status"), path+".status")
	k.Face = faceSpec(o, path)
	k.States = states(o.Get("states"), path+".states")
	k.Refresh = triggers(o.Get("refresh"), path+".refresh")
	k.Headset = headset(o.Get("headset"), path+".headset", true)
	if k.Headset.Role == HeadsetOutput && !k.Status.IsSet() {
		jsonx.Fail(path+".headset", "needs a status command: its state tells if the headset is the active setup")
	}
	k.Recording = jsonx.Bool(o.Get("recording"), path+".recording")
	if _, live := k.States.Lookup("live"); k.Recording && (!k.Status.IsSet() || !live) {
		jsonx.Fail(path+".recording", `needs a status command and a state "live": the key shows the programs that record while the mic is live`)
	}
	k.Needs = needs(o.Get("needs"), path+".needs")
	if len(k.States) > 0 && !k.Status.IsSet() {
		jsonx.Fail(path+".states", "needs a status command to choose between them")
	}
	if len(k.Refresh) > 0 && !k.Status.IsSet() {
		jsonx.Fail(path+".refresh", "needs a status command to run")
	}
	return k
}

// cameraStates are the states of a camera key, in the order of the
// README.
var cameraStates = []string{"off", "unknown", "starting", "ready", "live", "ftb", "fading"}

// CameraStates gives the state names of a camera key.
func CameraStates() []string { return append([]string(nil), cameraStates...) }

// gestures reads the "longPress" and "doubleTap" commands of a key.
func gestures(o *jsonx.Object, path string) Gestures {
	return Gestures{
		LongPress: jsonx.OptArgv(o.Get("longPress"), path+".longPress"),
		DoubleTap: jsonx.OptArgv(o.Get("doubleTap"), path+".doubleTap"),
	}
}

// power reads the "power" object of a camera key.
func power(v any, path string) Power {
	if !jsonx.Defined(v) {
		jsonx.Fail(path, `is needed: {"on": [command...], "off": [command...], "status": [command...]}`)
	}
	o := jsonx.Obj(v, path, "on", "off", "status", "refresh")
	p := Power{
		On:     jsonx.Argv(o.Get("on"), path+".on"),
		Off:    jsonx.Argv(o.Get("off"), path+".off"),
		Status: jsonx.Argv(o.Get("status"), path+".status"),
	}
	if r := o.Get("refresh"); !jsonx.Defined(r) {
		p.Refresh = []Trigger{{Kind: TriggerInterval, Seconds: 30}}
	} else {
		p.Refresh = triggers(r, path+".refresh")
	}
	return p
}

// needs reads a "needs" object: from the name of a default input to the
// name of the input that must be there.
func needs(v any, path string) map[string]string {
	if !jsonx.Defined(v) {
		return nil
	}
	o, ok := v.(*jsonx.Object)
	if !ok {
		jsonx.Fail(path, "must be an object from the name of a default input to the name of the input that must be there")
	}
	out := make(map[string]string, o.Len())
	for _, k := range o.Keys() {
		if k == "" {
			jsonx.Fail(path, "has an empty input name")
		}
		n := jsonx.Str(o.Get(k), path+"."+k)
		if n == "" {
			jsonx.Fail(path+"."+k, "must be the name of an input")
		}
		out[k] = n
	}
	return out
}

func panelSpec(v any, path string) panel.Spec {
	if !jsonx.Defined(v) || v == nil {
		return panel.Spec{Kind: panel.Blank}
	}
	o, ok := v.(*jsonx.Object)
	if !ok {
		jsonx.Fail(path, "must be an object")
	}
	switch o.Get("kind") {
	case "blank":
		jsonx.Obj(o, path, "kind")
		return panel.Spec{Kind: panel.Blank}
	case "level":
		jsonx.Obj(o, path, "kind", "label", "badge", "color")
		badge := jsonx.Bool(o.Get("badge"), path+".badge")
		label := jsonx.Str(o.Get("label"), path+".label")
		return panel.Spec{Kind: panel.Level, Label: label, Badge: badge, Color: colour(o.Get("color"), path+".color")}
	case "balance":
		jsonx.Obj(o, path, "kind", "left", "right", "leftColor", "rightColor")
		p := panel.Spec{Kind: panel.Balance}
		p.Left = jsonx.Str(o.Get("left"), path+".left")
		p.Right = jsonx.Str(o.Get("right"), path+".right")
		p.LeftColor = colour(o.Get("leftColor"), path+".leftColor")
		p.RightColor = colour(o.Get("rightColor"), path+".rightColor")
		return p
	case "now-playing":
		jsonx.Obj(o, path, "kind", "hosts")
		return panel.Spec{Kind: panel.NowPlaying, Hosts: hostMap(o.Get("hosts"), path+".hosts")}
	}
	jsonx.Fail(path+".kind", `must be "level", "balance", "now-playing" or "blank"`)
	return panel.Spec{}
}

func dial(v any, path string) *Dial {
	if v == nil {
		return nil
	}
	o := jsonx.Obj(v, path, "turn", "directions", "step", "press", "status", "refresh", "panel", "headset")
	d := &Dial{Directions: Directions{Left: "down", Right: "up"}, Step: 1}
	if dv := o.Get("directions"); jsonx.Defined(dv) {
		do := jsonx.Obj(dv, path+".directions", "left", "right")
		d.Directions.Left = jsonx.Str(do.Get("left"), path+".directions.left")
		d.Directions.Right = jsonx.Str(do.Get("right"), path+".directions.right")
	}
	d.Turn = jsonx.OptArgv(o.Get("turn"), path+".turn")
	if s := o.Get("step"); jsonx.Defined(s) {
		d.Step = jsonx.Num(s, path+".step", 0, 1000)
	}
	d.Press = jsonx.OptArgv(o.Get("press"), path+".press")
	d.Status = status(o.Get("status"), path+".status")
	d.Refresh = triggers(o.Get("refresh"), path+".refresh")
	d.Panel = panelSpec(o.Get("panel"), path+".panel")
	d.Headset = headset(o.Get("headset"), path+".headset", false)
	if d.Headset.Role == HeadsetMix && (d.Panel.Kind != panel.Balance || d.Turn == nil) {
		jsonx.Fail(path+".headset.role", `"mix" needs a balance panel and a turn command: tally turns the dial to the position of the wheel`)
	}
	if len(d.Refresh) > 0 && !d.Status.IsSet() {
		jsonx.Fail(path+".refresh", "needs a status command to run")
	}
	return d
}

// headset reads a "headset" object. A dial can have the role mic or mix.
func headset(v any, path string, isKey bool) Headset {
	if !jsonx.Defined(v) {
		return Headset{}
	}
	h := Headset{BatteryLow: DefaultBatteryLow, BatteryCritical: DefaultBatteryCritical}
	o := jsonx.Obj(v, path, "role", "batteryLow", "batteryCritical", "pauseMedia", "chat", "autoSwitch")
	switch role := o.Get("role"); {
	case role == "output" && isKey:
		h.Role = HeadsetOutput
	case role == "mic":
		h.Role = HeadsetMic
	case role == "mix" && !isKey:
		h.Role = HeadsetMix
	case isKey:
		jsonx.Fail(path+".role", `must be "output" or "mic"`)
	default:
		jsonx.Fail(path+".role", `must be "mic" or "mix"`)
	}
	if c := o.Get("chat"); jsonx.Defined(c) {
		if h.Role != HeadsetMix {
			jsonx.Fail(path+".chat", `is only for the role "mix"`)
		}
		switch c {
		case "left":
		case "right":
			h.ChatRight = true
		default:
			jsonx.Fail(path+".chat", `must be "left" or "right"`)
		}
	}
	for _, f := range []string{"batteryLow", "batteryCritical", "pauseMedia", "autoSwitch"} {
		if o.Has(f) && h.Role != HeadsetOutput {
			jsonx.Fail(path+"."+f, `is only for the role "output"`)
		}
	}
	h.PauseMedia = jsonx.Bool(o.Get("pauseMedia"), path+".pauseMedia")
	if a := o.Get("autoSwitch"); jsonx.Defined(a) {
		ao := jsonx.Obj(a, path+".autoSwitch", "on", "off")
		h.AutoSwitch.On = jsonx.OptArgv(ao.Get("on"), path+".autoSwitch.on")
		h.AutoSwitch.Off = jsonx.OptArgv(ao.Get("off"), path+".autoSwitch.off")
		if h.AutoSwitch.On == nil && h.AutoSwitch.Off == nil {
			jsonx.Fail(path+".autoSwitch", `needs "on", "off" or both: the command that tally runs when the headset turns on or off`)
		}
	}
	if l := o.Get("batteryLow"); jsonx.Defined(l) {
		h.BatteryLow = percent(l, path+".batteryLow")
	}
	if c := o.Get("batteryCritical"); jsonx.Defined(c) {
		h.BatteryCritical = percent(c, path+".batteryCritical")
	}
	if h.BatteryCritical > h.BatteryLow {
		jsonx.Fail(path+".batteryCritical", itoa(h.BatteryCritical)+" is more than batteryLow: it must be from 0 to "+itoa(h.BatteryLow))
	}
	return h
}

func percent(v any, path string) int {
	return jsonx.Whole(v, path, 0, 100, "percent")
}

// headsetRoles checks the roles together: one output key and one mic key
// at most, and a mic needs the output key; a mic dial also needs the mic
// key, which shows why a press does nothing.
func headsetRoles(cfg *Config) {
	output, mic := -1, -1
	for i, k := range cfg.Keys {
		k, ok := k.(*CommandKey)
		if !ok {
			continue
		}
		path := "config.keys[" + itoa(i) + "].headset.role"
		switch k.Headset.Role {
		case HeadsetOutput:
			if output >= 0 {
				jsonx.Fail(path, `key `+itoa(output)+` already has the role "output"; only one key can have it`)
			}
			output = i
		case HeadsetMic:
			if mic >= 0 {
				jsonx.Fail(path, `key `+itoa(mic)+` already has the role "mic"; only one key can have it`)
			}
			mic = i
		}
	}
	if mic >= 0 && output < 0 {
		jsonx.Fail("config.keys["+itoa(mic)+"].headset.role", `"mic" needs a key with the role "output", to know when the headset is the active setup`)
	}
	for i, d := range cfg.Dials {
		if d != nil && d.Headset.Role == HeadsetMic && mic < 0 {
			jsonx.Fail("config.dials["+itoa(i)+"].headset.role", `"mic" needs a key with the role "mic", to show why a press does nothing`)
		}
	}
}

// list checks a list of at most max entries and pads it with null.
func list(v any, path string, max int) []any {
	out := make([]any, max)
	if !jsonx.Defined(v) {
		return out
	}
	l, ok := v.([]any)
	if !ok {
		jsonx.Fail(path, "must be a list")
	}
	if len(l) > max {
		jsonx.Fail(path, "has "+itoa(len(l))+" entries; the deck has "+itoa(max))
	}
	copy(out, l)
	return out
}

func integer(v any, path string, min, max float64) int {
	return jsonx.Whole(v, path, min, max, "pixels")
}

func keyArea(v any, path string) view.KeyArea {
	if !jsonx.Defined(v) {
		return view.KeyArea{}
	}
	o := jsonx.Obj(v, path, "inset", "offset")
	var a view.KeyArea
	if i := o.Get("inset"); jsonx.Defined(i) {
		a.Inset = integer(i, path+".inset", 0, MaxInset)
	}
	if ov := o.Get("offset"); jsonx.Defined(ov) {
		off := jsonx.Obj(ov, path+".offset", "x", "y")
		if x := off.Get("x"); jsonx.Defined(x) {
			a.X = integer(x, path+".offset.x", -MaxInset, MaxInset)
		}
		if y := off.Get("y"); jsonx.Defined(y) {
			a.Y = integer(y, path+".offset.y", -MaxInset, MaxInset)
		}
	}
	for _, c := range []struct {
		name  string
		value int
	}{{"x", a.X}, {"y", a.Y}} {
		if abs(c.value) > a.Inset {
			jsonx.Fail(path+".offset."+c.name, itoa(c.value)+" moves the face out of the key: with an inset of "+
				itoa(a.Inset)+", the offset must be from "+itoa(-a.Inset)+" to "+itoa(a.Inset))
		}
	}
	return a
}

func abs(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

// DefaultHosts gives a new copy of the default map from a host name to a
// site name.
func DefaultHosts() map[string]string {
	return map[string]string{
		"youtube.com":       "YouTube",
		"music.youtube.com": "YouTube Music",
		"youtu.be":          "YouTube",
		"open.spotify.com":  "Spotify",
		"soundcloud.com":    "SoundCloud",
		"twitch.tv":         "Twitch",
		"vimeo.com":         "Vimeo",
		"netflix.com":       "Netflix",
		"bbc.co.uk":         "BBC",
	}
}

// jsLower is JavaScript's toLowerCase for host names. It is Go's
// strings.ToLower, except that U+0130 gives "i" and a combining dot, as
// in JavaScript. The final sigma rule of JavaScript is not copied.
func jsLower(s string) string {
	return strings.ToLower(strings.ReplaceAll(s, "\u0130", "i\u0307"))
}
