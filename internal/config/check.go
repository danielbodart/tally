package config

import (
	"errors"
	"io/fs"
	"os"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/danielbodart/tally/internal/core"
	"github.com/danielbodart/tally/internal/face"
	"github.com/danielbodart/tally/internal/jsonx"
	"github.com/danielbodart/tally/internal/module"
	"github.com/danielbodart/tally/internal/panel"
	"github.com/danielbodart/tally/jsfmt"
	"github.com/danielbodart/tally/look/theme"
	"github.com/danielbodart/tally/look/view"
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
	// keyRefs are the key sources that the config uses, for keyRefs:
	// the id of each key and the path of its first use.
	keyRefs []keyRef
	// findRefs are the uses of core.SurfaceFind.
	findRefs []findRef
}

// findRef is one use of the action core.SurfaceFind.
type findRef struct {
	core.ActionRef
	path string
}

// keyRef is one use of the source "key".
type keyRef struct{ id, path string }

// KeySource is the built-in source of the state of a key:
// {"source": "key", "args": ["<id>"]}. Its state is the name of the
// key's state that the key shows (see module.KeySource), with the
// fields of the state.
const KeySource = "key"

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
var coreFields = []string{"$schema", "version", "brightness", "keyArea", "keys", "dials", "pages", "strip", "theme", "sleep"}

