package config

import (
	"slices"
	"strconv"
	"strings"

	"github.com/danielbodart/tally/internal/core"
	"github.com/danielbodart/tally/internal/face"
	"github.com/danielbodart/tally/internal/jsonx"
	"github.com/danielbodart/tally/internal/module"
	"github.com/danielbodart/tally/look/theme"
	"github.com/danielbodart/tally/look/view"
)

// Surface is a surface beside the deck: an entry of the "surfaces" object.
// It has pages, and hard keys that follow the live source.
type Surface struct {
	Name, Kind string
	// Listen is the UDP address of tally for the surface, and Remote the
	// address of the surface.
	Listen, Remote string
	// Radio is the dongle that joins the surface while its cable is out:
	// RadioAuto, or its device node. "" is no radio.
	Radio string
	// Home are the keys of the first page, by their slots.
	Home []string
	// Hard are the hard keys when the live source has no entry in Sources.
	Hard    []HardKey
	Sources []SurfaceSource
	// ProgressPage tells that the page of the work queue does not open by
	// itself.
	ProgressPage bool
	// Update lets tally give the surface the program that belongs to it.
	Update bool
}

// Harmony is the kind of a Harmony remote on its USB cable.
const Harmony = "harmony"

// RadioAuto is the first dongle in a USB port.
const RadioAuto = "auto"

// The addresses of tally and of the remote on that cable.
const (
	DefaultListen = "192.168.2.2:5578"
	DefaultRemote = "192.168.2.1:5578"
)

// surfaceCaps are the kinds of surfaces and their abilities.
var surfaceCaps = map[string]core.Caps{Harmony: {Touch: true, Vibrate: true, Tilt: true}}

// SurfaceSource is what a surface has for one source of the strip.
type SurfaceSource struct {
	ID string
	// Hard are all the hard keys while the source is live: its own, those
	// of its navigation, and those of the surface that it does not change.
	Hard []HardKey
	// Navigation is the navigation of the strip that Hard uses, or nil.
	Navigation *Navigation
	// Groups are the items of the page of the source: its own, then those of
	// the surface. None is no page.
	Groups [][]SurfaceItem
}

// HardKey is what a key beside the screen does.
type HardKey struct {
	Name string
	Code uint16 // the Linux key code
	// Press and Hold are the actions of a short and a long press. nil is
	// none.
	Press, Hold Action
	// Step makes a short press a step of the navigation: "up", "down",
	// "left", "right", "ok" or "back". It takes the place of Press.
	Step string
	// Key makes a short press the press of the key with this slot, or its
	// long press if it has no press. It takes the place of Press.
	Key string
	// Repeat does the press again while the key is down.
	Repeat bool
	// Signal is what the surface sends by itself when tally is not there.
	Signal *view.Signal
}

// SurfaceItem is one item of a page: one of a block (a button or a cycle),
// a key by its slot, or an app.
type SurfaceItem struct {
	Block *Block
	Key   string
	App   string
	Label string // of an app
	Icon  *theme.Icon
}

// surfaces reads the "surfaces" object. The keys and the strip of cfg are
// read already.
func (c *checker) surfaces(v any, path string, cfg *Config) []Surface {
	if !jsonx.Defined(v) {
		return nil
	}
	o, ok := v.(*jsonx.Object)
	if !ok {
		jsonx.Fail(path, `must be an object from a name to a surface, such as {"sofa": {"kind": "harmony"}}`)
	}
	var out []Surface
	for _, name := range o.Keys() {
		if !idRE.MatchString(name) {
			jsonx.Fail(path+"."+name, `must be letters, digits, _, . or -, such as "sofa"`)
		}
		s := c.surface(name, o.Get(name), path+"."+name, cfg)
		for _, other := range out {
			if other.Listen == s.Listen {
				jsonx.Fail(path+"."+name+".listen", `the surface "`+other.Name+`" has the same address: each one needs its own`)
			}
		}
		out = append(out, s)
	}
	return out
}

