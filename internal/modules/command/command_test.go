package command_test

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/danielbodart/tally/internal/core"
	"github.com/danielbodart/tally/internal/module"
	"github.com/danielbodart/tally/internal/module/modtest"
	"github.com/danielbodart/tally/internal/modules/command"
	"github.com/danielbodart/tally/internal/state"
)

var t0 = time.Date(2026, 12, 27, 12, 0, 0, 0, time.UTC)

// runs is a fake Run: it answers by the argv as a shell shows it, and
// can hold a command until the test lets it go (see release).
type runs struct {
	mu      sync.Mutex
	h       *modtest.Host
	calls   []string
	answers map[string]command.Output
	hold    chan struct{}
	// held gets the unpark of each held command.
	held chan func()
}

func (r *runs) run(argv []string) command.Output {
	cmd := core.Show(argv)
	r.mu.Lock()
	r.calls = append(r.calls, cmd)
	hold := r.hold
	out, ok := r.answers[cmd]
	r.mu.Unlock()
	if hold != nil {
		r.held <- r.h.Park()
		<-hold
	}
	if !ok {
		return command.Output{Code: 127, Stderr: "not found"}
	}
	return out
}

// holdAll makes each command wait for a release.
func (r *runs) holdAll() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.hold = make(chan struct{})
	r.held = make(chan func(), 16)
}

// release lets one held command go. The unpark comes first, so a
// Settle after it waits for the command and its emit.
func (r *runs) release() {
	(<-r.held)()
	r.hold <- struct{}{}
}

func (r *runs) took() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := r.calls
	r.calls = nil
	return out
}

func mount(t *testing.T, answers map[string]command.Output) (*modtest.Host, *runs) {
	h := modtest.New(t0)
	t.Cleanup(h.Close)
	r := &runs{h: h, answers: answers}
	h.Mount(command.New(command.Options{Run: r.run}), nil)
	return h, r
}

// The exec action runs a command; its result has the command as its
// name, the code, stderr and the output as its state.
func TestExecAction(t *testing.T) {
	h, r := mount(t, map[string]command.Output{
		"audio-switch 'Arctis Nova 3X'": {Code: 1, Stdout: "live\nlevel=3\n", Stderr: "a\nno sink\n"},
	})
	res := h.Run(core.ExecRef([]string{"audio-switch", "Arctis Nova 3X"}))
	if res.Name != "audio-switch 'Arctis Nova 3X'" || res.Code != 1 || res.Stderr != "a\nno sink\n" || res.State == nil || !res.State.Equal(state.New("live", "level", "3")) {
		t.Errorf("result %+v", res)
	}
	if got := r.took(); !slices.Equal(got, []string{"audio-switch 'Arctis Nova 3X'"}) {
		t.Errorf("ran %v", got)
	}
	if res := h.Run(core.ExecRef(nil)); res.Code != 127 {
		t.Errorf("no command: %+v", res)
	}
}

// The exec source runs at the open and at each refresh. A failure
// reports before the emit, and emits the default state.
func TestExecSource(t *testing.T) {
	h, r := mount(t, map[string]command.Output{
		"status": {Stdout: "live\nlevel=16\n"},
		"broken": {Code: 2, Stdout: "half\n", Stderr: "bad\n"},
	})
	var got []string
	ref := core.SourceRef{Name: command.ExecSource, Args: []string{"status"}}
	bad := core.SourceRef{Name: command.ExecSource, Args: []string{"broken"}}
	h.OnLoop(func() {
		h.Watch(ref, func(s state.State) { got = append(got, s.Name+" "+s.Values["level"]) })
		h.Watch(bad, func(s state.State) { got = append(got, "bad "+s.Name+" "+strconv.Itoa(len(s.Values))) })
	})
	slices.Sort(got)
	if !slices.Equal(got, []string{"bad  0", "live 16"}) {
		t.Errorf("got %q", got)
	}
	var reports []core.Result
	h.OnLoop(func() { reports = append(h.Reports(ref), h.Reports(bad)...) })
	if len(reports) != 2 || reports[0].Code != 0 || reports[1].Code != 2 || reports[1].Name != "broken" || reports[1].Stderr != "bad\n" {
		t.Errorf("reports %+v", reports)
	}
	r.took()
	done := false
	h.OnLoop(func() {
		h.RefreshSource(ref, func() {
			done = true
			if len(got) != 3 {
				t.Errorf("done before the emit: %q", got)
			}
		})
	})
	if !done || !slices.Equal(r.took(), []string{"status"}) {
		t.Errorf("done %v", done)
	}
}

// Refreshes while the status runs give one more run, not many.
func TestExecSourceRefreshesMerge(t *testing.T) {
	h, r := mount(t, map[string]command.Output{"status": {Stdout: "x"}})
	r.holdAll()
	ref := core.SourceRef{Name: command.ExecSource, Args: []string{"status"}}
	emits := 0
	h.OnLoop(func() { h.Watch(ref, func(state.State) { emits++ }) })
	h.OnLoop(func() {
		h.RefreshSource(ref, nil)
		h.RefreshSource(ref, nil)
		h.RefreshSource(ref, nil)
	})
	r.release()
	h.Settle()
	r.release()
	h.Settle()
	if got := r.took(); len(got) != 2 || emits != 2 {
		t.Errorf("ran %v, %d emits", got, emits)
	}
}

