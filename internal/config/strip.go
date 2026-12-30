package config

import (
	"strings"

	"github.com/danielbodart/tally/internal/face"
	"github.com/danielbodart/tally/internal/jsonx"
	"github.com/danielbodart/tally/look/theme"
	"github.com/danielbodart/tally/look/view"
)

// The controls of the touch strip: the "strip" object. The strip then
// shows blocks on a grid of 8 units of 100 px in place of the four
// panels of the dials. Each source (a "when" on a state, as for pages)
// has a list of controls, and each controls is a list of blocks.

// Strip is the "strip" object.
type Strip struct {
	// Change is how the strip goes to other controls: ChangeSlide or
	// ChangeNone.
	Change string
	// Sources in the order of the file: the first whose When holds
	// shows. A source with no When always holds.
	Sources []StripSource
	// QuickAccess puts the controls "Quick access" one step before the
	// first controls of each source: only the controls block, so each
	// other dial shows its small panel.
	QuickAccess bool
}

// The changes of the strip.
const (
	ChangeSlide = "slide"
	ChangeNone  = "none"
)

// StripSource is the controls of one source.
type StripSource struct {
	ID string
	// Label names the source on a controls block. "" is the id.
	Label    string
	When     When
	Controls []Controls
	// First is the controls that show first: 1 after "Quick access",
	// else 0.
	First int
}

// Controls is one set of blocks, such as "Transport".
type Controls struct {
	Name string
	// Kind is ControlsBlocks or ControlsNavigation.
	Kind   ControlsKind
	Blocks []Block
	// Navigation is the navigation of ControlsNavigation.
	Navigation *Navigation
}

// QuickAccessName is the name of the controls that QuickAccess adds.
const QuickAccessName = "Quick access"

// Uses tells if a block of the controls is over the dial i (0 to 3): over
// one of its 2 units. A dial with no block over it shows its small panel.
func (c *Controls) Uses(i int) bool {
	for _, b := range c.Blocks {
		if b.Start < 2*i+2 && b.Start+b.Span > 2*i {
			return true
		}
	}
	return false
}

// ControlsKind tells what controls show.
type ControlsKind int

const (
	// ControlsBlocks shows blocks.
	ControlsBlocks ControlsKind = iota
	// ControlsNavigation gives dials 3 and 4 to the navigation of a
	// device: dial 3 turns up and down and pushes OK, dial 4 turns left
	// and right and pushes Back.
	ControlsNavigation
)

// The dial of each axis of the navigation: dial 3 and dial 4.
const (
	NavUpDown    = 2
	NavLeftRight = 3
)

// Navigation is the navigation of a device on two dials.
type Navigation struct {
	Up, Down, Left, Right, OK, Back Action
	// Rate is the most steps a second that go to the device. Faster
	// steps wait; the steps that wait drop when the dial stops.
	Rate float64
}

// DefaultNavRate is the Rate of a navigation that gives none: the step
// rate of the device is not measured yet.
const DefaultNavRate = 4.0

// BlockKind tells what a block is.
type BlockKind = view.BlockKind

// Block is one block of the controls.
type Block struct {
	Kind BlockKind
	// Start is the first unit (0 to 7), Span the number of units: 1, 2,
	// 4 or 6.
	Start, Span int
	// Icon is the icon of a button; Icon2 the second icon of a dial
	// zone of a navigation.
	Icon, Icon2 *theme.Icon
	// Label is the text of a button, or the caption of a cycle or a
	// choice.
	Label string
	// Press is the action of a button, or of a cycle or a choice with
	// the var {value}.
	Press Action
	// Status gives the value now of a cycle or a choice: its state name.
	Status Status
	// Values are the values of a cycle or the parts of a choice.
	Values []Choice
	// Caption and Text are the lines of a text block.
	Caption, Text string
	// Items are the lines of a status block.
	Items []StatusItem
}

// Choice is one value of a cycle or one part of a choice.
type Choice struct {
	Value, Label string
	// Color is a swatch, or "".
	Color string
}