func (c *checker) surface(name string, v any, path string, cfg *Config) Surface {
	o := jsonx.Obj(v, path, "kind", "listen", "remote", "radio", "home", "hard", "items", "sources", "progress", "update", "note")
	jsonx.Str(orEmpty(o.Get("note")), path+".note")
	s := Surface{Name: name, Kind: jsonx.Str(orEmpty(o.Get("kind")), path+".kind"),
		Listen: address(o.Get("listen"), path+".listen", DefaultListen), Remote: address(o.Get("remote"), path+".remote", DefaultRemote)}
	if r := o.Get("radio"); jsonx.Defined(r) {
		if s.Radio = jsonx.Str(r, path+".radio"); s.Radio != RadioAuto && !strings.HasPrefix(s.Radio, "/") {
			jsonx.Fail(path+".radio", `must be "auto" or the device node of the dongle, such as "/dev/hidraw3"`)
		}
	}
	caps, ok := surfaceCaps[s.Kind]
	if !ok {
		jsonx.Fail(path+".kind", `must be "`+Harmony+`"`)
	}
	if h := o.Get("home"); jsonx.Defined(h) {
		l, ok := h.([]any)
		if !ok {
			jsonx.Fail(path+".home", `must be a list of the ids of keys, such as ["Sky", "PC"]`)
		}
		for i, id := range l {
			s.Home = append(s.Home, c.keyID(id, path+".home["+itoa(i)+"]", cfg))
		}
	} else {
		for i, k := range cfg.Keys {
			if k, ok := k.(*CommandKey); ok && deckOnlyKey(k) == "" {
				s.Home = append(s.Home, cfg.KeySlot(i))
			}
		}
	}
	s.Update = !jsonx.Defined(o.Get("update")) || jsonx.Bool(o.Get("update"), path+".update")
	s.Hard = c.hard(o.Get("hard"), path+".hard", cfg, nil, nil)
	if v := o.Get("progress"); jsonx.Defined(v) {
		switch jsonx.Str(v, path+".progress") {
		case "open":
		case "page":
			s.ProgressPage = true
		default:
			jsonx.Fail(path+".progress", `must be "open" or "page"`)
		}
	}
	var items [][]SurfaceItem
	if v := o.Get("items"); jsonx.Defined(v) {
		items = c.groups(v, path+".items", cfg, caps)
	}
	src := o.Get("sources")
	if !jsonx.Defined(src) {
		return s
	}
	so, ok := src.(*jsonx.Object)
	if !ok {
		jsonx.Fail(path+".sources", `must be an object from a source id of the strip to its hard keys and items, such as {"sky": {"hard": {...}, "items": [...]}}`)
	}
	for _, id := range so.Keys() {
		src := c.surfaceSource(id, so.Get(id), path+".sources."+id, cfg, s.Hard, caps)
		src.Groups = append(src.Groups, items...)
		s.Sources = append(s.Sources, src)
	}
	return s
}

// address reads a UDP address. It must name a host: a remote has no
// password, so tally listens only on the address of the cable.
func address(v any, path, def string) string {
	if !jsonx.Defined(v) {
		return def
	}
	s := jsonx.Str(v, path)
	at := strings.LastIndexByte(s, ':')
	if _, err := strconv.ParseUint(s[at+1:], 10, 16); at < 1 || err != nil {
		jsonx.Fail(path, `must be an address and a port, such as "`+def+`"`)
	}
	return s
}

