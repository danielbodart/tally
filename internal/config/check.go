package config

import (
	"errors"
	"io/fs"
	"math"
	"os"
	"regexp"
	"strings"

	"github.com/danielbodart/tally/internal/jsfmt"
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
	v, err := parseJSON(jsfmt.DecodeText(data))
	if err != nil {
		return nil, &Error{Path: path, Message: "not JSON: " + err.Error()}
	}
	return check(v)
}

// Parse checks the JSON text of a config. Text that is not JSON gives an
// *Error with the path "config".
func Parse(data []byte) (*Config, error) {
	v, err := parseJSON(jsfmt.DecodeText(data))
	if err != nil {
		return nil, &Error{Path: "config", Message: "not JSON: " + err.Error()}
	}
	return check(v)
}

// CheckKeyArea checks a key area as `tally calibrate` gives it from its
// flags (JavaScript Number() of each flag), with the messages of the
// keyArea field under path (for example "calibrate").
func CheckKeyArea(inset, x, y float64, path string) (_ view.KeyArea, err error) {
	defer catch(&err)
	o := &object{values: map[string]any{}}
	o.set("inset", inset)
	off := &object{values: map[string]any{}}
	off.set("x", x)
	off.set("y", y)
	o.set("offset", off)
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

// failure carries the first error up to check, as the TS threw it.
type failure struct{ err *Error }

func fail(path, message string) {
	panic(failure{&Error{Path: path, Message: message}})
}

func failShort(path, message, short string) {
	panic(failure{&Error{Path: path, Message: message, Short: short}})
}

func catch(err *error) {
	if r := recover(); r != nil {
		f, ok := r.(failure)
		if !ok {
			panic(r)
		}
		*err = f.err
	}
}

func check(v any) (_ *Config, err error) {
	defer catch(&err)
	o := obj(v, "config", "$schema", "brightness", "keyArea", "keys", "dials", "theme", "sleep")
	cfg := &Config{Brightness: 70}
	if b := o.get("brightness"); b != undefined {
		cfg.Brightness = num(b, "config.brightness", 0, 100)
	}
	cfg.KeyArea = keyArea(o.get("keyArea"), "config.keyArea")
	keys := list(o.get("keys"), "config.keys", KeyCount)
	for i, k := range keys {
		cfg.Keys[i] = key(k, "config.keys["+itoa(i)+"]")
	}
	dials := list(o.get("dials"), "config.dials", DialCount)
	for i, d := range dials {
		cfg.Dials[i] = dial(d, "config.dials["+itoa(i)+"]")
	}
	headsetRoles(cfg)
	cfg.Theme = layout(o.get("theme"), "config.theme", theme.Defaults())
	cfg.Sleep = sleep(o.get("sleep"), "config.sleep")
	return cfg, nil
}

func sleep(v any, path string) Sleep {
	s := DefaultSleep()
	if v == undefined {
		return s
	}
	o := obj(v, path, "enabled", "quietMs", "quietGapMs", "quietMaxMs")
	if e := o.get("enabled"); e != undefined {
		s.Enabled = boolean(e, path+".enabled")
	}
	if q := o.get("quietMs"); q != undefined {
		s.QuietMs = millis(q, path+".quietMs", 0, 5000)
	}
	if g := o.get("quietGapMs"); g != undefined {
		s.QuietGapMs = millis(g, path+".quietGapMs", 0, 1000)
	}
	if m := o.get("quietMaxMs"); m != undefined {
		s.QuietMaxMs = millis(m, path+".quietMaxMs", 0, 10000)
	}
	if s.QuietMaxMs < s.QuietMs {
		fail(path+".quietMaxMs", itoa(s.QuietMaxMs)+" is shorter than quietMs: it must be from "+itoa(s.QuietMs)+" to 10000")
	}
	return s
}

func millis(v any, path string, min, max float64) int {
	n := num(v, path, min, max)
	if n != math.Trunc(n) {
		fail(path, "must be a whole number of milliseconds")
	}
	return int(n)
}

func itoa(i int) string { return jsfmt.String(float64(i)) }

func isObject(v any) bool {
	_, ok := v.(*object)
	return ok
}

// obj checks that v is an object with only the allowed fields. The first
// unknown field in key order fails.
func obj(v any, path string, allowed ...string) *object {
	o, ok := v.(*object)
	if !ok {
		fail(path, "must be an object")
	}
	for _, k := range o.keys {
		known := false
		for _, a := range allowed {
			if k == a {
				known = true
				break
			}
		}
		if !known {
			fail(path+"."+k, "unknown field; expected one of "+strings.Join(allowed, ", "))
		}
	}
	return o
}

func str(v any, path string) string {
	s, ok := v.(string)
	if !ok {
		fail(path, "must be a string")
	}
	return s
}

func optStr(v any, path string) *string {
	if v == undefined {
		return nil
	}
	s := str(v, path)
	return &s
}

func num(v any, path string, min, max float64) float64 {
	n, ok := v.(float64)
	if !ok || math.IsNaN(n) || math.IsInf(n, 0) {
		fail(path, "must be a number")
	}
	if n < min || n > max {
		fail(path, "must be from "+jsfmt.String(min)+" to "+jsfmt.String(max))
	}
	return n
}

func boolean(v any, path string) bool {
	if v == undefined {
		return false
	}
	b, ok := v.(bool)
	if !ok {
		fail(path, "must be true or false")
	}
	return b
}

func argv(v any, path string) Argv {
	l, ok := v.([]any)
	if !ok || len(l) == 0 {
		fail(path, `must be a non-empty list of strings, e.g. ["playerctl", "next"]`)
	}
	out := make(Argv, len(l))
	for i, a := range l {
		out[i] = str(a, path+"["+itoa(i)+"]")
	}
	return out
}

func optArgv(v any, path string) Argv {
	if v == undefined {
		return nil
	}
	return argv(v, path)
}

func status(v any, path string) Status {
	if v == "media" {
		return Status{Media: true}
	}
	if _, ok := v.(string); ok {
		fail(path, `must be a command (a list of strings) or "media"`)
	}
	return Status{Argv: optArgv(v, path)}
}

func hostMap(v any, path string) map[string]string {
	hosts := DefaultHosts()
	if v == undefined {
		return hosts
	}
	o, ok := v.(*object)
	if !ok {
		fail(path, "must be an object from host name to site name")
	}
	for _, h := range o.keys {
		hosts[jsLower(h)] = str(o.values[h], path+"."+h)
	}
	return hosts
}

var colourRE = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)

