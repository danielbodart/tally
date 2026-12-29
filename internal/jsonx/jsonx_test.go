package jsonx

import (
	"errors"
	"slices"
	"testing"
)

func TestParseKeepsJavaScriptKeyOrder(t *testing.T) {
	v, err := Parse(`{"b": 1, "2": 2, "a": 3, "1": 4, "b": 5}`)
	if err != nil {
		t.Fatal(err)
	}
	o := v.(*Object)
	if got := o.Keys(); !slices.Equal(got, []string{"1", "2", "b", "a"}) {
		t.Errorf("keys %v", got)
	}
	if o.Get("b") != 5.0 || o.Len() != 4 {
		t.Errorf("b %v, len %d", o.Get("b"), o.Len())
	}
	if Defined(o.Get("none")) || o.Has("none") {
		t.Error("a missing key is there")
	}
}

func TestNullIsDefined(t *testing.T) {
	v, _ := Parse(`{"a": null}`)
	if a := v.(*Object).Get("a"); !Defined(a) || a != nil {
		t.Errorf("null: %#v", a)
	}
	if Defined(Undefined{}) {
		t.Error("Undefined is defined")
	}
}

func TestParseErrors(t *testing.T) {
	for text, want := range map[string]string{
		`{"a" 1}`: `expected ':' after a property name, not '1' at line 1, column 6`,
		"[1,\n2,": `unexpected end of the text at line 2, column 3`,
		`1 2`:     `unexpected '2' after the value at line 1, column 3`,
	} {
		if _, err := Parse(text); err == nil || err.Error() != want {
			t.Errorf("%q: got %v, want %s", text, err, want)
		}
	}
}

// check runs f as a check and gives its error.
func check(f func()) (err error) {
	defer Catch(&err)
	f()
	return nil
}

func TestHelpers(t *testing.T) {
	o := NewObject()
	o.Set("x", 1.5)
	o.Set("cmd", []any{"a", 2.0})
	for _, c := range []struct {
		f    func()
		want string
	}{
		{func() { Obj(o, "p", "x") }, "p.cmd: unknown field; expected one of x"},
		{func() { Obj("s", "p") }, "p: must be an object"},
		{func() { Str(1.0, "p") }, "p: must be a string"},
		{func() { Num("1", "p", 0, 1) }, "p: must be a number"},
		{func() { Num(2.0, "p", 0, 1.5) }, "p: must be from 0 to 1.5"},
		{func() { Whole(1.5, "p", 0, 10, "pixels") }, "p: must be a whole number of pixels"},
		{func() { Bool("yes", "p") }, "p: must be true or false"},
		{func() { Argv(o.Get("cmd"), "p") }, "p[1]: must be a string"},
		{func() { Argv([]any{}, "p") }, `p: must be a non-empty list of strings, e.g. ["playerctl", "next"]`},
	} {
		if err := check(c.f); err == nil || err.Error() != c.want {
			t.Errorf("got %v, want %s", err, c.want)
		}
	}
	if err := check(func() {
		if OptStr(Undefined{}, "p") != nil || OptArgv(Undefined{}, "p") != nil || Bool(Undefined{}, "p") {
			t.Error("a missing field must give the zero value")
		}
		if Whole(3.0, "p", 0, 10, "pixels") != 3 || !IsObject(o) || IsObject(nil) {
			t.Error("values")
		}
	}); err != nil {
		t.Error(err)
	}
}

func TestFailShortAndOtherPanics(t *testing.T) {
	err := check(func() { FailShort("p", "long", "short") })
	var e *Error
	if !errors.As(err, &e) || e.Short != "short" || e.Error() != "p: long" {
		t.Errorf("got %#v", err)
	}
	defer func() {
		if r := recover(); r != "other" {
			t.Errorf("recovered %v", r)
		}
	}()
	_ = check(func() { panic("other") })
}
