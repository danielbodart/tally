package cli

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/danielbodart/tally/internal/clock"
	"github.com/danielbodart/tally/internal/config"
	"github.com/danielbodart/tally/internal/engine"
	"github.com/danielbodart/tally/internal/input"
	"github.com/danielbodart/tally/internal/module"
	"github.com/danielbodart/tally/internal/modules/command"
	"github.com/danielbodart/tally/internal/render"
	"github.com/danielbodart/tally/internal/theme"
	"github.com/danielbodart/tally/internal/view"
)

// `tally render --config-mode`: the panels of the configuration mode,
// as the engine draws them for a few steps of a session, so the look can
// be reviewed without the deck. It runs no command: every status gives
// no output, so the keys show their default faces.

// recorder is an engine Surface that keeps the newest views.
type recorder struct {
	mu     sync.Mutex
	keys   [config.KeyCount]view.Key
	panels [config.DialCount]view.Panel
	layout theme.Layout
}

func (r *recorder) DrawKey(i int, k view.Key)     { r.mu.Lock(); r.keys[i] = k; r.mu.Unlock() }
func (r *recorder) DrawPanel(i int, p view.Panel) { r.mu.Lock(); r.panels[i] = p; r.mu.Unlock() }
func (r *recorder) SetLayout(l theme.Layout)      { r.mu.Lock(); r.layout = l; r.mu.Unlock() }
func (r *recorder) SetBrightness(int)             {}
func (r *recorder) SetAsleep(bool)                {}

// quiet runs no command: each command gives no output.
func quiet([]string) command.Output { return command.Output{} }

// still starts no follow command: its channel never sends, and closes
// at the stop.
func still(ctx context.Context, _ []string) <-chan struct{} {
	ch := make(chan struct{})
	go func() {
		<-ctx.Done()
		close(ch)
	}()
	return ch
}

// modeStep is one picture of the session: the input before it, and the
// name of its files.
type modeStep struct {
	name  string
	input []input.Event
	// wait moves the clock after the input, for a hold.
	wait time.Duration
}

func dialPress(i int) []input.Event {
	return []input.Event{{Kind: input.DialDown, Index: i}, {Kind: input.DialUp, Index: i}}
}

func turn(i, ticks int) []input.Event {
	return []input.Event{{Kind: input.DialTurn, Index: i, Ticks: ticks}}
}

func steps(evs ...[]input.Event) []input.Event {
	var out []input.Event
	for _, e := range evs {
		out = append(out, e...)
	}
	return out
}

// modeSteps are the pictures: each section once, a changed value, a
// refusal, the test pattern, the compare with the config, and a key tone
// and a strip colour in the Colours section.
var modeSteps = []modeStep{
	{name: "keys", input: steps(
		[]input.Event{{Kind: input.DialDown, Index: 0}, {Kind: input.DialDown, Index: 3}, {Kind: input.DialUp, Index: 0}, {Kind: input.DialUp, Index: 3}},
		turn(1, 3), turn(2, 2))},
	{name: "panels", input: steps(dialPress(0), turn(3, -2))},
	{name: "big-value", input: steps(turn(1, 7), turn(2, 30))},
	{name: "refusal", input: steps(turn(1, -7), turn(2, 20))},
	{name: "now-playing", input: steps(dialPress(0), turn(1, 4))},
	{name: "key-area", input: steps(turn(0, -10), turn(0, 4))},
	{name: "test-pattern", input: steps(turn(1, 3), dialPress(2))},
	{name: "deck", input: steps(dialPress(2), turn(0, 10))},
	{name: "compare", input: steps(turn(1, 1), dialPress(2))},
	// The first change after Compare goes back to the edited values.
	{name: "colours", input: steps(turn(0, -1), turn(1, -100), turn(2, 1), turn(2, 6))},
	{name: "colours-tune", input: steps(turn(3, 5), dialPress(3), dialPress(3), turn(3, 8))},
	{name: "colours-strip", input: steps(turn(1, 9), turn(2, 4))},
}

// renderConfigMode writes config-mode-STEP-panel-N.png and
// config-mode-STEP-deck.png for each step.
func renderConfigMode(cfg *config.Config, r render.Renderer, write func(name, svg string, scale float64) error) error {
	clk := clock.NewFake(time.Date(2026, 12, 27, 12, 0, 0, 0, time.UTC))
	rec := &recorder{layout: cfg.Theme}
	// Only a press runs a status, as before: no trigger, and no command
	// runs for real.
	mods, err := module.NewRegistry(command.New(command.Options{Run: quiet, Lines: still}))
	if err != nil {
		return err
	}
	eng := engine.New(cfg, engine.Deps{Surface: rec, Modules: mods, Clock: clk, PressOnly: true})
	defer eng.Stop()
	eng.Start()
	eng.Settle()
	for _, s := range modeSteps {
		for _, ev := range s.input {
			eng.Feed(ev)
			eng.Settle()
		}
		if s.wait > 0 {
			clk.Advance(s.wait)
			eng.Settle()
		}
		rec.mu.Lock()
		keys, panels := rec.keys, rec.panels
		rr := r
		rr.Layout = rec.layout
		rec.mu.Unlock()
		var keySVG [config.KeyCount]string
		var panelSVG [config.DialCount]string
		for i, k := range keys {
			keySVG[i] = rr.Key(k)
		}
		for i, p := range panels {
			panelSVG[i] = rr.Panel(p)
			if err := write(fmt.Sprintf("config-mode-%s-panel-%d", s.name, i), panelSVG[i], 2); err != nil {
				return err
			}
		}
		if err := write("config-mode-"+s.name+"-deck", rr.Deck(keySVG, panelSVG), 2); err != nil {
			return err
		}
	}
	return nil
}
