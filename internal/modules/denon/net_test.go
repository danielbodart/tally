package denon

import (
	"context"
	"testing"
	"time"

	wire "github.com/danielbodart/tally/driver/denon"
	"github.com/danielbodart/tally/driver/denon/denontest"
)

// until reads statuses until ok gives true.
func until(t *testing.T, c Conn, what string, ok func(Status) bool) Status {
	t.Helper()
	deadline := time.After(10 * time.Second)
	for {
		select {
		case s, open := <-c.States():
			if !open {
				t.Fatalf("states closed before %s", what)
			}
			if ok(s) {
				return s
			}
		case <-deadline:
			t.Fatalf("no status: %s", what)
		}
	}
}

// The adapter over a fake receiver on TCP: the state of the receiver,
// then each change. The offline value of the start is not checked
// here: the client can connect before the test reads, and then the
// online value replaces it (see TestStatesMerge).
func TestNet(t *testing.T) {
	rx, err := denontest.New()
	if err != nil {
		t.Fatal(err)
	}
	defer rx.Close()
	c := Net(rx.Host(), rx.Port(), func(string) {})
	defer c.Close()
	s := until(t, c, "the input list", func(s Status) bool { return len(s.Inputs) == 12 })
	if !s.Online || s.Power != On || s.Input != "AUX2" || s.Volume != 25.5 || s.Max != 98 || s.Label("AUX2") != "PC" ||
		s.Inputs[0] != (Input{"DVD", "Playstation"}) || s.Inputs[5] != (Input{"BT", "Bluetooth"}) || s.Label("BT") != "Bluetooth" {
		t.Errorf("status %+v", s)
	}
	if err := c.Send(context.Background(), "SIGAME"); err != nil {
		t.Fatal(err)
	}
	until(t, c, "GAME", func(s Status) bool { return s.Input == "GAME" })
	rx.Set("PWSTANDBY")
	until(t, c, "standby", func(s Status) bool { return s.Power == Standby })
	rx.Drop()
	until(t, c, "offline", func(s Status) bool { return !s.Online })
	if err := c.Send(context.Background(), "PWON"); err == nil || err.Error() != "denon 127.0.0.1 is offline" {
		t.Errorf("send offline: %v", err)
	}
}

// fakeClient is a client whose events the test sends.
type fakeClient struct{ events chan wire.Event }

func (f *fakeClient) Events() <-chan wire.Event          { return f.events }
func (f *fakeClient) Send(context.Context, string) error { return nil }
func (f *fakeClient) Close() error                       { close(f.events); return nil }

// next reads one status, or fails after 10 s.
func next(t *testing.T, c Conn) Status {
	t.Helper()
	select {
	case s := <-c.States():
		return s
	case <-time.After(10 * time.Second):
		t.Fatal("no status")
		return Status{}
	}
}

// States has the offline value at once. A value that the reader did
// not take yet merges into the newest: the offline value of the start
// too, so a late reader gets the online value first.
func TestStatesMerge(t *testing.T) {
	f := &fakeClient{events: make(chan wire.Event)}
	l := newLink("rx", nil, func(func(string)) client { return f })
	defer l.Close()
	if s := next(t, l); s.Online {
		t.Fatalf("start %+v", s)
	}

	f2 := &fakeClient{events: make(chan wire.Event)}
	late := newLink("rx", nil, func(func(string)) client { return f2 })
	defer late.Close()
	f2.events <- wire.Event{Kind: wire.Connected, State: wire.State{Connected: true, Input: "GAME"}}
	// The channel has no buffer: each send waits until follow set the
	// status of the send before. The last one only syncs.
	f2.events <- wire.Event{Kind: wire.Connected, State: wire.State{Connected: true, Input: "DVD"}}
	f2.events <- wire.Event{Kind: wire.Connected, State: wire.State{Connected: true, Input: "DVD"}}
	if s := next(t, late); !s.Online || s.Input != "DVD" {
		t.Fatalf("late reader %+v", s)
	}
}
