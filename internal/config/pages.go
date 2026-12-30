package config

import (
	"github.com/danielbodart/tally/internal/core"
	"github.com/danielbodart/tally/internal/jsonx"
)

// pages reads the "pages" object: a page id to {"keys": [...], "dials":
// [...], "when": {"source": ..., "state": ...}}. A null slot is the
// config's own key or dial.
func (c *checker) pages(v any, path string) []Page {
	if !jsonx.Defined(v) {
		return nil
	}
	o, ok := v.(*jsonx.Object)
	if !ok {
		jsonx.Fail(path, `must be an object from a page id to a page, such as {"sky": {"keys": [...]}}`)
	}
	var out []Page
	for _, id := range o.Keys() {
		p := path + "." + id
		if !idRE.MatchString(id) {
			jsonx.Fail(p, `must be letters, digits, _, . or -, such as "sky"`)
		}
		if id == BasePage {
			jsonx.Fail(p, `"`+BasePage+`" is the name of the config's own keys and dials; use another id`)
		}
		po := jsonx.Obj(o.Get(id), p, "keys", "dials", "when")
		pg := Page{ID: id}
		for i, k := range list(po.Get("keys"), p+".keys", KeyCount) {
			pg.Keys[i] = c.key(k, p+".keys["+itoa(i)+"]")
		}
		for i, d := range list(po.Get("dials"), p+".dials", DialCount) {
			pg.Dials[i] = c.dial(d, p+".dials["+itoa(i)+"]")
		}
		if w := po.Get("when"); jsonx.Defined(w) {
			wo := jsonx.Obj(w, p+".when", "source", "state")
			if !wo.Has("source") || !wo.Has("state") {
				jsonx.Fail(p+".when", `needs "source" and "state": the page shows while that source has that state, such as {"source": "denon.input", "state": "SAT/CBL"}`)
			}
			pg.When = When{Source: c.namedSource(wo.Get("source"), p+".when.source"), State: jsonx.Str(wo.Get("state"), p+".when.state")}
		}
		out = append(out, pg)
	}
	return out
}

// pageRefs checks that each page.show names a page.
func (c *checker) pageRefs(cfg *Config) {
	has := map[string]bool{}
	for _, p := range cfg.Pages {
		has[p.ID] = true
	}
	var walk func(r core.ActionRef, path string)
	walk = func(r core.ActionRef, path string) {
		switch r.Name {
		case core.All, core.Then:
			for i, s := range r.Steps {
				walk(s, path+"."+r.Name+"["+itoa(i)+"]")
			}
		case core.If:
			for i, s := range r.Steps {
				walk(s, path+"."+[]string{"then", "else"}[i])
			}
		case core.PageShow:
			if len(r.Args) != 1 {
				jsonx.Fail(path+".args", `needs one argument: the id of a page`)
			}
			if a := r.Args[0]; !has[a] && a != BasePage {
				jsonx.Fail(path+".args", `no page has the id "`+a+`"`)
			}
		}
	}
	action := func(a Action, path string) {
		if a != nil {
			walk(*a, path)
		}
	}
	keys := func(ks []Key, at func(i int) string) {
		for i, k := range ks {
			if k, ok := k.(*CommandKey); ok {
				action(k.Press, at(i)+".press")
				action(k.LongPress, at(i)+".longPress")
				action(k.DoubleTap, at(i)+".doubleTap")
			}
		}
	}
	dials := func(ds []*Dial, at func(i int) string) {
		for i, d := range ds {
			if d == nil {
				continue
			}
			action(d.Press, at(i)+".press")
			action(d.Turn, at(i)+".turn")
			if d.List != nil {
				walk(d.List.Select, at(i)+".list.select")
			}
		}
	}
	keys(cfg.Keys[:], func(i int) string { return "config.keys[" + itoa(i) + "]" })
	dials(cfg.Dials[:], func(i int) string { return "config.dials[" + itoa(i) + "]" })
	cfg.Strip.actions(action)
	for _, p := range cfg.Pages {
		at := "config.pages." + p.ID
		keys(p.Keys[:], func(i int) string { return at + ".keys[" + itoa(i) + "]" })
		dials(p.Dials[:], func(i int) string { return at + ".dials[" + itoa(i) + "]" })
	}
}
