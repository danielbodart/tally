package jsonx

import (
	"math"
	"strings"

	"github.com/danielbodart/tally/internal/jsfmt"
)

// Error is a mistake in the config: "<path>: <message>", where the path
// starts at "config", as config.keys[0].states.a.tone. For a file that
// cannot be read or parsed, Path is the file's path.
type Error struct {
	Path, Message string
	// Short is the reason in a few words, for a 200 px panel of the
	// configuration mode. It is "" for most errors.
	Short string
}

func (e *Error) Error() string { return e.Path + ": " + e.Message }

// failure carries the first error up to Catch, as the TS threw it.
type failure struct{ err *Error }

// Fail stops the check with the error "<path>: <message>". Only a check
// that defers Catch can call it.
func Fail(path, message string) {
	panic(failure{&Error{Path: path, Message: message}})
}

// FailShort is Fail with a short reason for the configuration mode.
func FailShort(path, message, short string) {
	panic(failure{&Error{Path: path, Message: message, Short: short}})
}

// Catch puts the error of a Fail into *err. Call it with defer, as
// "defer jsonx.Catch(&err)". Other panics go on.
func Catch(err *error) {
	if r := recover(); r != nil {
		f, ok := r.(failure)
		if !ok {
			panic(r)
		}
		*err = f.err
	}
}

// IsObject tells if v is an object.
func IsObject(v any) bool {
	_, ok := v.(*Object)
	return ok
}

// Obj checks that v is an object with only the allowed fields. The first
// unknown field in key order fails.
func Obj(v any, path string, allowed ...string) *Object {
	o, ok := v.(*Object)
	if !ok {
		Fail(path, "must be an object")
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
			Fail(path+"."+k, "unknown field; expected one of "+strings.Join(allowed, ", "))
		}
	}
	return o
}

// Str checks that v is a string.
func Str(v any, path string) string {
	s, ok := v.(string)
	if !ok {
		Fail(path, "must be a string")
	}
	return s
}

// OptStr is Str for a field that can be missing: missing gives nil.
func OptStr(v any, path string) *string {
	if !Defined(v) {
		return nil
	}
	s := Str(v, path)
	return &s
}

// Num checks that v is a finite number from min to max.
func Num(v any, path string, min, max float64) float64 {
	n, ok := v.(float64)
	if !ok || math.IsNaN(n) || math.IsInf(n, 0) {
		Fail(path, "must be a number")
	}
	if n < min || n > max {
		Fail(path, "must be from "+jsfmt.String(min)+" to "+jsfmt.String(max))
	}
	return n
}

// Whole is Num for a whole number of a unit, such as "milliseconds".
func Whole(v any, path string, min, max float64, unit string) int {
	n := Num(v, path, min, max)
	if n != math.Trunc(n) {
		Fail(path, "must be a whole number of "+unit)
	}
	return int(n)
}

// Bool checks that v is true or false. Missing gives false.
func Bool(v any, path string) bool {
	if !Defined(v) {
		return false
	}
	b, ok := v.(bool)
	if !ok {
		Fail(path, "must be true or false")
	}
	return b
}

// Argv checks that v is a command: a non-empty list of strings.
func Argv(v any, path string) []string {
	l, ok := v.([]any)
	if !ok || len(l) == 0 {
		Fail(path, `must be a non-empty list of strings, e.g. ["playerctl", "next"]`)
	}
	out := make([]string, len(l))
	for i, a := range l {
		out[i] = Str(a, path+"["+jsfmt.String(float64(i))+"]")
	}
	return out
}

// OptArgv is Argv for a field that can be missing: missing gives nil.
func OptArgv(v any, path string) []string {
	if !Defined(v) {
		return nil
	}
	return Argv(v, path)
}
