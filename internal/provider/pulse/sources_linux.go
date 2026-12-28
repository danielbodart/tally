package pulse

import (
	"context"

	"github.com/jfreymuth/pulse/proto"

	"github.com/danielbodart/tally/internal/clock"
	"github.com/danielbodart/tally/internal/provider"
	"github.com/danielbodart/tally/internal/retry"
)

// sourcesMask is the events that can change the inputs: the sources,
// and the server, for the default source.
const sourcesMask = proto.SubscriptionMaskSource | proto.SubscriptionMaskServer

// countsForSources tells if an event can change the inputs.
func countsForSources(e proto.SubscriptionEventType) bool {
	switch e.GetFacility() {
	case proto.EventSource, proto.EventServer:
		return true
	}
	return false
}

// Sources is the Sources of the user's sound server. The zero Sources
// is ready to use.
type Sources struct {
	// Log writes one line to the log.
	Log func(string)
	// Clock times the waits between connects. Nil is the system clock.
	Clock clock.Clock
}

var _ provider.Sources = Sources{}

// Changes connects, and connects again when the server goes, after 1 s,
// doubling to 30 s. At each source or server event, it reads the
// default source and the sources again, and sends the state when it
// changed.
func (s Sources) Changes(ctx context.Context) <-chan provider.Inputs {
	out := make(chan provider.Inputs, 1)
	log := s.Log
	if log == nil {
		log = func(string) {}
	}
	clk := s.Clock
	if clk == nil {
		clk = clock.Real()
	}
	// Only this goroutine sends, so after the drain there is room. The
	// first value always goes.
	var last provider.Inputs
	sent := false
	tell := func(in provider.Inputs) {
		if sent && in.Equal(last) {
			return
		}
		select {
		case <-out:
		default:
		}
		out <- in
		last, sent = in, true
	}
	go func() {
		defer close(out)
		retry.Loop(ctx, clk, func() bool {
			err := watch(ctx, sourcesMask, countsForSources, querySources, tell)
			if ctx.Err() != nil {
				return false
			}
			tell(provider.Inputs{})
			log("pulse: cannot follow the inputs: " + err.Error())
			return true
		})
	}()
	return out
}

// querySources reads the inputs from the server.
func querySources(c *proto.Client) (provider.Inputs, error) {
	var server proto.GetServerInfoReply
	if err := c.Request(&proto.GetServerInfo{}, &server); err != nil {
		return provider.Inputs{}, err
	}
	var sources proto.GetSourceInfoListReply
	if err := c.Request(&proto.GetSourceInfoList{}, &sources); err != nil {
		return provider.Inputs{}, err
	}
	return InputsOf(server.DefaultSourceName, sources), nil
}

// InputsOf gives the inputs of what the server gives: the name of the
// default source and the sources.
func InputsOf(defaultSource string, sources []*proto.GetSourceInfoReply) provider.Inputs {
	in := provider.Inputs{Known: true, Default: defaultSource, Names: make([]string, 0, len(sources))}
	for _, s := range sources {
		in.Names = append(in.Names, s.SourceName)
	}
	return in
}
