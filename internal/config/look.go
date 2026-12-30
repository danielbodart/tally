package config

import (
	"bytes"
	"encoding/json"
	"strconv"
	"strings"

	"github.com/danielbodart/tally/internal/jsonx"
	"github.com/danielbodart/tally/jsfmt"
	"github.com/danielbodart/tally/look/theme"
	"github.com/danielbodart/tally/look/view"
)

// Look is the part of a config that the configuration mode changes: the
// brightness, the key area and the theme.
type Look struct {
	Brightness float64
	KeyArea    view.KeyArea
	Theme      theme.Layout
}

// Look gives the look of the config.
func (c *Config) Look() Look {
	return Look{Brightness: c.Brightness, KeyArea: c.KeyArea, Theme: c.Theme}
}

// WithLook gives a copy of the config with another look.
func (c *Config) WithLook(l Look) *Config {
	out := *c
	out.Brightness, out.KeyArea, out.Theme = l.Brightness, l.KeyArea, l.Theme
	return &out
}

// ParseOverrides reads the overrides that the configuration mode saved
// on top of base. The JSON has the shape of the config, with only the
// fields "brightness", "keyArea" and "theme". The same checks as in the
// config apply. A keyArea replaces the base key area as a whole. Errors
// have the path "overrides".
func ParseOverrides(data []byte, base Look) (_ Look, err error) {
	v, err := jsonx.Parse(jsfmt.DecodeText(data))
	if err != nil {
		return Look{}, &Error{Path: "overrides", Message: "not JSON: " + err.Error()}
	}
	defer jsonx.Catch(&err)
	o := jsonx.Obj(v, "overrides", "brightness", "keyArea", "theme")
	l := base
	if b := o.Get("brightness"); jsonx.Defined(b) {
		l.Brightness = jsonx.Num(b, "overrides.brightness", 0, 100)
	}
	if a := o.Get("keyArea"); jsonx.Defined(a) {
		l.KeyArea = keyArea(a, "overrides.keyArea")
	}
	l.Theme = layout(o.Get("theme"), "overrides.theme", base.Theme)
	// The overrides can be good alone and still not fit with a base that
	// changed since they were saved.
	if err := CheckLayout(l.Theme); err != nil {
		e := err.(*Error)
		e.Path = "overrides." + e.Path
		return Look{}, e
	}
	return l, nil
}

// OverridesJSON gives the values of l that differ from base as JSON in
// the shape of the config, indented, with a newline at the end. A theme
// value is written in its long form; a colour as "#RRGGBB"; the preset
// by its name. The key area is written as a whole
// when any part of it differs. With no difference it gives "{}\n".
func OverridesJSON(base, l Look) []byte {
	var b strings.Builder
	b.WriteString("{")
	first := true
	field := func(name, value string) {
		if !first {
			b.WriteString(",")
		}
		first = false
		b.WriteString(`"` + name + `":` + value)
	}
	if l.Brightness != base.Brightness {
		field("brightness", jsfmt.String(l.Brightness))
	}
	if l.KeyArea != base.KeyArea {
		a := l.KeyArea
		field("keyArea", `{"inset":`+itoa(a.Inset)+`,"offset":{"x":`+itoa(a.X)+`,"y":`+itoa(a.Y)+`}}`)
	}
	// A reload reads the saved values on top of base, with the saved
	// preset. So a colour or a live style is saved when it differs from
	// that of base under the preset of l.
	reload := base.Theme
	reload.Colors.Preset = l.Theme.Colors.Preset
	object := func(fields []ThemeField, extra ...string) string {
		var parts []string
		for _, f := range fields {
			if v := f.Get(&l.Theme); v != f.Get(&base.Theme) {
				parts = append(parts, `"`+f.Name+`":`+jsfmt.String(v))
			}
		}
		parts = append(parts, extra...)
		if len(parts) == 0 {
			return ""
		}
		return "{" + strings.Join(parts, ",") + "}"
	}
	var th []string
	if p := l.Theme.Colors.Preset; p != base.Theme.Colors.Preset {
		if p == "" {
			p = theme.PresetNames()[0]
		}
		th = append(th, `"preset":"`+p+`"`)
	}
	var style []string
	if s := l.Theme.LiveStyle(); s != reload.LiveStyle() {
		style = append(style, `"liveStyle":"`+s+`"`)
	}
	if s := l.Theme.OnStyle(); s != reload.OnStyle() {
		style = append(style, `"onStyle":"`+s+`"`)
	}
	if d := l.Theme.Key.LiveDot; d != base.Theme.Key.LiveDot {
		style = append(style, `"liveDot":`+strconv.FormatBool(d))
	}
	if k := object(keyFields, style...); k != "" {
		th = append(th, `"key":`+k)
	}
	var now []string
	if n := object(nowFields); n != "" {
		now = append(now, `"nowPlaying":`+n)
	}
	if p := object(panelFields, now...); p != "" {
		th = append(th, `"panel":`+p)
	}
	if bl := object(blinkFields); bl != "" {
		th = append(th, `"blink":`+bl)
	}
	if g := object(gestureFields); g != "" {
		th = append(th, `"gestures":`+g)
	}
	if li := object(listFields); li != "" {
		th = append(th, `"list":`+li)
	}
	var switches []string
	for _, w := range stripSwitches {
		if v := *w.get(&l.Theme); v != *w.get(&base.Theme) {
			switches = append(switches, `"`+w.name+`":`+strconv.FormatBool(v))
		}
	}
	if st := object(stripFields, switches...); st != "" {
		th = append(th, `"strip":`+st)
	}
	var cs []string
	for _, f := range theme.ColorFields() {
		if v := f.Of(l.Theme.Colors); v != f.Of(reload.Colors) {
			cs = append(cs, `"`+f.Name+`":"`+v+`"`)
		}
	}
	if len(cs) > 0 {
		th = append(th, `"colors":{`+strings.Join(cs, ",")+"}")
	}
	if len(th) > 0 {
		field("theme", "{"+strings.Join(th, ",")+"}")
	}
	b.WriteString("}")
	var out bytes.Buffer
	if err := json.Indent(&out, []byte(b.String()), "", "  "); err != nil {
		panic(err) // the JSON above is always valid
	}
	out.WriteByte('\n')
	return out.Bytes()
}