// StatusItem is one line of a status block: the label, then the sub of
// the state that its status selects. The tone of that state colours the
// dot.
type StatusItem struct {
	Label  string
	Status Status
	States face.States
}

// The kinds of a block, by name.
var blockKinds = []struct {
	name string
	kind BlockKind
}{
	{"controls", view.BlockControls}, {"button", view.BlockButton}, {"cycle", view.BlockCycle},
	{"choice", view.BlockChoice}, {"text", view.BlockText}, {"status", view.BlockStatus},
}

// strip reads the "strip" object.
func (c *checker) strip(v any, path string) *Strip {
	if !jsonx.Defined(v) {
		return nil
	}
	o := jsonx.Obj(v, path, "change", "sources", "quickAccess")
	s := &Strip{Change: ChangeSlide, QuickAccess: jsonx.Bool(o.Get("quickAccess"), path+".quickAccess")}
	if ch := o.Get("change"); jsonx.Defined(ch) {
		s.Change = jsonx.Str(ch, path+".change")
		if s.Change != ChangeSlide && s.Change != ChangeNone {
			jsonx.Fail(path+".change", `must be "slide" or "none"`)
		}
	}
	so, ok := o.Get("sources").(*jsonx.Object)
	if !ok || so.Len() == 0 {
		jsonx.Fail(path+".sources", `must be an object from a source id to its controls, such as {"bluray": {"when": {...}, "controls": [...]}}`)
	}
	for _, id := range so.Keys() {
		p := path + ".sources." + id
		if !idRE.MatchString(id) {
			jsonx.Fail(p, `must be letters, digits, _, . or -, such as "bluray"`)
		}
		src := StripSource{ID: id, Label: id}
		po := jsonx.Obj(so.Get(id), p, "label", "when", "controls")
		if l := jsonx.OptStr(po.Get("label"), p+".label"); l != nil {
			src.Label = *l
		}
		if w := po.Get("when"); jsonx.Defined(w) {
			src.When = c.when(w, p+".when")
		}
		l, ok := po.Get("controls").([]any)
		if !ok || len(l) == 0 {
			jsonx.Fail(p+".controls", `must be a list of controls, such as [{"name": "Transport", "blocks": [...]}]`)
		}
		if s.QuickAccess {
			src.Controls = append(src.Controls, Controls{Name: QuickAccessName, Blocks: []Block{{Kind: view.BlockControls, Span: 2}}})
			src.First = 1
		}
		for i, cv := range l {
			src.Controls = append(src.Controls, c.controls(cv, p+".controls["+itoa(i)+"]"))
		}
		s.Sources = append(s.Sources, src)
	}
	return s
}

// when reads {"source": ..., "state": ...}.
func (c *checker) when(v any, path string) When {
	wo := jsonx.Obj(v, path, "source", "state")
	if !wo.Has("source") || !wo.Has("state") {
		jsonx.Fail(path, `needs "source" and "state": it holds while that source has that state, such as {"source": "denon.input", "state": "SAT/CBL"}`)
	}
	return When{Source: c.namedSource(wo.Get("source"), path+".source"), State: jsonx.Str(wo.Get("state"), path+".state")}
}

