package config

import (
	"strings"

	"github.com/danielbodart/tally/internal/core"
	"github.com/danielbodart/tally/internal/jsonx"
)

// Two forms that make actions from other actions when the config is
// read. tally runs only the actions that they give:
//
//   - {"task": "Sky on", "hint": "...", "do": [...]} runs its steps in
//     order, as a then. The work queue shows them as one entry with the
//     label, and the hint while the task runs.
//   - {"each": [...], "except": "sky", "do": action} runs a copy of the
//     action for each item, at the same time, as an all. "{item}" and
//     each field of an item fill the copy.

// task reads {"task": label, "hint": text, "do": [action, ...]}: a then
// with a label, and an optional hint.
func (c *checker) task(v *jsonx.Object, path string) core.ActionRef {
	o := jsonx.Obj(v, path, "task", "hint", "do")
	label := jsonx.Str(o.Get("task"), path+".task")
	if label == "" {
		jsonx.Fail(path+".task", `must name the task, such as "Sky on"`)
	}
	hint := ""
	if h := o.Get("hint"); jsonx.Defined(h) {
		hint = jsonx.Str(h, path+".hint")
	}
	l, ok := o.Get("do").([]any)
	if !ok || len(l) == 0 {
		jsonx.Fail(path+".do", `must be a non-empty list of actions, such as [{"action": "cec.on", "args": ["sky"]}]`)
	}
	ref := core.ActionRef{Name: core.Then, Task: label, Hint: hint, Steps: make([]core.ActionRef, len(l))}
	for i, s := range l {
		p := path + ".do[" + itoa(i) + "]"
		ref.Steps[i] = c.actionRef(s, p)
		if hasTask(ref.Steps[i]) {
			jsonx.Fail(p, "a task cannot hold another task")
		}
	}
	return ref
}

func hasTask(r core.ActionRef) bool {
	if r.Task != "" {
		return true
	}
	for _, s := range r.Steps {
		if hasTask(s) {
			return true
		}
	}
	return false
}

// each reads {"each": [item, ...], "except": value, "do": action}. An
// item is a string, which is the var {item}, or an object of strings,
// each of which is a var. "except" is a value or a list of values of
// {item}: those items get no copy.
func (c *checker) each(v *jsonx.Object, path string) core.ActionRef {
	o := jsonx.Obj(v, path, "each", "except", "do")
	l, ok := o.Get("each").([]any)
	if !ok || len(l) == 0 {
		jsonx.Fail(path+".each", `must be a non-empty list of items, such as ["sky", "bluray"] or [{"item": "sky", "name": "Sky"}]`)
	}
	if !o.Has("do") {
		jsonx.Fail(path, `needs "do": the action for each item`)
	}
	var except []string
	switch e := o.Get("except").(type) {
	case string:
		except = []string{e}
	default:
		except = jsonx.OptArgv(e, path+".except")
	}
	ref := core.ActionRef{Name: core.All}
	for i, it := range l {
		p := path + ".each[" + itoa(i) + "]"
		vars := map[string]string{}
		switch it := it.(type) {
		case string:
			vars["item"] = it
		case *jsonx.Object:
			for _, k := range it.Keys() {
				vars[k] = jsonx.Str(it.Get(k), p+"."+k)
			}
			if _, ok := vars["item"]; !ok {
				jsonx.Fail(p, `needs "item": the value that "except" tests`)
			}
		default:
			jsonx.Fail(p, `must be a string or an object of strings with "item"`)
		}
		if contains(except, vars["item"]) {
			continue
		}
		ref.Steps = append(ref.Steps, c.actionRef(fill(o.Get("do"), vars), path+".do"))
	}
	return ref
}

// fill gives a copy of a JSON value with each "{name}" of vars filled
// in each string. Other braces stay, for the vars of the run.
func fill(v any, vars map[string]string) any {
	switch v := v.(type) {
	case string:
		// One pass in the order of the text, so a value that holds
		// "{name}" is not filled again.
		var b strings.Builder
		for {
			i := strings.IndexByte(v, '{')
			j := strings.IndexByte(v[max(i, 0):], '}')
			if i < 0 || j < 0 {
				return b.String() + v
			}
			j += i
			if val, ok := vars[v[i+1:j]]; ok {
				b.WriteString(v[:i] + val)
			} else {
				b.WriteString(v[:j+1])
			}
			v = v[j+1:]
		}
	case []any:
		out := make([]any, len(v))
		for i, e := range v {
			out[i] = fill(e, vars)
		}
		return out
	case *jsonx.Object:
		out := jsonx.NewObject()
		for _, k := range v.Keys() {
			out.Set(k, fill(v.Get(k), vars))
		}
		return out
	}
	return v
}
