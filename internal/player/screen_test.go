package player

import (
	"context"
	"flag"
	"image/png"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/danielbodart/tally/clock"
	"github.com/danielbodart/tally/internal/player/playertest"
	"github.com/danielbodart/tally/look/render/raster"
	"github.com/danielbodart/tally/look/theme"
	"github.com/danielbodart/tally/look/view"
)

var pictures = flag.String("pictures", "", "write the pages as PNG files to this directory")

// The wide keys and the rows of the work queue come to the screen, and a new
// layout draws them again. With -pictures, a person can look at them.
func TestOnTheScreen(t *testing.T) {
	r := newRig(t)
	clk := clock.NewFake(time.Unix(1000, 0))
	net := playertest.NewNet(clk, 1, playertest.Faults{Delay: time.Millisecond})
	p := New(r.r, r.v, net.Tally(), clk, func(Input) {}, func(s string) { t.Error(s) })
	remote := playertest.New(net.Player(), clk, 1)
	ctx, stop := context.WithCancel(context.Background())
	done := make(chan struct{}, 2)
	for _, run := range []func(context.Context){p.Run, remote.Run} {
		go func() { run(ctx); done <- struct{}{} }()
	}
	defer func() { stop(); <-done; <-done }()

	pc, _ := theme.IconOf("steam")
	bulb, _ := theme.IconOf("bulb")
	wide := func(name byte, first, second view.Item) view.Page {
		first.W, first.H, second.W, second.H, second.Y = 240, 120, 240, 120, 120
		return view.Page{Name: name, Title: "Sources", Items: []view.Item{first, second}}
	}
	rows := func(name byte, title string, steps ...view.StripStep) view.Page {
		pg := view.Page{Name: name, Title: "Progress"}
		for i, s := range steps {
			row := &view.StepRow{StripStep: s}
			if i == 0 {
				row.Title = title
			}
			pg.Items = append(pg.Items, view.Item{Y: i * 73, W: 240, H: 73, Step: row})
		}
		return pg
	}
	on := view.StripStep{Name: "Denon on", Status: view.StepDone}
	input := view.StripStep{Name: "Input SAT/CBL", Status: view.StepDone}
	projector := view.StripStep{Name: "Projector on", Status: view.StepChecking, Detail: "warming"}
	sky := view.StripStep{Name: "Sky on", Status: view.StepSent}
	off := view.StripStep{Name: "Google TV standby", Status: view.StepPending}
	failed := projector
	failed.Status, failed.Detail = view.StepFailed, "did not turn on in 120 s"
	hint := view.StripStep{Name: "Switch on", Status: view.StepChecking, Detail: "standby", Hint: "Press its power button"}
	ended := func(s view.StripStep) view.StripStep { s.Status, s.Detail = view.StepDone, ""; return s }
	b := view.Book{Pages: []view.Page{
		wide(1, view.Item{Face: view.Face{Icon: &bulb, Sub: "OFFLINE", Tone: "dim"}}, view.Item{Face: view.Face{Icon: &pc, Sub: "LIVE", Tone: "active", IconColor: "#C7D5E0"}}),
		wide(2, view.Item{Face: view.Face{Icon: &pc, Sub: "…", Tone: "idle", Blink: true}, Waiting: true}, view.Item{Face: view.Face{Icon: &pc, Sub: "READY", Tone: "dim", Warn: true}}),
		wide(3, view.Item{Face: view.Face{Label: "Movie", Sub: "SOUND", Tone: "idle"}}, view.Item{Face: view.Face{Icon: &pc, Sub: "ON", Tone: "idle"}, Hold: true}),
		rows(4, "Sky", on, input, projector, sky),
		rows(5, "PlayStation", ended(on), ended(input), ended(projector)),
		rows(6, "All off · Pi stays on", on, input, failed, sky),
		rows(7, "Switch", hint, sky, off, off, on, input),
	}}
	p.Show(b)
	until := func(what string, ok func() bool) {
		t.Helper()
		for end := time.Now().Add(20 * time.Second); !ok(); runtime.Gosched() {
			clk.Advance(time.Millisecond)
			if time.Now().After(end) {
				t.Fatalf("never: %s", what)
			}
		}
	}
	until("the pages", func() bool { pages, _ := remote.Shown(); return len(pages) == len(b.Pages) })
	if *pictures != "" {
		for i := range b.Pages {
			for _, alt := range []bool{false, true} {
				img, err := remote.Draw(r.v.(*raster.Rasterizer), i, 0, alt)
				if err != nil {
					t.Fatal(err)
				}
				name := "page-" + string(rune('1'+i))
				if alt {
					name += "-alt"
				}
				f, err := os.Create(filepath.Join(*pictures, name+".png"))
				if err != nil {
					t.Fatal(err)
				}
				if err := png.Encode(f, img); err != nil {
					t.Fatal(err)
				}
				_ = f.Close()
			}
		}
	}

	before := remote.Book()
	l := r.r.Layout
	l.Colors.Active = "#00FF00"
	p.SetLayout(l)
	until("the new layout", func() bool { return remote.Book() != before })
}