func (c *checker) surfaceSource(id string, v any, path string, cfg *Config, base []HardKey, caps core.Caps) SurfaceSource {
	var strip *StripSource
	var ids []string
	if cfg.Strip != nil {
		for i := range cfg.Strip.Sources {
			ids = append(ids, cfg.Strip.Sources[i].ID)
			if ids[i] == id {
				strip = &cfg.Strip.Sources[i]
			}
		}
	}
	if strip == nil {
		if ids == nil {
			jsonx.Fail(path, `the config has no "strip": its sources tell which source is live`)
		}
		jsonx.Fail(path, `no source of the strip has this id; known: `+strings.Join(ids, ", "))
	}
	o := jsonx.Obj(v, path, "navigation", "hard", "items", "note")
	jsonx.Str(orEmpty(o.Get("note")), path+".note")
	s := SurfaceSource{ID: id}
	if jsonx.Bool(o.Get("navigation"), path+".navigation") {
		for _, ct := range strip.Controls {
			if ct.Navigation != nil {
				s.Navigation = ct.Navigation
			}
		}
		if s.Navigation == nil {
			jsonx.Fail(path+".navigation", `the source "`+id+`" of the strip has no navigation`)
		}
	}
	s.Hard = c.hard(o.Get("hard"), path+".hard", cfg, base, s.Navigation)
	if iv := o.Get("items"); jsonx.Defined(iv) {
		s.Groups = c.groups(iv, path+".items", cfg, caps)
	}
	return s
}

// hard reads the hard keys of a surface or of a source, over those of base
// and of a navigation.
func (c *checker) hard(v any, path string, cfg *Config, base []HardKey, nav *Navigation) []HardKey {
	keys := slices.Clone(base)
	put := func(k HardKey) {
		if i := slices.IndexFunc(keys, func(b HardKey) bool { return b.Code == k.Code }); i >= 0 {
			keys[i] = k
			return
		}
		keys = append(keys, k)
	}
	code := func(name string) uint16 {
		i := slices.IndexFunc(core.HardKeys, func(k core.HardKey) bool { return k.Name == name })
		if i < 0 {
			return 0
		}
		return core.HardKeys[i].Code
	}
	step := func(name string) (HardKey, bool) {
		if nav == nil || !slices.Contains([]string{"up", "down", "left", "right", "ok", "back"}, name) {
			return HardKey{}, false
		}
		return HardKey{Name: name, Code: code(name), Step: name, Repeat: name != "ok" && name != "back"}, true
	}
	for _, k := range core.HardKeys {
		if s, ok := step(k.Name); ok {
			put(s)
		}
	}
	if !jsonx.Defined(v) {
		return keys
	}
	o, ok := v.(*jsonx.Object)
	if !ok {
		jsonx.Fail(path, `must be an object from the name of a hard key to its use, such as {"play": {"press": {...}}}`)
	}
	for _, name := range o.Keys() {
		p := path + "." + name
		if code(name) == 0 {
			var known []string
			for _, k := range core.HardKeys {
				known = append(known, k.Name)
			}
			jsonx.Fail(p, "no hard key has this name; known: "+strings.Join(known, ", "))
		}
		k := c.hardKey(name, o.Get(name), p, cfg)
		k.Code = code(name)
		if s, ok := step(name); ok && k.Press == nil && k.Key == "" {
			k.Step, k.Repeat = s.Step, s.Repeat
		}
		if k.Repeat && k.Press == nil && k.Step == "" {
			jsonx.Fail(p+".repeat", `needs "press": the action to do again`)
		}
		if k.Repeat && k.Hold != nil {
			jsonx.Fail(p, "a key that repeats cannot have a hold")
		}
		put(k)
	}
	return keys
}

func (c *checker) hardKey(name string, v any, path string, cfg *Config) HardKey {
	o := jsonx.Obj(v, path, "press", "hold", "repeat", "signal", "note")
	jsonx.Str(orEmpty(o.Get("note")), path+".note")
	k := HardKey{Name: name, Hold: c.surfaceAction(o.Get("hold"), path+".hold"),
		Repeat: jsonx.Bool(o.Get("repeat"), path+".repeat")}
	if po, ok := o.Get("press").(*jsonx.Object); ok && po.Has("key") {
		jsonx.Obj(po, path+".press", "key")
		k.Key = c.keyID(po.Get("key"), path+".press.key", cfg)
		if ck := keyOf(cfg, k.Key); ck.Press == nil && ck.LongPress == nil {
			jsonx.Fail(path+".press.key", `the key "`+k.Key+`" has no press and no longPress`)
		}
	} else {
		k.Press = c.surfaceAction(o.Get("press"), path+".press")
	}
	if s := o.Get("signal"); jsonx.Defined(s) {
		k.Signal = c.signal(s, path+".signal", cfg)
	}
	if k.Press == nil && k.Hold == nil && k.Key == "" && k.Signal == nil {
		jsonx.Fail(path, `needs "press", "hold" or "signal"`)
	}
	return k
}