func check(v any, mods *module.Registry) (_ *Config, err error) {
	defer jsonx.Catch(&err)
	c := &checker{mods: mods, ids: map[string]string{}}
	top, ok := v.(*jsonx.Object)
	if !ok {
		jsonx.Fail("config", "must be an object")
	}
	version(top.Get("version"))
	allowed := append([]string(nil), coreFields...)
	if top.Has("surfaces") {
		// The error for a wrong field names "surfaces" only to a config that
		// has it: the golden cases of testdata/config hold that text.
		allowed = append(allowed, "surfaces")
	}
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
	cfg.Pages = c.pages(o.Get("pages"), "config.pages")
	cfg.Strip = c.strip(o.Get("strip"), "config.strip")
	c.pageRefs(cfg)
	env := module.CheckEnv{
		HasKey:    func(id string) bool { return hasCommandKey(cfg, id) },
		HasSource: func(name string) bool { return core.IsBuiltinSource(name) || mods.HasSource(name) },
		HasAction: func(name string) bool { return core.IsBuiltinAction(name) || mods.HasAction(name) },
		KeyStatus: func(id string) (core.SourceRef, bool) { return keyStatus(cfg, id) },
		HasDial:   func(id string) bool { return dialOf(cfg, id) != nil },
		DialAims: func(id string) bool {
			d := dialOf(cfg, id)
			return d != nil && d.Panel.Kind == panel.Balance && d.Turn != nil
		},
		Action: c.actionRef,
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
	// The second phase: what a section names in other sections.
	env.SourceArgs = func(source string) ([]string, bool) {
		for _, s := range sections {
			if s.Args == nil {
				continue
			}
			if args, ok := s.Args(cfg.Sections[s.Key])[source]; ok {
				return args, true
			}
		}
		return nil, false
	}
	for _, s := range sections {
		parsed, ok := cfg.Sections[s.Key]
		if !ok || s.Link == nil {
			continue
		}
		if err := s.Link(parsed, env); err != nil {
			return nil, err
		}
	}
	// After the sections: a hard key names a code of a section.
	cfg.Surfaces = c.surfaces(o.Get("surfaces"), "config.surfaces", cfg)
	cfg.Theme = layout(o.Get("theme"), "config.theme", theme.Defaults())
	cfg.Sleep = c.sleep(o.Get("sleep"), "config.sleep")
	c.checkKeyRefs(cfg)
	c.checkFindRefs(cfg)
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
	if o, ok := v.(*jsonx.Object); ok && o.Has(FirstStatus) {
		return c.first(o, path)
	}
	return Status{SourceRef: c.sourceRef(v, path)}
}

// first reads a First status: {"first": [rule, ...]}. A rule is a status
// with "when": a list of state names. The last rule has no "when".
func (c *checker) first(v *jsonx.Object, path string) Status {
	o := jsonx.Obj(v, path, FirstStatus)
	p := path + "." + FirstStatus
	l, ok := o.Get(FirstStatus).([]any)
	if !ok || len(l) < 2 {
		jsonx.Fail(p, `must be a list of two rules or more, such as [{"source": "a", "when": ["live"]}, {"source": "b"}]`)
	}
	s := Status{SourceRef: core.SourceRef{Name: FirstStatus}}
	for i, item := range l {
		ip := p + "[" + itoa(i) + "]"
		var r StatusRule
		if ro, ok := item.(*jsonx.Object); ok && ro.Has("when") {
			jsonx.Obj(ro, ip, "source", "args", "cmd", "when")
			r.When = jsonx.Argv(ro.Get("when"), ip+".when")
			rest := jsonx.NewObject()
			for _, k := range ro.Keys() {
				if k != "when" {
					rest.Set(k, ro.Get(k))
				}
			}
			item = rest
		}
		r.SourceRef = c.sourceRef(item, ip)
		last := i == len(l)-1
		switch {
		case last && r.When != nil:
			jsonx.Fail(ip+".when", `the last rule has no "when": it gives the state when no rule before it matches`)
		case !last && r.When == nil:
			jsonx.Fail(ip, `needs "when": the state names that match; only the last rule has no "when"`)
		}
		s.First = append(s.First, r)
		s.Args = append(s.Args, r.Key()+"\x01"+strings.Join(r.When, "\x01"))
	}
	return s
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
			if name == KeySource {
				return c.keySource(o.Get("args"), path)
			}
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

// keySource reads the args of the source "key": the id of one key. The
// key is checked at the end (see checkKeyRefs), when all ids are known.
func (c *checker) keySource(args any, path string) core.SourceRef {
	var l []string
	if jsonx.Defined(args) {
		l = jsonx.Argv(args, path+".args")
	}
	if len(l) != 1 {
		jsonx.Fail(path+".args", `the source "key" needs one argument: the id of a key, such as ["Sky"]`)
	}
	c.keyRefs = append(c.keyRefs, keyRef{id: l[0], path: path + ".args"})
	return module.KeySource(l[0])
}

// checkKeyRefs checks each use of the source "key": a key has the id,
// and its own status uses no key source. So no key shows a state that
// comes back to it.
func (c *checker) checkKeyRefs(cfg *Config) {
	for _, r := range c.keyRefs {
		var key *CommandKey
		for _, k := range cfg.AllKeys() {
			if ck, ok := k.(*CommandKey); ok && ck.ID == r.id {
				key = ck
			}
		}
		if key == nil {
			jsonx.Fail(r.path, `no key has the id "`+r.id+`"`)
		}
		if !key.Status.IsSet() {
			jsonx.Fail(r.path, `the key "`+r.id+`" has no status: it has no state to show`)
		}
		if usesKeySource(key.Status) {
			jsonx.Fail(r.path, `the key "`+r.id+`" shows the state of another key: use the source of that key`)
		}
	}
}

// usesKeySource tells if a status reads the state of a key.
func usesKeySource(s Status) bool {
	if strings.HasPrefix(s.Name, module.KeySourcePrefix) {
		return true
	}
	for _, r := range s.First {
		if strings.HasPrefix(r.Name, module.KeySourcePrefix) {
			return true
		}
	}
	return false
}

func (c *checker) hasSource(name string) bool {
	return name == core.ExecSource || core.IsBuiltinSource(name) || c.mods.HasSource(name)
}

func (c *checker) hasAction(name string) bool {
	return name == core.ExecAction || core.IsBuiltinAction(name) || c.mods.HasAction(name)
}

// actionForms are the forms of an action, for its error.
const actionForms = `must be a command (a list of strings), {"action": name, "args": [...]}, {"all": [...]}, {"then": [...]}, {"wait": {...}} or {"if": {...}, "then": action, "else": action}`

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
			case core.All, core.Then, core.WaitFor, core.If:
				jsonx.Fail(path+".action", `"`+name+`" is a composite action: use {"`+name+`": ...}`)
			}
			var args []string
			if a := o.Get("args"); jsonx.Defined(a) {
				args = jsonx.Argv(a, path+".args")
			}
			if !c.hasAction(name) {
				jsonx.Fail(path+".action", `unknown action "`+name+`"; no module of this tally gives it`)
			}
			ref := core.ActionRef{Name: name, Args: args}
			if name == core.SurfaceFind {
				c.findRefs = append(c.findRefs, findRef{ref, path})
			}
			return ref
		case v.Has(core.If):
			o := jsonx.Obj(v, path, core.If, "then", "else")
			if !o.Has("then") {
				jsonx.Fail(path, `needs "then": the action to run if the test holds`)
			}
			ref := core.ActionRef{Name: core.If, Test: c.test(o.Get(core.If), path+"."+core.If),
				Steps: []core.ActionRef{c.actionRef(o.Get("then"), path+".then")}}
			if e := o.Get("else"); jsonx.Defined(e) {
				ref.Steps = append(ref.Steps, c.actionRef(e, path+".else"))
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
		case v.Has("task"):
			return c.task(v, path)
		case v.Has("each"):
			return c.each(v, path)
		case v.Has(core.WaitFor):
			o := jsonx.Obj(v, path, core.WaitFor)
			return core.ActionRef{Name: core.WaitFor, Wait: c.wait(o.Get(core.WaitFor), path+"."+core.WaitFor)}
		}
	}
	jsonx.Fail(path, actionForms)
	return core.ActionRef{}
}

