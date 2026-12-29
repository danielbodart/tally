package cli

import (
	"bytes"
	"context"
	"fmt"
	"image/png"
	"os"
	"path/filepath"
	"sync"

	"github.com/danielbodart/tally/internal/config"
	"github.com/danielbodart/tally/internal/input"
	"github.com/danielbodart/tally/internal/jsfmt"
	"github.com/danielbodart/tally/internal/platform"
	"github.com/danielbodart/tally/internal/surface"
	"github.com/danielbodart/tally/internal/theme"
	"github.com/danielbodart/tally/internal/view"
)

// `tally calibrate`: the test pattern on every key, to find the key area
// by eye. The first three dials change the offset x, the offset y and the
// inset while it shows; each change prints the keyArea to put in the
// config.

func (e *env) calibrate(args []string) error {
	path, hasPath, err := flag(args, "--config")
	if err != nil {
		return err
	}
	var cfg *config.Config
	if hasPath {
		mods, err := modules(e.commands, platform.Set{})
		if err != nil {
			return err
		}
		if cfg, err = config.Load(path, mods); err != nil {
			return err
		}
	}
	base := view.KeyArea{}
	if cfg != nil {
		base = cfg.KeyArea
	}
	number := func(name string, fallback int) (float64, error) {
		v, ok, err := flag(args, name)
		if err != nil || !ok {
			return float64(fallback), err
		}
		return jsfmt.Number(v), nil
	}
	inset, err := number("--inset", base.Inset)
	if err != nil {
		return err
	}
	x, err := number("--offset-x", base.X)
	if err != nil {
		return err
	}
	y, err := number("--offset-y", base.Y)
	if err != nil {
		return err
	}
	area, err := config.CheckKeyArea(inset, x, y, "calibrate")
	if err != nil {
		return err
	}
	out, hasOut, err := flag(args, "--out")
	if err != nil {
		return err
	}
	if hasOut {
		return e.calibrationFile(out, area)
	}
	brightness, layout := 70, theme.Defaults()
	if cfg != nil {
		brightness, layout = int(cfg.Brightness), cfg.Theme
	}
	return e.calibrateDeck(brightness, layout, area)
}

// calibrationFile writes DIR/calibrate.png at scale 4, with no deck.
func (e *env) calibrationFile(out string, area view.KeyArea) error {
	r, rs, err := drawing()
	if err != nil {
		return err
	}
	img, err := rs.Rasterize(r.Key(calibrationKey(area)), 4)
	if err != nil {
		return err
	}
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		return err
	}
	// The path is joined as the TS joined it, so the message is the same.
	file := out + "/calibrate.png"
	if err := os.MkdirAll(filepath.Dir(file), 0o777); err != nil {
		return err
	}
	if err := os.WriteFile(file, b.Bytes(), 0o666); err != nil {
		return err
	}
	e.print(keyAreaJSON(area) + "\nwrote " + file)
	return nil
}

// calibrateDeck shows the pattern on the deck until SIGINT or SIGTERM.
// Key and dial presses do nothing.
func (e *env) calibrateDeck(brightness int, layout theme.Layout, start view.KeyArea) error {
	r, rs, err := drawing()
	if err != nil {
		return err
	}
	r.Layout = layout
	sigs, stopSignals := e.signals()
	defer stopSignals()
	set := e.platform(e.log)
	if set.Close != nil {
		defer set.Close()
	}
	var mu sync.Mutex
	area := start
	var deck *surface.Surface
	draw := func(a view.KeyArea) {
		for i := range config.KeyCount {
			deck.DrawKey(i, calibrationKey(a))
		}
		for i := range config.DialCount {
			deck.DrawPanel(i, view.Panel{Kind: view.PanelCalibration, Last: i == config.DialCount-1,
				Calibration: view.Calibration{Index: i, Area: a}})
		}
	}
	feed := func(ev input.Event) {
		if ev.Kind != input.DialTurn {
			return
		}
		mu.Lock()
		defer mu.Unlock()
		next, changed := turnArea(area, ev.Index, ev.Ticks)
		if !changed {
			return
		}
		area = next
		e.print(keyAreaJSON(area))
		draw(area)
	}
	deck = surface.New(set.Decks, r, rs, brightness, feed, e.log)
	mu.Lock()
	draw(area)
	e.print(keyAreaJSON(area))
	mu.Unlock()
	e.log("calibrate: turn the first dial for offset x, the second for offset y, the third for the inset. Ctrl-C to end.")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ran := make(chan struct{})
	go func() {
		defer close(ran)
		deck.Run(ctx)
	}()
	<-sigs
	cancel()
	<-ran
	mu.Lock()
	defer mu.Unlock()
	e.print("final: " + keyAreaJSON(area))
	return nil
}

func calibrationKey(a view.KeyArea) view.Key { return view.Key{Kind: view.KeyCalibration, Area: a} }

// keyAreaJSON gives the keyArea to put in the config, as compact JSON.
func keyAreaJSON(a view.KeyArea) string {
	return fmt.Sprintf(`{"keyArea":{"inset":%d,"offset":{"x":%d,"y":%d}}}`, a.Inset, a.X, a.Y)
}

// turnArea gives the area after a turn of a dial: dial 0 moves x, dial 1
// moves y and dial 2 changes the inset. changed is false for dial 3, and
// for an area that would leave the key.
func turnArea(a view.KeyArea, dial, ticks int) (view.KeyArea, bool) {
	next := a
	switch dial {
	case 0:
		next.X += ticks
	case 1:
		next.Y += ticks
	case 2:
		next.Inset += ticks
	default:
		return a, false
	}
	checked, err := config.CheckKeyArea(float64(next.Inset), float64(next.X), float64(next.Y), "calibrate")
	if err != nil {
		return a, false
	}
	return checked, true
}