// signal reads {"device": "sky", "code": "home"}: a code of the "ir" section.
func (c *checker) signal(v any, path string, cfg *Config) *view.Signal {
	o := jsonx.Obj(v, path, "device", "code")
	device, code := jsonx.Str(o.Get("device"), path+".device"), jsonx.Str(o.Get("code"), path+".code")
	for _, sec := range c.mods.Sections() {
		if sec.Signal == nil {
			continue
		}
		s, err := sec.Signal(cfg.Sections[sec.Key], device, code)
		if err != nil {
			jsonx.Fail(path, err.Error())
		}
		out := &view.Signal{Frames: s.Frames}
		n, err := strconv.ParseUint(s.Value, 0, 28)
		out.Code = uint32(n)
		switch {
		case err == nil && s.Protocol == "rc6-6-28":
			out.Protocol = "sky"
		case err == nil && s.Protocol == "sirc-12" && n&^0x7F == 1<<16:
			out.Protocol, out.Code = "sony", uint32(n&0x7F)
		default:
			jsonx.Fail(path, "the remote cannot send "+s.Protocol+" "+s.Value+": it sends only rc6-6-28, and sirc-12 for device 1")
		}
		return out
	}
	jsonx.Fail(path, "this tally has no infrared codes")
	return nil
}

// groups reads the items of a page: a list of items, or a list of groups.
func (c *checker) groups(v any, path string, cfg *Config, caps core.Caps) [][]SurfaceItem {
	l, ok := v.([]any)
	if !ok {
		jsonx.Fail(path, `must be a list of items, such as [{"label": "Info", "press": {...}}], or a list of such lists`)
	}
	read := func(l []any, path string) []SurfaceItem {
		var out []SurfaceItem
		for i, it := range l {
			out = append(out, c.surfaceItem(it, path+"["+itoa(i)+"]", cfg, caps))
		}
		return out
	}
	if len(l) == 0 {
		return nil
	}
	if _, nested := l[0].([]any); !nested {
		return [][]SurfaceItem{read(l, path)}
	}
	var out [][]SurfaceItem
	for i, g := range l {
		p := path + "[" + itoa(i) + "]"
		gl, ok := g.([]any)
		if !ok || len(gl) == 0 {
			jsonx.Fail(p, "must be a list of items: each group is one")
		}
		out = append(out, read(gl, p))
	}
	return out
}

func (c *checker) surfaceItem(v any, path string, cfg *Config, caps core.Caps) SurfaceItem {
	o, ok := v.(*jsonx.Object)
	if !ok {
		jsonx.Fail(path, `must be a button or a cycle as on the strip, {"key": id} or {"app": name, "label": text, "icon": name}`)
	}
	switch {
	case o.Has("key"):
		jsonx.Obj(o, path, "key")
		return SurfaceItem{Key: c.keyID(o.Get("key"), path+".key", cfg)}
	case o.Has("app"):
		jsonx.Obj(o, path, "app", "label", "icon", "note")
		jsonx.Str(orEmpty(o.Get("note")), path+".note")
		it := SurfaceItem{App: jsonx.Str(o.Get("app"), path+".app"), Label: jsonx.Str(orEmpty(o.Get("label")), path+".label")}
		var f face.Spec
		icon(o.Get("icon"), path+".icon", &f)
		it.Icon = f.Icon
		if it.Icon == nil && it.Label == "" {
			jsonx.Fail(path, `needs "icon" or "label"`)
		}
		c.checkApp(it.App, path+".app", caps)
		return it
	}
	if o.Has("span") {
		jsonx.Fail(path+".span", "an item of a page has no span: two items are side by side")
	}
	b := c.block(o, path)
	if b.Kind != view.BlockButton && b.Kind != view.BlockCycle {
		jsonx.Fail(path+".kind", `must be "button" or "cycle" on a page`)
	}
	refuseDeckOnly(b.Press, path+".press")
	return SurfaceItem{Block: &b}
}