// test reads the test of an if: {"source": status, "state": name} or
// {"source": status, "not": name}. A name can also be a list of names.
func (c *checker) test(v any, path string) core.Test {
	o := jsonx.Obj(v, path, "source", "state", "not")
	if !o.Has("source") || o.Has("state") == o.Has("not") {
		jsonx.Fail(path, `needs "source", and "state" or "not"`)
	}
	t := core.Test{Source: c.namedSource(o.Get("source"), path+".source")}
	key := "state"
	if o.Has("not") {
		key, t.Not = "not", true
	}
	p := path + "." + key
	switch s := o.Get(key).(type) {
	case string:
		t.States = []string{s}
	case []any:
		t.States = jsonx.Argv(s, p)
	}
	if len(t.States) == 0 {
		jsonx.Fail(p, "must be a state name or a non-empty list of state names")
	}
	return t
}

// wait reads the condition of a wait step: {"source": status, "state":
// name, "timeout": "30s"} or {"delay": "2s"}.
func (c *checker) wait(v any, path string) core.Wait {
	o, ok := v.(*jsonx.Object)
	if ok && o.Has("delay") {
		o = jsonx.Obj(o, path, "delay")
		return core.Wait{Delay: duration(o.Get("delay"), path+".delay")}
	}
	o = jsonx.Obj(v, path, "source", "state", "timeout", "every", "reason")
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
	if r := o.Get("reason"); jsonx.Defined(r) {
		if w.Timeout == 0 {
			jsonx.Fail(path+".reason", `needs "timeout": the reason tells why the wait fails at its timeout`)
		}
		w.Reason = jsonx.Str(r, path+".reason")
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
	if name == KeySource {
		c.keySource(nil, path)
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
		if strings.HasPrefix(name, "file://") {
			i, err := fileIcon(name)
			if err != nil {
				jsonx.Fail(path, "icon file: "+err.Error())
			}
			f.Icon = i
			return
		}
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

var faceFields = []string{"icon", "label", "sub", "tone", "accent", "iconColor"}

// stateFields are the fields of a state: a face, and blink.
var stateFields = []string{"icon", "label", "sub", "tone", "accent", "iconColor", "blink"}

func faceSpec(o *jsonx.Object, path string) face.Spec {
	var f face.Spec
	icon(o.Get("icon"), path+".icon", &f)
	f.Label = template(o.Get("label"), path+".label")
	f.Sub = template(o.Get("sub"), path+".sub")
	if t := o.Get("tone"); jsonx.Defined(t) {
		s := jsonx.Str(t, path+".tone")
		if s == "pending" {
			jsonx.Fail(path+".tone", `the tone "pending" moved; use "`+theme.RunningTone+`"`)
		}
		if _, ok := theme.ToneOf(s); !ok {
			jsonx.Fail(path+".tone", `unknown tone "`+s+`"; known: `+strings.Join(theme.ToneNames(), ", "))
		}
		f.Tone = s
	}
	f.Accent = strings.ToUpper(colour(o.Get("accent"), path+".accent"))
	f.IconColor = strings.ToUpper(colour(o.Get("iconColor"), path+".iconColor"))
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
var genericKeyFields = withFace("id", "title", "press", "longPress", "doubleTap", "status", "states", "refresh", "image", "imageOverlay")

func (c *checker) key(v any, path string) Key {
	if v == nil {
		return nil
	}
	o, ok := v.(*jsonx.Object)
	if !ok {
		jsonx.Fail(path, "must be an object or null")
	}
	// The kinds of keys went in schema v2: an old kind tells where it
	// moved, and any other kind is an unknown field.
	if kind := o.Get("kind"); jsonx.Defined(kind) {
		if name, ok := kind.(string); ok {
			c.moved("kind."+name, path+".kind")
		}
		jsonx.Fail(path+".kind", "unknown field; expected one of "+strings.Join(genericKeyFields, ", "))
	}
	o = c.obj(o, path, "key", genericKeyFields...)
	k := &CommandKey{ID: c.id(o.Get("id"), path+".id"), Press: c.action(o.Get("press"), path+".press")}
	k.Title = jsonx.Str(orEmpty(o.Get("title")), path+".title")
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
	if !k.Status.IsSet() && slices.ContainsFunc(k.States, func(s face.State) bool {
		return s.Name != face.RunningState && s.Name != FailedState
	}) {
		// The states of a press, "running" and "failed", need no status.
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

// gestures reads the "longPress" and "doubleTap" actions of a key.
func (c *checker) gestures(o *jsonx.Object, path string) Gestures {
	return Gestures{
		LongPress: c.action(o.Get("longPress"), path+".longPress"),
		DoubleTap: c.action(o.Get("doubleTap"), path+".doubleTap"),
	}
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
	case "text":
		jsonx.Obj(o, path, "kind", "label", "text", "hint")
		p := panel.Spec{Kind: panel.Text, Label: jsonx.Str(orEmpty(o.Get("label")), path+".label")}
		p.Text = jsonx.Str(orEmpty(o.Get("text")), path+".text")
		p.Hint = jsonx.Str(orEmpty(o.Get("hint")), path+".hint")
		return p
	}
	jsonx.Fail(path+".kind", `must be "level", "balance", "now-playing", "text" or "blank"`)
	return panel.Spec{}
}

func (c *checker) dial(v any, path string) *Dial {
	if v == nil {
		return nil
	}
	o := c.obj(v, path, "dial", "id", "turn", "directions", "step", "press", "status", "refresh", "panel", "list", "big")
	if o.Has("list") {
		for _, f := range []string{"turn", "directions", "step", "press", "status", "panel"} {
			if o.Has(f) {
				jsonx.Fail(path+"."+f, `cannot be set with "list": a list dial turns its cursor, selects on a press and draws a list panel`)
			}
		}
	}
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
	if lv := o.Get("list"); jsonx.Defined(lv) {
		d.List, d.Status, d.Panel = c.list(lv, path+".list")
	}
	if bv := o.Get("big"); jsonx.Defined(bv) {
		d.Big = big(bv, path+".big")
		if d.Panel.Kind != panel.Level && d.Panel.Kind != panel.List {
			jsonx.Fail(path+".big", `needs a "level" panel or a "list": the big view shows a level or a row of items`)
		}
	}
	if len(d.Refresh) > 0 && !d.Status.IsSet() {
		jsonx.Fail(path+".refresh", "needs a status to run")
	}
	return d
}

// list reads the "list" of a list dial: {"source": status, "label":
// caption, "item", "value" and "current": field names, "select":
// action}. It gives the list, the source as the dial's status, and the
// list panel.
func (c *checker) list(v any, path string) (*List, Status, panel.Spec) {
	o := jsonx.Obj(v, path, "source", "label", "item", "value", "current", "select", "live", "items")
	if !o.Has("source") || !o.Has("select") {
		jsonx.Fail(path, `needs "source" and "select": the source of the items, and the action of a press, such as {"action": "denon.input", "args": ["{value}"]}`)
	}
	src := Status{SourceRef: c.namedSource(o.Get("source"), path+".source")}
	p := panel.Spec{Kind: panel.List, Label: jsonx.Str(orEmpty(o.Get("label")), path+".label"), List: panel.DefaultList}
	for _, f := range []struct {
		name string
		dst  *string
	}{{"item", &p.List.ItemField}, {"value", &p.List.ValueField}, {"current", &p.List.CurrentField}} {
		if fv := o.Get(f.name); jsonx.Defined(fv) {
			*f.dst = jsonx.Str(fv, path+"."+f.name)
			if *f.dst == "" {
				jsonx.Fail(path+"."+f.name, "must be the name of a field of the source, such as \"label\"")
			}
		}
	}
	l := &List{Select: c.actionRef(o.Get("select"), path+".select")}
	if iv := o.Get("items"); jsonx.Defined(iv) {
		for _, f := range []string{"item", "value"} {
			if o.Has(f) {
				jsonx.Fail(path+"."+f, `cannot be set with "items": the items give the text and the value`)
			}
		}
		il, ok := iv.([]any)
		if !ok || len(il) == 0 {
			jsonx.Fail(path+".items", `must be a list of items, such as [{"value": "BD", "label": "Blu-ray"}]`)
		}
		for i, it := range il {
			ip := path + ".items[" + itoa(i) + "]"
			io := jsonx.Obj(it, ip, "value", "label")
			item := ListItem{Value: jsonx.Str(io.Get("value"), ip+".value")}
			item.Label = item.Value
			if lb := jsonx.OptStr(io.Get("label"), ip+".label"); lb != nil {
				item.Label = *lb
			}
			l.Items = append(l.Items, item)
		}
		l.Current = jsonx.Str(orEmpty(o.Get("current")), path+".current")
		p.List = panel.DefaultList
	}
	if lv := o.Get("live"); jsonx.Defined(lv) {
		lo, ok := lv.(*jsonx.Object)
		if !ok || lo.Len() == 0 {
			jsonx.Fail(path+".live", `must be an object from the value of an item to a status, such as {"BD": {"source": "key", "args": ["Blu-ray"]}}`)
		}
		for _, value := range lo.Keys() {
			l.Live = append(l.Live, LiveItem{Value: value, Status: c.status(lo.Get(value), path+".live."+value)})
		}
	}
	return l, src, p
}

// big reads the big view of a dial: {"holdMs": ..., "detail": ...,
// "hint": ..., "icon": ...}.
func big(v any, path string) *Big {
	o := jsonx.Obj(v, path, "holdMs", "detail", "hint", "icon")
	b := &Big{Detail: jsonx.Str(orEmpty(o.Get("detail")), path+".detail"),
		Hint: jsonx.Str(orEmpty(o.Get("hint")), path+".hint")}
	if h := o.Get("holdMs"); jsonx.Defined(h) {
		b.Hold = millis(h, path+".holdMs", 500, 60000)
	}
	var f face.Spec
	icon(o.Get("icon"), path+".icon", &f)
	b.Icon = f.Icon
	return b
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

// keyStatus gives the status of the plain key with this id, if it has
// one. No key has the empty id: a key with no id has no slot by id.
func keyStatus(cfg *Config, id string) (core.SourceRef, bool) {
	if id == "" {
		return core.SourceRef{}, false
	}
	for _, k := range cfg.AllKeys() {
		if ck, ok := k.(*CommandKey); ok && ck.ID == id && ck.Status.IsSet() && ck.Status.First == nil {
			return ck.Status.SourceRef, true
		}
	}
	return core.SourceRef{}, false
}

// dialOf gives the dial with this id, or nil. No dial has the empty id.
func dialOf(cfg *Config, id string) *Dial {
	if id == "" {
		return nil
	}
	for _, d := range cfg.AllDials() {
		if d != nil && d.ID == id {
			return d
		}
	}
	return nil
}

// hasCommandKey tells if a plain key has this id.
func hasCommandKey(cfg *Config, id string) bool { return keyOf(cfg, id) != nil }
