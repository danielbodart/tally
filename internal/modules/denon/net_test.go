package denon

import (
	"context"
	"testing"
	"time"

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

// The adapter over a fake receiver on TCP: offline first, then the
// state of the receiver, then each change.
func TestNet(t *testing.T) {
	rx, err := denontest.New()
	if err != nil {
		t.Fatal(err)
	}
	defer rx.Close()
	c := Net(rx.Host(), rx.Port(), func(string) {})
	defer c.Close()
	if s := <-c.States(); s.Online {
		t.Fatalf("first %+v", s)
	}
	s := until(t, c, "the input list", func(s Status) bool { return len(s.Inputs) == 12 })
	if !s.Online || s.Power != On || s.Input != "AUX2" || s.Volume != 25.5 || s.Max != 98 || s.Label("AUX2") != "PC" ||
		s.Inputs[2] != (Input{"DVD", "Playstation"}) || s.Inputs[0] != (Input{"IRADIO", "IRADIO"}) {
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