// controls reads one controls: {"name": ..., "blocks": [...]}. The
// blocks fill the grid from the left. A block of 2 units or more starts
// at the edge of a dial (unit 0, 2, 4 or 6), and all blocks fit in the 8
// units.
func (c *checker) controls(v any, path string) Controls {
	o := jsonx.Obj(v, path, "name", "blocks", "navigation", "note")
	out := Controls{Name: jsonx.Str(orEmpty(o.Get("name")), path+".name")}
	jsonx.Str(orEmpty(o.Get("note")), path+".note")
	if d := o.Get("navigation"); jsonx.Defined(d) {
		if o.Has("blocks") {
			jsonx.Fail(path+".navigation", `a navigation has no "blocks": the strip shows the two dials`)
		}
		// Each zone shows the direction of a turn to the left first: a
		// turn to the right steps up, as it turns a level up.
		out.Kind, out.Navigation = ControlsNavigation, c.navigation(d, path+".navigation")
		out.Blocks = []Block{{Kind: view.BlockControls, Start: 0, Span: 2},
			{Kind: view.BlockDial, Start: 2 * NavUpDown, Span: 2, Icon: BuiltinIcon("down"), Icon2: BuiltinIcon("up"), Label: "down · up", Caption: "push OK"},
			{Kind: view.BlockDial, Start: 2 * NavLeftRight, Span: 2, Icon: BuiltinIcon("left"), Icon2: BuiltinIcon("right"), Label: "left · right", Caption: "push Back"}}
		return out
	}
	l, ok := o.Get("blocks").([]any)
	if !ok || len(l) == 0 {
		jsonx.Fail(path+".blocks", `must be a list of blocks, such as [{"kind": "controls", "span": 2}]`)
	}
	at := 0
	for i, bv := range l {
		p := path + ".blocks[" + itoa(i) + "]"
		b := c.block(bv, p)
		if b.Span > 1 && at%2 != 0 {
			jsonx.Fail(p+".span", "a block of "+itoa(b.Span)+" units must start at the edge of a dial (unit 1, 3, 5 or 7); this one starts at unit "+itoa(at+1)+": add a block of 1 unit before it")
		}
		if at+b.Span > view.Units {
			jsonx.Fail(p+".span", "the blocks need "+itoa(at+b.Span)+" units; the strip has "+itoa(view.Units))
		}
		b.Start = at
		at += b.Span
		out.Blocks = append(out.Blocks, b)
	}
	return out
}

// navigation reads {"up": ..., "down": ..., "left": ..., "right": ...,
// "ok": ..., "back": ..., "rate": 4}.
func (c *checker) navigation(v any, path string) *Navigation {
	o := jsonx.Obj(v, path, "up", "down", "left", "right", "ok", "back", "rate", "note")
	jsonx.Str(orEmpty(o.Get("note")), path+".note")
	d := &Navigation{Rate: DefaultNavRate}
	for _, f := range []struct {
		name string
		to   *Action
	}{{"up", &d.Up}, {"down", &d.Down}, {"left", &d.Left}, {"right", &d.Right}, {"ok", &d.OK}, {"back", &d.Back}} {
		*f.to = c.action(o.Get(f.name), path+"."+f.name)
		if *f.to == nil {
			jsonx.Fail(path, `needs "`+f.name+`": the action of that step`)
		}
	}
	if r := o.Get("rate"); jsonx.Defined(r) {
		d.Rate = jsonx.Num(r, path+".rate", 0.5, 50)
	}
	return d
}

