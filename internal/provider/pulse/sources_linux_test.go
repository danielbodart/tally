package pulse

import (
	"context"
	"reflect"
	"testing"
	"time"

	"github.com/jfreymuth/pulse/proto"

	"github.com/danielbodart/tally/internal/clock"
	"github.com/danielbodart/tally/internal/provider"
	"github.com/danielbodart/tally/internal/retry"
)

func TestCountsForSources(t *testing.T) {
	for f, want := range map[proto.SubscriptionEventType]bool{
		proto.EventSink: false, proto.EventSource: true, proto.EventSinkSinkInput: false,
		proto.EventSinkSourceOutput: false, proto.EventServer: true, proto.EventCard: false, proto.EventClient: false,
	} {
		if got := countsForSources(f | proto.EventChange); got != want {
			t.Errorf("%v: %v, want %v", f, got, want)
		}
	}
}

func nextInputs(t *testing.T, ch <-chan provider.Inputs) provider.Inputs {
	t.Helper()
	select {
	case s, ok := <-ch:
		if !ok {
			t.Fatal("closed")
		}
		return s
	case <-time.After(10 * time.Second):
		t.Fatal("no value")
	}
	return provider.Inputs{}
}

func TestSourcesFollowTheServer(t *testing.T) {
	f := startPulse(t)
	// Dan's machine: the virtual host mic, fed by the raw node of the
	// Vocaster.
	raw := "alsa_input.usb-Focusrite_Vocaster_Two_USB-00.pro-input-0"
	f.def = "vocaster_hostmic"
	f.src = []*proto.GetSourceInfoReply{source(59, "vocaster_hostmic", suspended, false), source(20724, raw, suspended, false)}
	clk := clock.NewFake(t0)
	l := &logs{}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ch := Sources{Log: l.log, Clock: clk}.Changes(ctx)
	want := provider.Inputs{Known: true, Default: "vocaster_hostmic", Names: []string{"vocaster_hostmic", raw}}
	if got := nextInputs(t, ch); !reflect.DeepEqual(got, want) {
		t.Fatalf("at the start: %+v", got)
	}
	// The Vocaster goes off: its raw node goes, the virtual one stays.
	f.set(proto.EventSource|proto.EventRemove, func() { f.src = f.src[:1] })
	if got := nextInputs(t, ch); got.Has(raw) || !got.Has("vocaster_hostmic") {
		t.Fatalf("the Vocaster went: %+v", got)
	}
	// A recording stream is no source event: nothing to read.
	q, _ := f.count()
	f.set(proto.EventSinkSourceOutput|proto.EventNew, func() {})
	// The default changes.
	f.set(proto.EventServer|proto.EventChange, func() { f.def = "headset" })
	if got := nextInputs(t, ch); got.Default != "headset" {
		t.Fatalf("the default changed: %+v", got)
	}
	if n, _ := f.count(); n != q+1 {
		t.Errorf("%d reads after two events, want 1", n-q)
	}

	// The server goes: not known, and a connect again after 1 s.
	f.drop()
	if got := nextInputs(t, ch); got.Known {
		t.Fatalf("the server went: %+v", got)
	}
	waitFor(t, func() bool { return clk.Pending() == 1 })
	clk.Advance(retry.First)
	if got := nextInputs(t, ch); !got.Known || got.Default != "headset" {
		t.Fatalf("after the connect: %+v", got)
	}
	want2 := "pulse: cannot follow the inputs: the sound server went"
	if got := l.get(); len(got) != 1 || got[0] != want2 {
		t.Errorf("logs %q, want %q", got, want2)
	}
	cancel()
	for range ch {
	}
}

func TestInputsEqualAndHas(t *testing.T) {
	a := provider.Inputs{Known: true, Default: "m", Names: []string{"m", "raw"}}
	b := provider.Inputs{Known: true, Default: "m", Names: []string{"m", "raw"}}
	if !a.Equal(b) || !a.Has("raw") || a.Has("x") {
		t.Error("same inputs")
	}
	b.Names = b.Names[:1]
	if a.Equal(b) {
		t.Error("other names")
	}
	if a.Equal(provider.Inputs{}) {
		t.Error("not known")
	}
}
