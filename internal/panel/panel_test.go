package panel

import (
	"testing"

	"github.com/danielbodart/tally/internal/state"
	"github.com/danielbodart/tally/internal/view"
)

func TestViewLevelAndBalance(t *testing.T) {
	level := Spec{Kind: Level, Label: "MIC", Badge: true, Color: "#112233"}
	got := View(level, state.New("muted", "level", "40"), 0)
	want := view.Panel{Kind: view.PanelLevel, Level: view.Level{Label: "MIC", Value: 40, HasValue: true, Muted: true,
		Badge: true, Color: "#112233"}}
	if got != want {
		t.Errorf("level: %+v, want %+v", got, want)
	}
	if got := View(level, state.New("nothing"), 0); got.Level.HasValue || got.Level.Muted {
		t.Errorf("unread level: %+v", got)
	}
	balance := Spec{Kind: Balance, Left: "L", Right: "R"}
	if got := View(balance, state.New("", "position", "150"), 0); got.Kind != view.PanelBalance || got.Balance.Position != 100 ||
		!got.Balance.HasPosition || got.Balance.Left != "L" {
		t.Errorf("balance: %+v", got)
	}
	if got := View(Spec{Kind: Blank}, state.New("x"), 0); got != (view.Panel{Kind: view.PanelBlank}) {
		t.Errorf("blank: %+v", got)
	}
}

func TestViewProgress(t *testing.T) {
	np := Spec{Kind: NowPlaying}
	track := func(status, pos string) state.State {
		return state.New(status, "title", "T", "position", pos, "length", "100")
	}
	cases := []struct {
		name    string
		t       state.State
		elapsed float64
		want    float64
	}{
		{"playing moves", track("playing", "30"), 5, 0.35},
		{"paused stays", track("paused", "30"), 5, 0.3},
		{"clamped to 1", track("playing", "90"), 50, 1},
	}
	for _, c := range cases {
		got := View(np, c.t, c.elapsed)
		if !got.NowPlaying.HasTrack || !got.NowPlaying.Track.HasProgress || got.NowPlaying.Track.Progress != c.want {
			t.Errorf("%s: %+v, want progress %v", c.name, got.NowPlaying, c.want)
		}
	}
	if got := View(np, state.New("playing"), 5); got.NowPlaying.Track.HasProgress {
		t.Errorf("no length: %+v", got.NowPlaying)
	}
	if got := View(np, state.New("none"), 0); got != (view.Panel{Kind: view.PanelNowPlaying}) {
		t.Errorf("no player: %+v", got)
	}
}

// The panels read named fields: level and the name "muted" or a true
// "muted"; position, kept in -100..100.
func TestFields(t *testing.T) {
	for _, c := range []struct {
		s         state.State
		v         float64
		muted, ok bool
	}{
		{state.New("live", "level", "88"), 88, false, true},
		{state.New("muted", "level", "4"), 4, true, true},
		{state.New("", "level", "16.5", "muted", "yes"), 16.5, true, true},
		{state.New("live"), 0, false, false},
		{state.New("live", "level", "loud"), 0, false, false},
	} {
		if v, m, ok := LevelOf(c.s); v != c.v || m != c.muted || ok != c.ok {
			t.Errorf("LevelOf(%+v) = %v %v %v", c.s, v, m, ok)
		}
	}
	for in, want := range map[string]float64{"0": 0, "-30": -30, "150": 100, "-101": -100} {
		if v, ok := BalanceOf(state.New("", "position", in)); !ok || v != want {
			t.Errorf("BalanceOf(%s) = %v %v", in, v, ok)
		}
	}
	if _, ok := BalanceOf(state.New("0")); ok {
		t.Error("a bare number as the name is a position")
	}
	if tr, ok := TrackOf(state.New("paused", "source", "S", "length", "0")); !ok || tr.HasLength || tr.HasPosition || tr.Source != "S" {
		t.Errorf("TrackOf %+v %v", tr, ok)
	}
}
