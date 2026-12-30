package pulse

import (
	"bytes"
	"context"
	"errors"
	"slices"
	"strings"
	"sync"

	"github.com/jfreymuth/pulse/proto"

	"github.com/danielbodart/tally/clock"
	"github.com/danielbodart/tally/desktopentry"
	"github.com/danielbodart/tally/retry"
)

// The programs that record. The rule is the rule of the mic indicator
// of GNOME Shell 51 (js/ui/status/volume.js, _maybeShowInput), so that
// the deck and the top bar agree:
//
//   - a source that is not the monitor of a sink is in the state
//     RUNNING, and
//   - a source output (a recording stream) is there whose application.id
//     is not one of skippedApps.
//
// tally adds no other filter. The key names one stream: a stream of the
// default source if there is one, else any other, and an uncorked one
// before a corked one.
//
// The name of the stream's program is the first of:
//
//   - the name of the portal app id (pipewire.access.portal.app_id) of
//     the stream, then of its client. The portal gives a sandboxed
//     program an app id, for example org.gnome.Snapshot. pipewire-pulse
//     puts it on the client of the stream, not on the stream. The name
//     is the Name of <app id>.desktop, for example Camera (see package
//     desktopentry).
//   - the application.name of the stream.
//   - the application.name of its client. A native PipeWire program,
//     such as capsper, has it only on the client.

// skippedApps are the programs that GNOME Shell skips: they show the
// input level, so they record all the time.
var skippedApps = []string{"org.gnome.VolumeControl", "org.PulseAudio.pavucontrol"}

// sourceRunning is PA_SOURCE_RUNNING, the state of a source that sends
// sound to a stream.
const sourceRunning = 0

// recordMask is the events that can change the state: the sources, the
// source outputs (SubscriptionMaskSourceInput is the bit of the source
// outputs), and the server, for the default source.
const recordMask = proto.SubscriptionMaskSource | proto.SubscriptionMaskSourceInput | proto.SubscriptionMaskServer

// countsForRecording tells if an event can change the state.
func countsForRecording(e proto.SubscriptionEventType) bool {
	switch e.GetFacility() {
	case proto.EventSource, proto.EventSinkSourceOutput, proto.EventServer:
		return true
	}
	return false
}

// Recorders follows the programs that record from the user's sound
// server. The zero Recorders is ready to use.
type Recorders struct {
	// Log writes one line to the log.
	Log func(string)
	// Clock times the waits between connects. Nil is the system clock.
	Clock clock.Clock
	// apps are the directories of the desktop files, for tests. Nil is
	// desktopentry.Dirs().
	apps []string
}

// Changes connects, and connects again when the server goes, after 1 s,
// doubling to 30 s. At each event that can change the state, it reads
// the server's default source, the sources, the source outputs and the
// clients again, and sends the state when it changed.
func (r Recorders) Changes(ctx context.Context) <-chan Recording {
	out := make(chan Recording, 1)
	log := r.Log
	if log == nil {
		log = func(string) {}
	}
	clk := r.Clock
	if clk == nil {
		clk = clock.Real()
	}
	apps := r.apps
	if apps == nil {
		apps = desktopentry.Dirs()
	}
	names := desktopentry.New(apps).Of
	// Only this goroutine sends, so after the drain there is room. The
	// first value always goes.
	var last Recording
	sent := false
	tell := func(s Recording) {
		if sent && s == last {
			return
		}
		select {
		case <-out:
		default:
		}
		out <- s
		last, sent = s, true
	}
	go func() {
		defer close(out)
		retry.Loop(ctx, clk, func() bool {
			err := watchRecording(ctx, names, tell)
			if ctx.Err() != nil {
				return false
			}
			tell(Recording{})
			log("pulse: cannot follow the programs that record: " + err.Error())
			return true
		})
	}()
	return out
}

// errServerWent is the error when the connection ends.
var errServerWent = errors.New("the sound server went")

// watchRecording follows one connection until it fails (it gives the
// error) or ctx ends (it gives nil). names gives the name of a portal
// app id, or "".
func watchRecording(ctx context.Context, names func(appID string) string, tell func(Recording)) error {
	query := func(c *proto.Client) (Recording, error) { return queryRecording(c, names) }
	return watch(ctx, recordMask, countsForRecording, query, tell)
}

