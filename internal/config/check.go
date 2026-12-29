package config

import (
	"errors"
	"io/fs"
	"os"
	"regexp"
	"strings"
	"time"

	"github.com/danielbodart/tally/internal/core"
	"github.com/danielbodart/tally/internal/face"
	"github.com/danielbodart/tally/internal/jsfmt"
	"github.com/danielbodart/tally/internal/jsonx"
	"github.com/danielbodart/tally/internal/module"
	"github.com/danielbodart/tally/internal/panel"
	"github.com/danielbodart/tally/internal/theme"
	"github.com/danielbodart/tally/internal/view"
)

// Load reads and checks the config file at path, with the modules of
// the wiring. mods may be nil: then only the core forms are known.
//
// Errors: "<path>: cannot read: <reason>", "<path>: not JSON: <reason>",
// or a check's *Error. The reasons are Go's, not Bun's.
func Load(path string, mods *module.Registry) (*Config, error) {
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
	return check(v, mods)
}

// Parse checks the JSON text of a config, with the modules of the
// wiring (mods may be nil). Text that is not JSON gives an *Error with
// the path "config".
func Parse(data []byte, mods *module.Registry) (*Config, error) {
	v, err := jsonx.Parse(jsfmt.DecodeText(data))
	if err != nil {
		return nil, &Error{Path: "config", Message: "not JSON: " + err.Error()}
	}
	return check(v, mods)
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

// checker checks one config with the modules of the wiring.
type checker struct {
	mods *module.Registry
	// ids gives the path of each id that a key or a dial has.
	ids map[string]string
}

// coreMoved are the "moved; use ..." texts of the core forms.
var coreMoved = map[string]string{
	"kind.command": `a key with no "kind": it is the generic key`,
}

// moved fails with the "moved; use ..." text of a removed form, if it
// has one.
func (c *checker) moved(key, path string) {
	t, ok := coreMoved[key]
	if !ok {
		t, ok = c.mods.Moved(key)
	}
	if ok {
		jsonx.Fail(path, "moved; use "+t)
	}
}

// obj is jsonx.Obj, but a removed field of the place (key, dial or
// panel) fails with its "moved; use ..." text first.
func (c *checker) obj(v any, path, place string, allowed ...string) *jsonx.Object {
	if o, ok := v.(*jsonx.Object); ok {
		for _, k := range o.Keys() {
			if !contains(allowed, k) {
				c.moved(place+"."+k, path+"."+k)
			}
		}
	}
	return jsonx.Obj(v, path, allowed...)
}

// coreFields are the top-level fields of the core.
var coreFields = []string{"$schema", "version", "brightness", "keyArea", "keys", "dials", "theme", "sleep"}

func check(v any, mods *module.Registry) (_ *Config, err error) {
	defer jsonx.Catch(&err)
	c := &checker{mods: mods, ids: map[string]string{}}
	top, ok := v.(*jsonx.Object)
	if !ok {
		jsonx.Fail("config", "must be an object")
	}
	version(top.Get("version"))
	allowed := append([]string(nil), coreFields...)
	sections := mods.Sections()
	for _, s := range sections {
		allowed = append(allowed, s.Key)
	}
	o := jsonx.Obj(top, "config", allowed...)
	cfg := &Config{Version: Version, Brightness: 70}
	if b := o.Get("brightness"); jsonx.Defined(b) {
		cfg.Brightness = jsonx.Num(b, "config.brightness", 0, 100)
	}
	cfg.KeyArea = keyArea(o.Get("keyArea"), "config.keyArea")
	keys := list(o.Get("keys"), "config.keys", KeyCount)
	for i, k := range keys {
		cfg.Keys[i] = c.key(k, "config.keys["+itoa(i)+"]")
	}
	dials := list(o.Get("dials"), "config.dials", DialCount)
	for i, d := range dials {
		cfg.Dials[i] = c.dial(d, "config.dials["+itoa(i)+"]")
	}
	headsetRoles(cfg)
	env := module.CheckEnv{
		HasSlot:   func(id string) bool { _, ok := c.ids[id]; return ok },
		HasSource: mods.HasSource,
		HasAction: mods.HasAction,
	}
	for _, s := range sections {
		sv := o.Get(s.Key)
		if !jsonx.Defined(sv) {
			continue
		}
		so, ok := sv.(*jsonx.Object)
		if !ok {
			jsonx.Fail("config."+s.Key, "must be an object")
		}
		parsed, err := s.Check(so, env)
		if err != nil {
			return nil, err
		}
		if cfg.Sections == nil {
			cfg.Sections = map[string]any{}
		}
		cfg.Sections[s.Key] = parsed
	}
	cfg.Theme = layout(o.Get("theme"), "config.theme", theme.Defaults())
	cfg.Sleep = c.sleep(o.Get("sleep"), "config.sleep")
	return cfg, nil
}

// version checks the schema version: it must be Version.
func version(v any) {
	if !jsonx.Defined(v) {
		jsonx.Fail("config.version", "missing; this tally needs "+itoa(Version))
	}
	if n, ok := v.(float64); !ok || n != Version {
		jsonx.Fail("config.version", "must be "+itoa(Version)+"; this tally reads only schema version "+itoa(Version)+": see the README")
	}
}

var idRE = regexp.MustCompile(`^[A-Za-z0-9_.-]+$`)

// id reads the optional id of a key or a dial. Ids are unique.
func (c *checker) id(v any, path string) string {
	if !jsonx.Defined(v) {
		return ""
	}
	id := jsonx.Str(v, path)
	if !idRE.MatchString(id) {
		jsonx.Fail(path, "must be letters, digits, _, . or -, such as \"mic\"")
	}
	if at, ok := c.ids[id]; ok {
		jsonx.Fail(path, `"`+id+`" is the id of `+at+` too; each id must be unique`)
	}
	c.ids[id] = strings.TrimSuffix(strings.TrimPrefix(path, "config."), ".id")
	return id
}

// sleep reads the "sleep" object: {"source": status, "state": name}
// and the quiet times. With no "sleep", the deck never sleeps.
func (c *checker) sleep(v any, path string) Sleep {
	s := DefaultSleep()
	if !jsonx.Defined(v) {
		return s
	}
	if o, ok := v.(*jsonx.Object); ok && o.Has("enabled") {
		jsonx.Fail(path+".enabled", `moved; use "source" and "state": the deck sleeps while that source has that state, such as {"source": "display", "state": "off"}. Leave out "sleep" for no sleep`)
	}
	o := jsonx.Obj(v, path, "source", "state", "quietMs", "quietGapMs", "quietMaxMs")
	if !o.Has("source") || !o.Has("state") {
		jsonx.Fail(path, `needs "source" and "state": the deck sleeps while that source has that state, such as {"source": "display", "state": "off"}`)
	}
	s.Source = c.namedSource(o.Get("source"), path+".source")
	s.State = jsonx.Str(o.Get("state"), path+".state")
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

// statusForms are the forms of a status, for its error.
const statusForms = `must be a command (a list of strings), {"source": name} or {"cmd": [command...]}`

// status reads a status: an argv (the source "exec"), {"cmd": argv}, or
// {"source": name, "args": [...]} for a source of a module. Missing is
// no status.
func (c *checker) status(v any, path string) Status {
	if !jsonx.Defined(v) {
		return Status{}
	}
	return Status{c.sourceRef(v, path)}
}

func (c *checker) sourceRef(v any, path string) core.SourceRef {
	switch v := v.(type) {
	case string:
		c.moved("status."+v, path)
	case []any:
		return core.SourceRef{Name: core.ExecSource, Args: jsonx.Argv(v, path)}
	case *jsonx.Object:
		switch {
		case v.Has("cmd"):
			o := jsonx.Obj(v, path, "cmd")
			return core.SourceRef{Name: core.ExecSource, Args: jsonx.Argv(o.Get("cmd"), path+".cmd")}
		case v.Has("source"):
			o := jsonx.Obj(v, path, "source", "args")
			name := jsonx.Str(o.Get("source"), path+".source")
			if !c.hasSource(name) {
				jsonx.Fail(path+".source", `unknown source "`+name+`"; no module of this tally gives it`)
			}
			ref := core.SourceRef{Name: name}
			if a := o.Get("args"); jsonx.Defined(a) {
				ref.Args = jsonx.Argv(a, path+".args")
			}
			needsArgs(ref, path)
			return ref
		}
	}
	jsonx.Fail(path, statusForms)
	return core.SourceRef{}
}

func (c *checker) hasSource(name string) bool {
	return name == core.ExecSource || c.mods.HasSource(name)
}

func (c *checker) hasAction(name string) bool {
	return name == core.ExecAction || c.mods.HasAction(name)
}

// actionForms are the forms of an action, for its error.
const actionForms = `must be a command (a list of strings), {"action": name, "args": [...]}, {"all": [...]}, {"then": [...]} or {"wait": {...}}`

// action reads an action. Missing is none: nil.
func (c *checker) action(v any, path string) Action {
	if !jsonx.Defined(v) {
		return nil
	}
	a := c.actionRef(v, path)
	return &a
}

func (c *checker) actionRef(v any, path string) core.ActionRef {
	switch v := v.(type) {
	case []any:
		return core.ExecRef(jsonx.Argv(v, path))
	case *jsonx.Object:
		switch {
		case v.Has("action"):
			o := jsonx.Obj(v, path, "action", "args")
			name := jsonx.Str(o.Get("action"), path+".action")
			switch name {
			case core.All, core.Then, core.WaitFor:
				jsonx.Fail(path+".action", `"`+name+`" is a composite action: use {"`+name+`": ...}`)
			}
			if !c.hasAction(name) {
				jsonx.Fail(path+".action", `unknown action "`+name+`"; no module of this tally gives it`)
			}
			ref := core.ActionRef{Name: name}
			if a := o.Get("args"); jsonx.Defined(a) {
				ref.Args = jsonx.Argv(a, path+".args")
			}
			return ref
		case v.Has(core.All), v.Has(core.Then):
			name := core.All
			if v.Has(core.Then) {
				name = core.Then
			}
			o := jsonx.Obj(v, path, name)
			p := path + "." + name
			l, ok := o.Get(name).([]any)
			if !ok || len(l) == 0 {
				jsonx.Fail(p, "must be a non-empty list of actions")
			}
			ref := core.ActionRef{Name: name, Steps: make([]core.ActionRef, len(l))}
			for i, s := range l {
				ref.Steps[i] = c.actionRef(s, p+"["+itoa(i)+"]")
			}
			return ref
		case v.Has(core.WaitFor):
			o := jsonx.Obj(v, path, core.WaitFor)
			return core.ActionRef{Name: core.WaitFor, Wait: c.wait(o.Get(core.WaitFor), path+"."+core.WaitFor)}
		}
	}
	jsonx.Fail(path, actionForms)
	return core.ActionRef{}
}

// wait reads the condition of a wait step: {"source": status, "state":
// name, "timeout": "30s"} or {"delay": "2s"}.
func (c *checker) wait(v any, path string) core.Wait {
	o, ok := v.(*jsonx.Object)
	if ok && o.Has("delay") {
		o = jsonx.Obj(o, path, "delay")
		return core.Wait{Delay: duration(o.Get("delay"), path+".delay")}
	}
	o = jsonx.Obj(v, path, "source", "state", "timeout", "every")
	if !o.Has("source") {
		jsonx.Fail(path, `needs "source" and "state", or "delay"`)
	}
	w := core.Wait{Source: c.namedSource(o.Get("source"), path+".source")}
	w.State = jsonx.Str(o.Get("state"), path+".state")
	if t := o.Get("timeout"); jsonx.Defined(t) {
		w.Timeout = duration(t, path+".timeout")
	}
	if e := o.Get("every"); jsonx.Defined(e) {
		w.Every = duration(e, path+".every")
	}
	return w
}

// namedSource reads the source of a wait or of the sleep: a source's
// name, or any form of a status.
func (c *checker) namedSource(v any, path string) core.SourceRef {
	name, ok := v.(string)
	if !ok {
		return c.sourceRef(v, path)
	}
	if !c.hasSource(name) {
		jsonx.Fail(path, `unknown source "`+name+`"; no module of this tally gives it`)
	}
	ref := core.SourceRef{Name: name}
	needsArgs(ref, path)
	return ref
}

// needsArgs fails a command source with no command: exec and follow run
// their args.
func needsArgs(ref core.SourceRef, path string) {
	if (ref.Name == core.ExecSource || ref.Name == core.FollowSource) && len(ref.Args) == 0 {
		jsonx.Fail(path, `the source "`+ref.Name+`" needs "args": the command to run, such as ["studio", "video", "status"]`)
	}
}

// duration reads a time such as "2s" or "500ms": more than 0.
func duration(v any, path string) time.Duration {
	s := jsonx.Str(v, path)
	d, err := time.ParseDuration(s)
	if err != nil || d <= 0 {
		jsonx.Fail(path, `must be a time such as "2s" or "500ms"`)
	}
	return d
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

var faceFields = []string{"icon", "label", "sub", "tone", "accent"}

// stateFields are the fields of a state: a face, and blink.
var stateFields = []string{"icon", "label", "sub", "tone", "accent", "blink"}

func faceSpec(o *jsonx.Object, path string) face.Spec {
	var f face.Spec
	icon(o.Get("icon"), path+".icon", &f)
	f.Label = template(o.Get("label"), path+".label")
	f.Sub = template(o.Get("sub"), path+".sub")
	if t := o.Get("tone"); jsonx.Defined(t) {
		s := jsonx.Str(t, path+".tone")
		if _, ok := theme.ToneOf(s); !ok {
			jsonx.Fail(path+".tone", `unknown tone "`+s+`"; known: `+strings.Join(theme.ToneNames(), ", "))
		}
		f.Tone = s
	}
	f.Accent = strings.ToUpper(colour(o.Get("accent"), path+".accent"))
	return f
}

// template reads a text that can hold {field}. A {1} of the old schema
// fails: the fields have names now.
func template(v any, path string) *string {
	t := jsonx.OptStr(v, path)
	if t != nil {
		if m := face.Positional.FindString(*t); m != "" {
			jsonx.Fail(path, m+" moved; use a named field, such as {level}: the status prints level=16 on a line of its own")
		}
	}
	return t
}

func states(v any, path string) face.States {
	if !jsonx.Defined(v) {
		return nil
	}
	o, ok := v.(*jsonx.Object)
	if !ok {
		jsonx.Fail(path, "must be an object from a state name to a face")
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

func (c *checker) trigger(v any, path string) Trigger {
	if name, ok := v.(string); ok {
		if c.mods.HasTopic(name) {
			return Trigger{Topic: name}
		}
		c.moved("refresh."+name, path)
	}
	if o, ok := v.(*jsonx.Object); ok {
		if o.Has("interval") {
			jsonx.Obj(o, path, "interval")
			return Trigger{Seconds: jsonx.Num(o.Get("interval"), path+".interval", 0.1, 86400)}
		}
		if o.Has("follow") {
			jsonx.Obj(o, path, "follow")
			return Trigger{Follow: jsonx.Argv(o.Get("follow"), path+".follow")}
		}
	}
	forms := ""
	for _, t := range c.mods.Topics() {
		forms += `"` + t + `", `
	}
	jsonx.Fail(path, "must be "+forms+`{"interval": seconds} or {"follow": [command...]}`)
	return Trigger{}
}

func (c *checker) triggers(v any, path string) []Trigger {
	if !jsonx.Defined(v) {
		return nil
	}
	l, ok := v.([]any)
	if !ok {
		jsonx.Fail(path, "must be a list")
	}
	out := make([]Trigger, len(l))
	for i, t := range l {
		out[i] = c.trigger(t, path+"["+itoa(i)+"]")
	}
	return out
}

func withFace(extra ...string) []string {
	return append(extra, faceFields...)
}

// genericKeyFields are the fields of the generic key.
//
// TODO(step 5, step 8): headset, recording and needs move to the
// sections of the headset and audio modules.
var genericKeyFields = withFace("id", "press", "longPress", "doubleTap", "status", "states", "refresh", "image", "imageOverlay",
	"headset", "recording", "needs")

func (c *checker) key(v any, path string) Key {
	if v == nil {
		return nil
	}
	o, ok := v.(*jsonx.Object)
	if !ok {
		jsonx.Fail(path, "must be an object or null")
	}
	switch kind := o.Get("kind"); kind {
	case "atem-fade-to-black":
		// TODO(step 7): the atem module.
		jsonx.Obj(o, path, withFace("kind", "id", "host", "states")...)
		k := &AtemKey{ID: c.id(o.Get("id"), path+".id"), Host: jsonx.Str(o.Get("host"), path+".host")}
		k.Face = faceSpec(o, path)
		k.States = states(o.Get("states"), path+".states")
		return k
	case "camera":
		// TODO(step 7): the camera module.
		jsonx.Obj(o, path, withFace("kind", "id", "host", "power", "device", "states")...)
		k := &CameraKey{ID: c.id(o.Get("id"), path+".id"), Host: jsonx.Str(o.Get("host"), path+".host")}
		if k.Host == "" {
			jsonx.Fail(path+".host", "must be the address of the ATEM")
		}
		k.Power = c.power(o.Get("power"), path+".power")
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
	case jsonx.Undefined{}:
	default:
		if name, ok := kind.(string); ok {
			c.moved("kind."+name, path+".kind")
		}
		jsonx.Fail(path+".kind", `must be "atem-fade-to-black" or "camera", or left out for the generic key`)
	}
	o = c.obj(o, path, "key", genericKeyFields...)
	k := &CommandKey{ID: c.id(o.Get("id"), path+".id"), Press: c.action(o.Get("press"), path+".press")}
	k.Gestures = c.gestures(o, path)
	k.Status = c.status(o.Get("status"), path+".status")
	k.Face = faceSpec(o, path)
	k.Face.Image = jsonx.Str(orEmpty(o.Get("image")), path+".image")
	k.Face.ImageOverlay = face.DefaultImageOverlay
	if a := o.Get("imageOverlay"); jsonx.Defined(a) {
		k.Face.ImageOverlay = jsonx.Num(a, path+".imageOverlay", 0, 1)
	}
	k.States = states(o.Get("states"), path+".states")
	k.Refresh = c.triggers(o.Get("refresh"), path+".refresh")
	k.Headset = headset(o.Get("headset"), path+".headset", true)
	if k.Headset.Role == HeadsetOutput && !k.Status.IsSet() {
		jsonx.Fail(path+".headset", "needs a status: its state tells if the headset is the active setup")
	}
	k.Recording = jsonx.Bool(o.Get("recording"), path+".recording")
	if _, live := k.States.Lookup("live"); k.Recording && (!k.Status.IsSet() || !live) {
		jsonx.Fail(path+".recording", `needs a status and a state "live": the key shows the programs that record while the mic is live`)
	}
	k.Needs = needs(o.Get("needs"), path+".needs")
	if len(k.States) > 0 && !k.Status.IsSet() {
		jsonx.Fail(path+".states", "needs a status to choose between them")
	}
	if len(k.Refresh) > 0 && !k.Status.IsSet() {
		jsonx.Fail(path+".refresh", "needs a status to run")
	}
	return k
}

// orEmpty gives "" for a missing value.
func orEmpty(v any) any {
	if !jsonx.Defined(v) {
		return ""
	}
	return v
}

// cameraStates are the states of a camera key, in the order of the
// README.
var cameraStates = []string{"off", "unknown", "starting", "ready", "live", "ftb", "fading"}

// CameraStates gives the state names of a camera key.
func CameraStates() []string { return append([]string(nil), cameraStates...) }

// gestures reads the "longPress" and "doubleTap" actions of a key.
func (c *checker) gestures(o *jsonx.Object, path string) Gestures {
	return Gestures{
		LongPress: c.action(o.Get("longPress"), path+".longPress"),
		DoubleTap: c.action(o.Get("doubleTap"), path+".doubleTap"),
	}
}

// power reads the "power" object of a camera key.
//
// TODO(step 7): the camera module's section, with the action forms.
func (c *checker) power(v any, path string) Power {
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
		p.Refresh = []Trigger{{Seconds: 30}}
	} else {
		p.Refresh = c.triggers(r, path+".refresh")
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

func (c *checker) panelSpec(v any, path string) panel.Spec {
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
		c.obj(o, path, "panel", "kind")
		return panel.Spec{Kind: panel.NowPlaying}
	}
	jsonx.Fail(path+".kind", `must be "level", "balance", "now-playing" or "blank"`)
	return panel.Spec{}
}

func (c *checker) dial(v any, path string) *Dial {
	if v == nil {
		return nil
	}
	o := c.obj(v, path, "dial", "id", "turn", "directions", "step", "press", "status", "refresh", "panel", "headset")
	d := &Dial{ID: c.id(o.Get("id"), path+".id"), Directions: Directions{Left: "down", Right: "up"}, Step: 1}
	if dv := o.Get("directions"); jsonx.Defined(dv) {
		do := jsonx.Obj(dv, path+".directions", "left", "right")
		d.Directions.Left = jsonx.Str(do.Get("left"), path+".directions.left")
		d.Directions.Right = jsonx.Str(do.Get("right"), path+".directions.right")
	}
	d.Turn = c.action(o.Get("turn"), path+".turn")
	if s := o.Get("step"); jsonx.Defined(s) {
		d.Step = jsonx.Num(s, path+".step", 0, 1000)
	}
	d.Press = c.action(o.Get("press"), path+".press")
	d.Status = c.status(o.Get("status"), path+".status")
	d.Refresh = c.triggers(o.Get("refresh"), path+".refresh")
	d.Panel = c.panelSpec(o.Get("panel"), path+".panel")
	d.Headset = headset(o.Get("headset"), path+".headset", false)
	if d.Headset.Role == HeadsetMix && (d.Panel.Kind != panel.Balance || d.Turn == nil) {
		jsonx.Fail(path+".headset.role", `"mix" needs a balance panel and a turn: tally turns the dial to the position of the wheel`)
	}
	if len(d.Refresh) > 0 && !d.Status.IsSet() {
		jsonx.Fail(path+".refresh", "needs a status to run")
	}
	return d
}

// headset reads a "headset" object. A dial can have the role mic or mix.
//
// TODO(step 8): the headset module's section.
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