func colour(v any, path string) string {
	if v == undefined {
		return ""
	}
	c := str(v, path)
	if !colourRE.MatchString(c) {
		fail(path, "must be a colour like #2BD46A")
	}
	return c
}

func icon(v any, path string, f *Face) {
	if v == undefined {
		return
	}
	if name, ok := v.(string); ok {
		i := BuiltinIcon(name)
		if i == nil {
			fail(path, `unknown icon "`+name+`"; known: `+strings.Join(theme.IconNames(), ", "))
		}
		f.Icon, f.IconName = i, name
		return
	}
	o := obj(v, path, "d", "filled", "solid")
	i := &theme.Icon{D: str(o.get("d"), path+".d")}
	i.Filled = boolean(o.get("filled"), path+".filled")
	if s := optStr(o.get("solid"), path+".solid"); s != nil {
		i.Solid = *s
	}
	f.Icon = i
}

var faceFields = []string{"icon", "label", "sub", "tone"}

// stateFields are the fields of a state: a face, and blink.
var stateFields = []string{"icon", "label", "sub", "tone", "blink"}

func face(o *object, path string) Face {
	var f Face
	icon(o.get("icon"), path+".icon", &f)
	f.Label = optStr(o.get("label"), path+".label")
	f.Sub = optStr(o.get("sub"), path+".sub")
	if t := o.get("tone"); t != undefined {
		s := str(t, path+".tone")
		if _, ok := theme.ToneOf(s); !ok {
			fail(path+".tone", `unknown tone "`+s+`"; known: `+strings.Join(theme.ToneNames(), ", "))
		}
		f.Tone = s
	}
	return f
}

