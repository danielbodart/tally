//go:build live

package pulse

import (
	"context"
	"testing"
	"time"

	"github.com/jfreymuth/pulse"
	"github.com/jfreymuth/pulse/proto"
)

// TestLive connects to the user's sound server and reads its state. It
// changes nothing. Run it with -tags live.
func TestLive(t *testing.T) {
	s, err := connect(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer s.close()
	select {
	case <-s.lost:
		t.Fatal("the session ended")
	default:
	}

	// A second connection reads the state, as pactl info does.
	c, err := pulse.NewClient(pulse.ClientApplicationName("tally live test"))
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	var info proto.GetServerInfoReply
	if err := c.RawRequest(&proto.GetServerInfo{}, &info); err != nil {
		t.Fatal(err)
	}
	t.Logf("server %s %s, default sink %q, default source %q", info.PackageName, info.PackageVersion, info.DefaultSinkName, info.DefaultSourceName)
	var sink proto.GetSinkInfoReply
	if err := c.RawRequest(&proto.GetSinkInfo{SinkIndex: proto.Undefined, SinkName: info.DefaultSinkName}, &sink); err != nil {
		t.Fatal(err)
	}
	t.Logf("default sink volumes %v, muted %v", sink.ChannelVolumes, sink.Mute)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	select {
	case <-Events{Log: func(s string) { t.Log(s) }}.Changes(ctx):
	case <-time.After(5 * time.Second):
		t.Fatal("no value at connect")
	}
}

// TestLiveRecording reads the programs that record from the user's
// sound server, as the mic key sees them. It changes nothing.
func TestLiveRecording(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	ch := Recorders{Log: func(s string) { t.Log(s) }}.Changes(ctx)
	select {
	case s := <-ch:
		t.Logf("recording: %+v", s)
	case <-ctx.Done():
		t.Fatal("no state")
	}
}

// TestLiveSources reads the inputs of the user's sound server. It
// changes nothing.
func TestLiveSources(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	ch := Sources{Log: func(s string) { t.Log(s) }}.Changes(ctx)
	select {
	case in := <-ch:
		if !in.Known {
			t.Fatalf("not known: %+v", in)
		}
		t.Logf("default %q, %d inputs: %q", in.Default, len(in.Names), in.Names)
	case <-ctx.Done():
		t.Fatal("no state")
	}
}
