// Package state is the state of a source: a name that picks the face,
// and named fields that fill it. It imports no tally package.
package state

import (
	"math"
	"strconv"
	"strings"
)

// State is what a source gives. The zero State is the default face.
type State struct {
	// Name picks the face state. "" is the default face.
	Name string
	// As is the state of a source that Name means, or "": see package face. The
	// power "absent" of a device means "standby". A key with no face for Name
	// uses the one of As.
	As string
	// Values are the named fields. nil is no fields.
	Values map[string]string
	// Busy tells the core to show the waiting ring, for example while a
	// camera starts.
	Busy bool
	// Quick tells the core to act on key down, with no gestures, in this
	// state. For example a camera that is off.
	Quick bool
}

// New gives a State with a name and fields from key, value pairs. A key
// with no value has the value "".
func New(name string, kv ...string) State {
	s := State{Name: name}
	if len(kv) == 0 {
		return s
	}
	s.Values = make(map[string]string, (len(kv)+1)/2)
	for i := 0; i < len(kv); i += 2 {
		v := ""
		if i+1 < len(kv) {
			v = kv[i+1]
		}
		s.Values[kv[i]] = v
	}
	return s
}

// Get gives the value of a field, and if it is there.
func (s State) Get(k string) (string, bool) {
	v, ok := s.Values[k]
	return v, ok
}

// Num gives a field as a number. A missing field or a value that is not
// a finite number gives false.
func (s State) Num(k string) (float64, bool) {
	v, ok := s.Values[k]
	if !ok {
		return 0, false
	}
	n, err := strconv.ParseFloat(strings.TrimSpace(v), 64)
	if err != nil || math.IsNaN(n) || math.IsInf(n, 0) {
		return 0, false
	}
	return n, true
}

// Bool tells if a field is true: "true", "yes", "on" or "1", in any
// case. A missing field is false.
func (s State) Bool(k string) bool {
	switch strings.ToLower(strings.TrimSpace(s.Values[k])) {
	case "true", "yes", "on", "1":
		return true
	}
	return false
}

// Equal tells if two states are the same. A nil and an empty Values are
// equal.
func (s State) Equal(o State) bool {
	if s.Name != o.Name || s.As != o.As || s.Busy != o.Busy || s.Quick != o.Quick || len(s.Values) != len(o.Values) {
		return false
	}
	for k, v := range s.Values {
		if w, ok := o.Values[k]; !ok || w != v {
			return false
		}
	}
	return true
}
