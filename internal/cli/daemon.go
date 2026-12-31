package cli

import (
	"context"
	"sync"

	"github.com/danielbodart/tally/internal/art"
	"github.com/danielbodart/tally/internal/config"
	"github.com/danielbodart/tally/internal/engine"
	"github.com/danielbodart/tally/internal/input"
	"github.com/danielbodart/tally/internal/surface"
)

// daemon runs the deck until SIGINT or SIGTERM, and with surfaces also the
// surfaces beside it. A bad config ends it
// before the first log line. At a signal it stops the triggers and the
// engine, clears the deck and ends with code 0.
func (e *env) daemon(path string, surfaces bool) error {
	sys, mods, err := e.open()
	if err != nil {
		return err
	}
	if sys.Close != nil {
		defer sys.Close()
	}
	cfg, err := config.Load(path, mods)
	if err != nil {
		return err
	}
	e.log("tally " + e.version)
	base := cfg.Look()
	cfg = e.withOverrides(cfg)
	file := e.stateFile()
	sigs, stopSignals := e.signals()
	defer stopSignals()
	r, rs, err := drawing()
	if err != nil {
		return err
	}
	r.Layout = cfg.Theme
	var eng *engine.Engine
	// The brightness is cut to a whole number, as the Uint8Array of the
	// TS deck library cut it.
	deck := surface.New(sys.Decks, r, rs, int(cfg.Brightness), func(ev input.Event) { eng.Feed(ev) }, e.log)
	remotes, err := e.remotes(cfg, surfaces || sys.Surfaces, sys.RemoteProgram, r, func(name string, ev any) { eng.FeedPlayer(name, ev) })
	if err != nil {
		return err
	}
	players := map[string]engine.Player{}
	for name, m := range remotes {
		players[name] = m
	}
	eng = engine.New(cfg, engine.Deps{
		Surface: deck,
		Players: players,
		Modules: mods,
		Art:     art.New(e.artDir(), e.log),
		Clock:   e.clock,
		Log:     e.log,
		Base:    &base,
		Save:    func(l config.Look) error { return saveOverrides(file, base, l) },
	})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	eng.Start()
	var ran sync.WaitGroup
	ran.Go(func() { deck.Run(ctx) })
	for _, m := range remotes {
		ran.Go(func() { m.run(ctx) })
	}
	// A second signal while it stops does nothing: the channel stays
	// subscribed until the end.
	sig := <-sigs
	e.log(signalName(sig) + ": clearing the deck")
	eng.Stop()
	cancel()
	ran.Wait()
	e.log("stopped")
	return nil
}