// The close of the source does not kill a command that runs: its
// result comes, and the engine drops it.
func TestExecSourceCloseDoesNotKill(t *testing.T) {
	h, r := mount(t, map[string]command.Output{"slow": {Stdout: "x"}})
	r.holdAll()
	ref := core.SourceRef{Name: command.ExecSource, Args: []string{"slow"}}
	h.OnLoop(func() { h.Watch(ref, func(state.State) {}) })
	h.OnLoop(func() { h.CloseSource(ref) })
	r.release()
	h.Settle()
	if got := r.took(); !slices.Equal(got, []string{"slow"}) {
		t.Errorf("ran %v", got)
	}
}

// The follow source emits 50 ms after the last line of a burst, and its
// close ends the command.
func TestFollowSource(t *testing.T) {
	h := modtest.New(t0)
	t.Cleanup(h.Close)
	lines := make(chan struct{})
	var mu sync.Mutex
	var ctx context.Context
	var argv []string
	h.Mount(command.New(command.Options{Lines: func(c context.Context, a []string) <-chan struct{} {
		mu.Lock()
		defer mu.Unlock()
		ctx, argv = c, a
		// The lines end with ctx, as the follower's.
		go func() {
			<-c.Done()
			close(lines)
		}()
		return lines
	}}), nil)
	ref := core.SourceRef{Name: command.FollowSource, Args: []string{"pactl", "subscribe"}}
	emits := 0
	h.OnLoop(func() { h.Watch(ref, func(state.State) { emits++ }) })
	mu.Lock()
	if strings.Join(argv, " ") != "pactl subscribe" {
		t.Errorf("argv %v", argv)
	}
	mu.Unlock()
	for range 3 {
		before := h.TimersSet()
		lines <- struct{}{}
		// The reader sets the debounce timer again after it took the
		// line: wait for it.
		for h.TimersSet() == before {
			<-yield()
		}
		h.Advance(20 * time.Millisecond)
	}
	if emits != 0 {
		t.Errorf("%d emits within the burst", emits)
	}
	h.Advance(30 * time.Millisecond)
	if emits != 1 {
		t.Errorf("%d emits after the burst, want 1", emits)
	}
	h.OnLoop(func() { h.CloseSource(ref) })
	mu.Lock()
	c := ctx
	mu.Unlock()
	<-c.Done()
}

// yield gives a channel that closes soon, so a loop that waits for a
// state lets the other goroutines run, with no wait for time.
func yield() <-chan struct{} {
	done := make(chan struct{})
	go close(done)
	return done
}

// Parse reads the one output rule: line 1 is the name, later key=value
// lines are fields; a line 1 with "=" is a field, and "state" names.
func TestParse(t *testing.T) {
	for _, c := range []struct {
		out  string
		want state.State
	}{
		{"", state.State{}},
		{"\n", state.State{}},
		{"live\n", state.New("live")},
		{"  Arctis Nova 3X live  \n", state.New("Arctis Nova 3X live")},
		{"live\nlevel=88\n", state.New("live", "level", "88")},
		{"live\r\nlevel = 88 \r\n", state.New("live", "level", "88")},
		{"muted\nnoise\nlevel=4\n=x\nurl=a=b\n", state.New("muted", "level", "4", "url", "a=b")},
		{"position=-20\n", state.New("", "position", "-20")},
		{"level=3\nstate=on\n", state.New("on", "level", "3", "state", "on")},
		{"live 88\n", state.New("live 88")},
	} {
		if got := command.Parse(c.out); !got.Equal(c.want) {
			t.Errorf("Parse(%q) = %+v, want %+v", c.out, got, c.want)
		}
	}
}

// The module runs a status command once for `tally render --live`. A
// failed command gives the default state. It reads no other source.
func TestReader(t *testing.T) {
	run := func(argv []string) command.Output {
		if argv[0] == "fail" {
			return command.Output{Code: 1, Stdout: "live\n"}
		}
		return command.Output{Stdout: "live\nlevel=16\n"}
	}
	m := command.New(command.Options{Run: run}).(module.Reader)
	s, ok := m.Read(context.Background(), nil, core.SourceRef{Name: command.ExecSource, Args: []string{"status"}})
	if !ok || !s.Equal(state.New("live", "level", "16")) {
		t.Errorf("read: %+v %v", s, ok)
	}
	if s, ok := m.Read(context.Background(), nil, core.SourceRef{Name: command.ExecSource, Args: []string{"fail"}}); !ok || !s.Equal(state.State{}) {
		t.Errorf("failed: %+v %v", s, ok)
	}
	if _, ok := m.Read(context.Background(), nil, core.SourceRef{Name: command.FollowSource, Args: []string{"x"}}); ok {
		t.Error("read the follow source")
	}
}
