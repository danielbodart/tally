package status

import (
	"testing"

	"github.com/danielbodart/tally/internal/config"
	"github.com/danielbodart/tally/internal/view"
)

func TestPanelViewLevelAndBalance(t *testing.T) {
	level := config.Panel{Kind: config.PanelLevel, Label: "MIC", Badge: true, Color: "#112233"}
	got := PanelView(level, "muted 40", nil, 0)
	want := view.Panel{Kind: view.PanelLevel, Level: view.Level{Label: "MIC", Value: 40, HasValue: true, Muted: true,
		Badge: true, Color: "#112233"}}
	if got != want {
		t.Errorf("level: %+v, want %+v", got, want)
	}
	if got := PanelView(level, "nothing", nil, 0); got.Level.HasValue || got.Level.Muted {
		t.Errorf("unread level: %+v", got)
	}
	balance := config.Panel{Kind: config.PanelBalance, Left: "L", Right: "R"}
	if got := PanelView(balance, "150", nil, 0); got.Kind != view.PanelBalance || got.Balance.Position != 100 ||
		!got.Balance.HasPosition || got.Balance.Left != "L" {
		t.Errorf("balance: %+v", got)
	}
	if got := PanelView(config.Panel{Kind: config.PanelBlank}, "x", nil, 0); got != (view.Panel{Kind: view.PanelBlank}) {
		t.Errorf("blank: %+v", got)
	}
}

func TestPanelViewProgress(t *testing.T) {
	np := config.Panel{Kind: config.PanelNowPlaying}
	track := func(status string, pos float64) *Track {
		return &Track{Status: status, Title: "T", Position: pos, Length: 100, HasPosition: true, HasLength: true}
	}
	cases := []struct {
		name    string
		t       *Track
		elapsed float64
		want    float64
	}{
		{"playing moves", track("playing", 30), 5, 0.35},
		{"paused stays", track("paused", 30), 5, 0.3},
		{"clamped to 1", track("playing", 90), 50, 1},
	}
	for _, c := range cases {
		got := PanelView(np, "", c.t, c.elapsed)
		if !got.NowPlaying.HasTrack || !got.NowPlaying.Track.HasProgress || got.NowPlaying.Track.Progress != c.want {
			t.Errorf("%s: %+v, want progress %v", c.name, got.NowPlaying, c.want)
		}
	}
	if got := PanelView(np, "", &Track{Status: "playing"}, 5); got.NowPlaying.Track.HasProgress {
		t.Errorf("no length: %+v", got.NowPlaying)
	}
	if got := PanelView(np, "", nil, 0); got != (view.Panel{Kind: view.PanelNowPlaying}) {
		t.Errorf("no player: %+v", got)
	}
}
