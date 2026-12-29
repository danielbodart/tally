package state

import "testing"

func TestNew(t *testing.T) {
	s := New("live", "level", "16", "muted")
	if s.Name != "live" {
		t.Fatalf("name %q", s.Name)
	}
	if v, ok := s.Get("level"); !ok || v != "16" {
		t.Errorf("level %q %v", v, ok)
	}
	if v, ok := s.Get("muted"); !ok || v != "" {
		t.Errorf("a key with no value: %q %v", v, ok)
	}
	if _, ok := s.Get("none"); ok {
		t.Error("a missing field is there")
	}
	if New("x").Values != nil {
		t.Error("no fields must give nil Values")
	}
}

func TestNum(t *testing.T) {
	s := New("", "a", "16", "b", " -2.5 ", "c", "loud", "d", "NaN", "e", "Inf")
	for _, c := range []struct {
		k  string
		n  float64
		ok bool
	}{{"a", 16, true}, {"b", -2.5, true}, {"c", 0, false}, {"d", 0, false}, {"e", 0, false}, {"none", 0, false}} {
		if n, ok := s.Num(c.k); n != c.n || ok != c.ok {
			t.Errorf("Num(%q) = %v %v, want %v %v", c.k, n, ok, c.n, c.ok)
		}
	}
}

func TestBool(t *testing.T) {
	s := New("", "a", "true", "b", "Yes", "c", "on", "d", "1", "e", "false", "f", "0", "g", "")
	for k, want := range map[string]bool{"a": true, "b": true, "c": true, "d": true, "e": false, "f": false, "g": false, "none": false} {
		if got := s.Bool(k); got != want {
			t.Errorf("Bool(%q) = %v, want %v", k, got, want)
		}
	}
}

func TestEqual(t *testing.T) {
	for _, c := range []struct {
		a, b State
		eq   bool
	}{
		{State{}, State{}, true},
		{State{}, State{Values: map[string]string{}}, true},
		{New("on", "a", "1"), New("on", "a", "1"), true},
		{New("on"), New("off"), false},
		{New("on", "a", "1"), New("on", "a", "2"), false},
		{New("on", "a", "1"), New("on", "b", "1"), false},
		{New("on", "a", "1"), New("on"), false},
		{State{Busy: true}, State{}, false},
		{State{Quick: true}, State{}, false},
	} {
		if c.a.Equal(c.b) != c.eq || c.b.Equal(c.a) != c.eq {
			t.Errorf("%+v Equal %+v: want %v", c.a, c.b, c.eq)
		}
	}
}