// watch follows one connection until it fails (it gives the error) or
// ctx ends (it gives nil). It subscribes to mask, and at the start and
// at each event that counts it queries the state and tells it.
func watch[T any](ctx context.Context, mask proto.SubscriptionMask, counts func(proto.SubscriptionEventType) bool, query func(*proto.Client) (T, error), tell func(T)) error {
	changed := make(chan struct{}, 1)
	lost := make(chan struct{})
	var once sync.Once
	gone := func() { once.Do(func() { close(lost) }) }
	ping := func() {
		select {
		case changed <- struct{}{}:
		default:
		}
	}
	// The callback runs on the reader of the connection: it must not
	// make a request, so it only pings.
	c, conn, err := open(ctx, func(msg any) {
		switch msg := msg.(type) {
		case *proto.SubscribeEvent:
			if counts(msg.Event) {
				ping()
			}
		case *proto.ConnectionClosed:
			gone()
		}
	}, gone)
	if err != nil {
		return err
	}
	defer conn.Close()
	if err := c.Request(&proto.Subscribe{Mask: mask}, nil); err != nil {
		return err
	}
	ping()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-lost:
			return errServerWent
		case <-changed:
			s, err := query(c)
			if err != nil {
				return err
			}
			tell(s)
		}
	}
}

// queryRecording reads the state from the server.
func queryRecording(c *proto.Client, names func(appID string) string) (Recording, error) {
	var server proto.GetServerInfoReply
	if err := c.Request(&proto.GetServerInfo{}, &server); err != nil {
		return Recording{}, err
	}
	var sources proto.GetSourceInfoListReply
	if err := c.Request(&proto.GetSourceInfoList{}, &sources); err != nil {
		return Recording{}, err
	}
	var outputs proto.GetSourceOutputInfoListReply
	if err := c.Request(&proto.GetSourceOutputInfoList{}, &outputs); err != nil {
		return Recording{}, err
	}
	var clients proto.GetClientInfoListReply
	if err := c.Request(&proto.GetClientInfoList{}, &clients); err != nil {
		return Recording{}, err
	}
	return recordingOf(server.DefaultSourceName, sources, outputs, clients, names), nil
}

// recordingOf applies the rule to what the server gives: the name of the
// default source, the sources, the source outputs and the clients. names
// gives the name of a portal app id, or "".
func recordingOf(defaultSource string, sources []*proto.GetSourceInfoReply, outputs []*proto.GetSourceOutputInfoReply,
	clients []*proto.GetClientInfoReply, names func(appID string) string) Recording {
	running := false
	defaultIndex, hasDefault := uint32(0), false
	for _, s := range sources {
		if s.SourceName == defaultSource {
			defaultIndex, hasDefault = s.SourceIndex, true
		}
		if s.MonitorSourceIndex == proto.Undefined && s.State == sourceRunning {
			running = true
		}
	}
	rank := func(o *proto.GetSourceOutputInfoReply) int {
		r := 0
		if hasDefault && o.SourceIndex == defaultIndex {
			r += 2
		}
		if !o.Corked {
			r++
		}
		return r
	}
	var named *proto.GetSourceOutputInfoReply
	for _, o := range outputs {
		if slices.Contains(skippedApps, prop(o.Properties, "application.id")) {
			continue
		}
		if named == nil || rank(o) > rank(named) {
			named = o
		}
	}
	if !running || named == nil {
		return Recording{}
	}
	return Recording{On: true, App: appOf(named, clients, names)}
}

// portalAppID is the key of the app id that the portal gives a
// sandboxed program.
const portalAppID = "pipewire.access.portal.app_id"

// appOf gives the name of the program of a stream, in the order of the
// rule above.
func appOf(o *proto.GetSourceOutputInfoReply, clients []*proto.GetClientInfoReply, names func(appID string) string) string {
	props := []proto.PropList{o.Properties}
	if o.ClientIndex != proto.Undefined {
		for _, c := range clients {
			if c.ClientIndex == o.ClientIndex {
				props = append(props, c.Properties)
			}
		}
	}
	for _, p := range props {
		if id := prop(p, portalAppID); id != "" {
			if a := names(id); a != "" {
				return a
			}
		}
	}
	for _, p := range props {
		if a := strings.TrimSpace(prop(p, "application.name")); a != "" {
			return a
		}
	}
	return ""
}

// prop gives a property as text, without the closing NUL.
func prop(p proto.PropList, key string) string {
	return string(bytes.TrimRight(p[key], "\x00"))
}
