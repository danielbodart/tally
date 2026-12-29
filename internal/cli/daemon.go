package cli

import (
	"context"

	"github.com/danielbodart/tally/internal/art"
	"github.com/danielbodart/tally/internal/config"
	"github.com/danielbodart/tally/internal/engine"
	"github.com/danielbodart/tally/internal/input"
	"github.com/danielbodart/tally/internal/module"
	"github.com/danielbodart/tally/internal/modules/command"
	"github.com/danielbodart/tally/internal/platform"
	"github.com/danielbodart/tally/internal/provider"
	"github.com/danielbodart/tally/internal/surface"
)

// daemon runs the deck until SIGINT or SIGTERM. A bad config ends it
// before the first log line. At a signal it stops the triggers and the
// engine, clears the deck and ends with code 0.
func (e *env) daemon(path string) error {
	cfg, err := config.Load(path)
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
	set := e.platform(e.log)
	if set.Close != nil {
		defer set.Close()
	}
	mods, err := modules(set)
	if err != nil {
		return err
	}
	var eng *engine.Engine
	// The brightness is cut to a whole number, as the Uint8Array of the
	// TS deck library cut it.
	deck := surface.New(set.Decks, r, rs, int(cfg.Brightness), func(ev input.Event) { eng.Feed(ev) }, e.log)
	eng = engine.New(cfg, engine.Deps{
		Surface: deck,
		Modules: mods,
		Media:   set.Media,
		Fade:    set.Fade,
		Art:     art.New(e.artDir(), e.log),
		Clock:   e.clock,
		Log:     e.log,
		Base:    &base,
		Save:    func(l config.Look) error { return saveOverrides(file, base, l) },
		Mute:    set.Mute,
		Player:  set.Player,
	})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	eng.Start()
	// The deck sleeps while the display is off.
	if cfg.Sleep.Enabled && set.Display != nil {
		go func() {
			for off := range set.Display.Changes(ctx) {
				eng.Display(off)
			}
		}()
	}
	// The keys and dials with a "headset" object follow the headset. A
	// mix dial turns the software ChatMix on.
	if cfg.UsesHeadset() && set.Headset != nil {
		go func() {
			for s := range set.Headset.Changes(ctx, provider.HeadsetOptions{ChatMix: cfg.UsesChatMix()}) {
				eng.Headset(s)
			}
		}()
	}
	// The keys with "recording" follow the programs that record.
	if cfg.UsesRecording() && set.Recorders != nil {
		go func() {
			for r := range set.Recorders.Changes(ctx) {
				eng.Recording(r)
			}
		}()
	}
	// The keys with "needs" follow the inputs of the sound server.
	if cfg.UsesNeeds() && set.Sources != nil {
		go func() {
			for in := range set.Sources.Changes(ctx) {
				eng.Inputs(in)
			}
		}()
	}
	// The camera keys follow the programs that use their camera.
	if set.Cameras != nil {
		for _, dev := range cfg.CameraDevices() {
			go func() {
				for u := range set.Cameras.Changes(ctx, dev) {
					eng.Camera(dev, u)
				}
			}()
		}
	}
	ran := make(chan struct{})
	go func() {
		defer close(ran)
		deck.Run(ctx)
	}()
	// A second signal while it stops does nothing: the channel stays
	// subscribed until the end.
	sig := <-sigs
	e.log(signalName(sig) + ": clearing the deck")
	eng.Stop()
	cancel()
	<-ran
	e.log("stopped")
	return nil
}

// modules gives the modules of the daemon, in the order of the wiring.
// The engine mounts those that the config uses.
//
// TODO(step 4, step 5): the media and audio modules give the "player"
// and "audio" topics.
func modules(set platform.Set) (*module.Registry, error) {
	o := command.Options{Run: runCommand(set.Runner)}
	if set.Follower != nil {
		o.Lines = set.Follower.Lines
	}
	mods := []module.Module{command.New(o)}
	if set.Audio != nil {
		mods = append(mods, module.Events(config.TopicAudio, set.Audio.Changes))
	}
	if set.Media != nil {
		mods = append(mods, module.Events(config.TopicPlayer, set.Media.Changes))
	}
	return module.NewRegistry(mods...)
}

func runCommand(r provider.Runner) func([]string) command.Output {
	return func(argv []string) command.Output {
		res := r.Run(argv)
		return command.Output{Code: res.Code, Stdout: res.Stdout, Stderr: res.Stderr}
	}
}