func states(v any, path string) States {
	if v == undefined {
		return nil
	}
	o, ok := v.(*object)
	if !ok {
		fail(path, "must be an object from status output to a face")
	}
	out := make(States, 0, len(o.keys))
	for _, k := range o.keys {
		p := path + "." + k
		so := obj(o.values[k], p, stateFields...)
		f := face(so, p)
		f.Blink = boolean(so.get("blink"), p+".blink")
		f.BlinkSet = so.has("blink")
		out = append(out, State{Name: k, Face: f})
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
	if o, ok := v.(*object); ok {
		if o.has("interval") {
			obj(o, path, "interval")
			return Trigger{Kind: TriggerInterval, Seconds: num(o.get("interval"), path+".interval", 0.1, 86400)}
		}
		if o.has("follow") {
			obj(o, path, "follow")
			return Trigger{Kind: TriggerFollow, Argv: argv(o.get("follow"), path+".follow")}
		}
	}
	fail(path, `must be "audio", "player", {"interval": seconds} or {"follow": [command...]}`)
	return Trigger{}
}

func triggers(v any, path string) []Trigger {
	if v == undefined {
		return nil
	}
	l, ok := v.([]any)
	if !ok {
		fail(path, "must be a list")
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
	o, ok := v.(*object)
	if !ok {
		fail(path, "must be an object or null")
	}
	switch o.get("kind") {
	case "atem-fade-to-black":
		obj(o, path, withFace("kind", "host", "states")...)
		k := &AtemKey{Host: str(o.get("host"), path+".host")}
		k.Face = face(o, path)
		k.States = states(o.get("states"), path+".states")
		return k
	case "camera":
		obj(o, path, withFace("kind", "host", "power", "device", "states")...)
		k := &CameraKey{Host: str(o.get("host"), path+".host")}
		if k.Host == "" {
			fail(path+".host", "must be the address of the ATEM")
		}
		k.Power = power(o.get("power"), path+".power")
		if d := optStr(o.get("device"), path+".device"); d != nil {
			if *d == "" {
				fail(path+".device", "must be a part of the camera's V4L2 name, such as \"ATEM Mini Pro\"")
			}
			k.Device = *d
		}
		k.Face = face(o, path)
		k.States = states(o.get("states"), path+".states")
		for _, st := range k.States {
			if !contains(cameraStates, st.Name) {
				fail(path+".states."+st.Name, "unknown state; known: "+strings.Join(cameraStates, ", "))
			}
		}
		return k
	case "media":
		obj(o, path, withFace("kind", "press", "longPress", "doubleTap", "status", "states", "refresh", "art", "artOverlay", "hosts")...)
		art := boolean(o.get("art"), path+".art")
		k := &MediaKey{Press: optArgv(o.get("press"), path+".press")}
		k.Gestures = gestures(o, path)
		k.Status = status(o.get("status"), path+".status")
		if !k.Status.IsSet() {
			k.Status = Status{Media: true}
		}
		k.Face = face(o, path)
		k.States = states(o.get("states"), path+".states")
		if r := o.get("refresh"); r == undefined {
			k.Refresh = []Trigger{{Kind: TriggerPlayer}}
		} else {
			k.Refresh = triggers(r, path+".refresh")
		}
		k.Art = art || o.get("art") == undefined
		k.ArtOverlay = 0.55
		if a := o.get("artOverlay"); a != undefined {
			k.ArtOverlay = num(a, path+".artOverlay", 0, 1)
		}
		k.Hosts = hostMap(o.get("hosts"), path+".hosts")
		return k
	case undefined, "command":
	default:
		fail(path+".kind", `must be "command", "media", "atem-fade-to-black" or "camera"`)
	}
	obj(o, path, withFace("kind", "press", "longPress", "doubleTap", "status", "states", "refresh", "headset", "recording", "needs")...)
	k := &CommandKey{Press: optArgv(o.get("press"), path+".press")}
	k.Gestures = gestures(o, path)
	k.Status = status(o.get("status"), path+".status")
	k.Face = face(o, path)
	k.States = states(o.get("states"), path+".states")
	k.Refresh = triggers(o.get("refresh"), path+".refresh")
	k.Headset = headset(o.get("headset"), path+".headset", true)
	if k.Headset.Role == HeadsetOutput && !k.Status.IsSet() {
		fail(path+".headset", "needs a status command: its state tells if the headset is the active setup")
	}
	k.Recording = boolean(o.get("recording"), path+".recording")
	if _, live := k.States.Lookup("live"); k.Recording && (!k.Status.IsSet() || !live) {
		fail(path+".recording", `needs a status command and a state "live": the key shows the programs that record while the mic is live`)
	}
	k.Needs = needs(o.get("needs"), path+".needs")
	if len(k.States) > 0 && !k.Status.IsSet() {
		fail(path+".states", "needs a status command to choose between them")
	}
	if len(k.Refresh) > 0 && !k.Status.IsSet() {
		fail(path+".refresh", "needs a status command to run")
	}
	return k
}

// cameraStates are the states of a camera key, in the order of the
// README.
var cameraStates = []string{"off", "unknown", "starting", "ready", "live", "ftb", "fading"}

// CameraStates gives the state names of a camera key.
func CameraStates() []string { return append([]string(nil), cameraStates...) }

// gestures reads the "longPress" and "doubleTap" commands of a key.
func gestures(o *object, path string) Gestures {
	return Gestures{
		LongPress: optArgv(o.get("longPress"), path+".longPress"),
		DoubleTap: optArgv(o.get("doubleTap"), path+".doubleTap"),
	}
}

// power reads the "power" object of a camera key.
func power(v any, path string) Power {
	if v == undefined {
		fail(path, `is needed: {"on": [command...], "off": [command...], "status": [command...]}`)
	}
	o := obj(v, path, "on", "off", "status", "refresh")
	p := Power{
		On:     argv(o.get("on"), path+".on"),
		Off:    argv(o.get("off"), path+".off"),
		Status: argv(o.get("status"), path+".status"),
	}
	if r := o.get("refresh"); r == undefined {
		p.Refresh = []Trigger{{Kind: TriggerInterval, Seconds: 30}}
	} else {
		p.Refresh = triggers(r, path+".refresh")
	}
	return p
}

// needs reads a "needs" object: from the name of a default input to the
// name of the input that must be there.
func needs(v any, path string) map[string]string {
	if v == undefined {
		return nil
	}
	o, ok := v.(*object)
	if !ok {
		fail(path, "must be an object from the name of a default input to the name of the input that must be there")
	}
	out := make(map[string]string, len(o.keys))
	for _, k := range o.keys {
		if k == "" {
			fail(path, "has an empty input name")
		}
		n := str(o.values[k], path+"."+k)
		if n == "" {
			fail(path+"."+k, "must be the name of an input")
		}
		out[k] = n
	}
	return out
}

func panel(v any, path string) Panel {
	if v == undefined || v == nil {
		return Panel{Kind: PanelBlank}
	}
	o, ok := v.(*object)
	if !ok {
		fail(path, "must be an object")
	}
	switch o.get("kind") {
	case "blank":
		obj(o, path, "kind")
		return Panel{Kind: PanelBlank}
	case "level":
		obj(o, path, "kind", "label", "badge", "color")
		badge := boolean(o.get("badge"), path+".badge")
		label := str(o.get("label"), path+".label")
		return Panel{Kind: PanelLevel, Label: label, Badge: badge, Color: colour(o.get("color"), path+".color")}
	case "balance":
		obj(o, path, "kind", "left", "right", "leftColor", "rightColor")
		p := Panel{Kind: PanelBalance}
		p.Left = str(o.get("left"), path+".left")
		p.Right = str(o.get("right"), path+".right")
		p.LeftColor = colour(o.get("leftColor"), path+".leftColor")
		p.RightColor = colour(o.get("rightColor"), path+".rightColor")
		return p
	case "now-playing":
		obj(o, path, "kind", "hosts")
		return Panel{Kind: PanelNowPlaying, Hosts: hostMap(o.get("hosts"), path+".hosts")}
	}
	fail(path+".kind", `must be "level", "balance", "now-playing" or "blank"`)
	return Panel{}
}

func dial(v any, path string) *Dial {
	if v == nil {
		return nil
	}
	o := obj(v, path, "turn", "directions", "step", "press", "status", "refresh", "panel", "headset")
	d := &Dial{Directions: Directions{Left: "down", Right: "up"}, Step: 1}
	if dv := o.get("directions"); dv != undefined {
		do := obj(dv, path+".directions", "left", "right")
		d.Directions.Left = str(do.get("left"), path+".directions.left")
		d.Directions.Right = str(do.get("right"), path+".directions.right")
	}
	d.Turn = optArgv(o.get("turn"), path+".turn")
	if s := o.get("step"); s != undefined {
		d.Step = num(s, path+".step", 0, 1000)
	}
	d.Press = optArgv(o.get("press"), path+".press")
	d.Status = status(o.get("status"), path+".status")
	d.Refresh = triggers(o.get("refresh"), path+".refresh")
	d.Panel = panel(o.get("panel"), path+".panel")
	d.Headset = headset(o.get("headset"), path+".headset", false)
	if d.Headset.Role == HeadsetMix && (d.Panel.Kind != PanelBalance || d.Turn == nil) {
		fail(path+".headset.role", `"mix" needs a balance panel and a turn command: tally turns the dial to the position of the wheel`)
	}
	if len(d.Refresh) > 0 && !d.Status.IsSet() {
		fail(path+".refresh", "needs a status command to run")
	}
	return d
}

// headset reads a "headset" object. A dial can have the role mic or mix.
func headset(v any, path string, isKey bool) Headset {
	if v == undefined {
		return Headset{}
	}
	h := Headset{BatteryLow: DefaultBatteryLow, BatteryCritical: DefaultBatteryCritical}
	o := obj(v, path, "role", "batteryLow", "batteryCritical", "pauseMedia", "chat", "autoSwitch")
	switch role := o.get("role"); {
	case role == "output" && isKey:
		h.Role = HeadsetOutput
	case role == "mic":
		h.Role = HeadsetMic
	case role == "mix" && !isKey:
		h.Role = HeadsetMix
	case isKey:
		fail(path+".role", `must be "output" or "mic"`)
	default:
		fail(path+".role", `must be "mic" or "mix"`)
	}
	if c := o.get("chat"); c != undefined {
		if h.Role != HeadsetMix {
			fail(path+".chat", `is only for the role "mix"`)
		}
		switch c {
		case "left":
		case "right":
			h.ChatRight = true
		default:
			fail(path+".chat", `must be "left" or "right"`)
		}
	}
	for _, f := range []string{"batteryLow", "batteryCritical", "pauseMedia", "autoSwitch"} {
		if o.has(f) && h.Role != HeadsetOutput {
			fail(path+"."+f, `is only for the role "output"`)
		}
	}
	h.PauseMedia = boolean(o.get("pauseMedia"), path+".pauseMedia")
	if a := o.get("autoSwitch"); a != undefined {
		ao := obj(a, path+".autoSwitch", "on", "off")
		h.AutoSwitch.On = optArgv(ao.get("on"), path+".autoSwitch.on")
		h.AutoSwitch.Off = optArgv(ao.get("off"), path+".autoSwitch.off")
		if h.AutoSwitch.On == nil && h.AutoSwitch.Off == nil {
			fail(path+".autoSwitch", `needs "on", "off" or both: the command that tally runs when the headset turns on or off`)
		}
	}
	if l := o.get("batteryLow"); l != undefined {
		h.BatteryLow = percent(l, path+".batteryLow")
	}
	if c := o.get("batteryCritical"); c != undefined {
		h.BatteryCritical = percent(c, path+".batteryCritical")
	}
	if h.BatteryCritical > h.BatteryLow {
		fail(path+".batteryCritical", itoa(h.BatteryCritical)+" is more than batteryLow: it must be from 0 to "+itoa(h.BatteryLow))
	}
	return h
}

func percent(v any, path string) int {
	n := num(v, path, 0, 100)
	if n != math.Trunc(n) {
		fail(path, "must be a whole number of percent")
	}
	return int(n)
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
				fail(path, `key `+itoa(output)+` already has the role "output"; only one key can have it`)
			}
			output = i
		case HeadsetMic:
			if mic >= 0 {
				fail(path, `key `+itoa(mic)+` already has the role "mic"; only one key can have it`)
			}
			mic = i
		}
	}
	if mic >= 0 && output < 0 {
		fail("config.keys["+itoa(mic)+"].headset.role", `"mic" needs a key with the role "output", to know when the headset is the active setup`)
	}
	for i, d := range cfg.Dials {
		if d != nil && d.Headset.Role == HeadsetMic && mic < 0 {
			fail("config.dials["+itoa(i)+"].headset.role", `"mic" needs a key with the role "mic", to show why a press does nothing`)
		}
	}
}