// checkApp checks that a surface can run an app. In a wiring with no apps
// at all, such as one for another room, any name passes: the engine then
// leaves the item out and logs it.
func (c *checker) checkApp(name, path string, caps core.Caps) {
	apps := c.mods.Apps()
	if len(apps) == 0 {
		return
	}
	i := slices.IndexFunc(apps, func(a module.App) bool { return a.Name == name })
	if i < 0 {
		var known []string
		for _, a := range apps {
			known = append(known, a.Name)
		}
		jsonx.Fail(path, `unknown app "`+name+`"; known: `+strings.Join(known, ", "))
	}
	if !caps.Has(apps[i].Needs) {
		jsonx.Fail(path, `this surface cannot run the app "`+name+`": it has no touchscreen or no motion sensor`)
	}
}

// surfaceAction reads an action that a surface can run.
func (c *checker) surfaceAction(v any, path string) Action {
	a := c.action(v, path)
	refuseDeckOnly(a, path)
	return a
}

// refuseDeckOnly fails an action that changes only what the deck shows.
func refuseDeckOnly(a Action, path string) {
	if n := deckOnly(a); n != "" {
		jsonx.Fail(path, `"`+n+`" acts on the deck: another surface cannot use it`)
	}
}

// deckOnly gives the name of an action in a that acts on the deck, or "":
// each built-in action does, but core.SurfaceFind.
func deckOnly(a Action) string {
	if a != nil {
		for _, n := range a.Names() {
			if core.IsBuiltinAction(n) && n != core.SurfaceFind {
				return n
			}
		}
	}
	return ""
}

func deckOnlyKey(k *CommandKey) string {
	for _, a := range []Action{k.Press, k.LongPress} {
		if n := deckOnly(a); n != "" {
			return n
		}
	}
	return ""
}

// checkFindRefs checks each use of core.SurfaceFind.
func (c *checker) checkFindRefs(cfg *Config) {
	for _, r := range c.findRefs {
		if len(r.Args) != 1 {
			jsonx.Fail(r.path+".args", `needs one argument: the name of a surface, such as ["sofa"]`)
		}
		name := r.Args[0]
		i := slices.IndexFunc(cfg.Surfaces, func(s Surface) bool { return s.Name == name })
		if i < 0 {
			jsonx.Fail(r.path+".args", `no surface has the name "`+name+`"`)
		}
		if !surfaceCaps[cfg.Surfaces[i].Kind].Has(core.Caps{Vibrate: true}) {
			jsonx.Fail(r.path+".args", `the surface "`+name+`" cannot vibrate`)
		}
	}
}

// keyID reads the id of a key that a surface can show.
func (c *checker) keyID(v any, path string, cfg *Config) string {
	id := jsonx.Str(v, path)
	k := keyOf(cfg, id)
	if k == nil {
		jsonx.Fail(path, `no key has the id "`+id+`"`)
	}
	if n := deckOnlyKey(k); n != "" {
		jsonx.Fail(path, `the key "`+id+`" has the action "`+n+`", which acts on the deck: another surface cannot use it`)
	}
	return id
}

// keyOf gives the key with this id, or nil. No key has the empty id.
func keyOf(cfg *Config, id string) *CommandKey {
	for _, k := range cfg.AllKeys() {
		if ck, ok := k.(*CommandKey); ok && id != "" && ck.ID == id {
			return ck
		}
	}
	return nil
}