func (c *checker) block(v any, path string) Block {
	o, ok := v.(*jsonx.Object)
	if !ok {
		jsonx.Fail(path, "must be an object")
	}
	b := Block{Kind: view.BlockButton, Span: 1}
	if k := o.Get("kind"); jsonx.Defined(k) {
		name := jsonx.Str(k, path+".kind")
		b.Kind = view.BlockNone
		var names []string
		for _, bk := range blockKinds {
			names = append(names, `"`+bk.name+`"`)
			if bk.name == name {
				b.Kind = bk.kind
			}
		}
		if b.Kind == view.BlockNone {
			jsonx.Fail(path+".kind", "must be "+strings.Join(names, ", "))
		}
	}
	fields := []string{"kind", "span", "note"}
	switch b.Kind {
	case view.BlockButton:
		fields = append(fields, "icon", "label", "press")
	case view.BlockCycle:
		fields = append(fields, "label", "status", "values", "press")
	case view.BlockChoice:
		fields = append(fields, "label", "status", "values", "press")
	case view.BlockText:
		fields = append(fields, "caption", "text")
	case view.BlockStatus:
		fields = append(fields, "items")
	}
	o = jsonx.Obj(o, path, fields...)
	jsonx.Str(orEmpty(o.Get("note")), path+".note")
	if s := o.Get("span"); jsonx.Defined(s) {
		b.Span = integer(s, path+".span", 1, view.Units)
		if b.Span != 1 && b.Span != 2 && b.Span != 4 && b.Span != 6 {
			jsonx.Fail(path+".span", "must be 1, 2, 4 or 6 units")
		}
	}
	var f face.Spec
	icon(o.Get("icon"), path+".icon", &f)
	b.Icon = f.Icon
	b.Label = jsonx.Str(orEmpty(o.Get("label")), path+".label")
	b.Caption = jsonx.Str(orEmpty(o.Get("caption")), path+".caption")
	b.Text = jsonx.Str(orEmpty(o.Get("text")), path+".text")
	b.Press = c.action(o.Get("press"), path+".press")
	b.Status = c.status(o.Get("status"), path+".status")
	switch b.Kind {
	case view.BlockButton:
		if b.Press == nil {
			jsonx.Fail(path, `needs "press": the action of a tap`)
		}
		if b.Icon == nil && b.Label == "" {
			jsonx.Fail(path, `needs "icon" or "label"`)
		}
	case view.BlockCycle, view.BlockChoice:
		if b.Press == nil {
			jsonx.Fail(path, `needs "press": the action of a tap, with {value}, such as {"action": "denon.raw", "args": ["MS{value}"]}`)
		}
		if b.Kind == view.BlockCycle && !b.Status.IsSet() {
			jsonx.Fail(path, `needs "status": the source of the value now`)
		}
		b.Values = choices(o.Get("values"), path+".values")
	case view.BlockStatus:
		l, ok := o.Get("items").([]any)
		if !ok || len(l) == 0 || len(l) > view.MaxParts {
			jsonx.Fail(path+".items", `must be a list of 1 to 6 items, such as [{"label": "Denon", "status": {"source": "denon.power"}, "states": {...}}]`)
		}
		for i, iv := range l {
			p := path + ".items[" + itoa(i) + "]"
			io := jsonx.Obj(iv, p, "label", "status", "states")
			it := StatusItem{Label: jsonx.Str(io.Get("label"), p+".label"), Status: c.status(io.Get("status"), p+".status"),
				States: states(io.Get("states"), p+".states")}
			if !it.Status.IsSet() {
				jsonx.Fail(p, `needs "status"`)
			}
			b.Items = append(b.Items, it)
		}
	}
	return b
}

// choices reads the values of a cycle or a choice: 2 to 6 of a string
// or {"value": ..., "label": ..., "color": ...}.
func choices(v any, path string) []Choice {
	l, ok := v.([]any)
	if !ok || len(l) < 2 || len(l) > view.MaxParts {
		jsonx.Fail(path, `must be a list of 2 to 6 values, such as ["MOVIE", "MUSIC", "STEREO"]`)
	}
	out := make([]Choice, len(l))
	for i, cv := range l {
		p := path + "[" + itoa(i) + "]"
		if s, ok := cv.(string); ok {
			out[i] = Choice{Value: s, Label: s}
			continue
		}
		o := jsonx.Obj(cv, p, "value", "label", "color")
		out[i].Value = jsonx.Str(o.Get("value"), p+".value")
		out[i].Label = out[i].Value
		if l := jsonx.OptStr(o.Get("label"), p+".label"); l != nil {
			out[i].Label = *l
		}
		out[i].Color = colour(o.Get("color"), p+".color")
	}
	return out
}

// stripActions calls f with each action of the strip and its path.
func (s *Strip) actions(f func(a Action, path string)) {
	if s == nil {
		return
	}
	for _, src := range s.Sources {
		for i, ct := range src.Controls {
			for j, b := range ct.Blocks {
				f(b.Press, "config.strip.sources."+src.ID+".controls["+itoa(i)+"].blocks["+itoa(j)+"].press")
			}
			if d := ct.Navigation; d != nil {
				for _, a := range []Action{d.Up, d.Down, d.Left, d.Right, d.OK, d.Back} {
					f(a, "config.strip.sources."+src.ID+".controls["+itoa(i)+"].navigation")
				}
			}
		}
	}
}