// list checks a list of at most max entries and pads it with null.
func list(v any, path string, max int) []any {
	out := make([]any, max)
	if v == undefined {
		return out
	}
	l, ok := v.([]any)
	if !ok {
		fail(path, "must be a list")
	}
	if len(l) > max {
		fail(path, "has "+itoa(len(l))+" entries; the deck has "+itoa(max))
	}
	copy(out, l)
	return out
}

func integer(v any, path string, min, max float64) int {
	n := num(v, path, min, max)
	if n != math.Trunc(n) {
		fail(path, "must be a whole number of pixels")
	}
	return int(n)
}

func keyArea(v any, path string) view.KeyArea {
	if v == undefined {
		return view.KeyArea{}
	}
	o := obj(v, path, "inset", "offset")
	var a view.KeyArea
	if i := o.get("inset"); i != undefined {
		a.Inset = integer(i, path+".inset", 0, MaxInset)
	}
	if ov := o.get("offset"); ov != undefined {
		off := obj(ov, path+".offset", "x", "y")
		if x := off.get("x"); x != undefined {
			a.X = integer(x, path+".offset.x", -MaxInset, MaxInset)
		}
		if y := off.get("y"); y != undefined {
			a.Y = integer(y, path+".offset.y", -MaxInset, MaxInset)
		}
	}
	for _, c := range []struct {
		name  string
		value int
	}{{"x", a.X}, {"y", a.Y}} {
		if abs(c.value) > a.Inset {
			fail(path+".offset."+c.name, itoa(c.value)+" moves the face out of the key: with an inset of "+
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
