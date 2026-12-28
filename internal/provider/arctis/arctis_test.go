package arctis

import (
	"bufio"
	"bytes"
	"context"
	"encoding/hex"
	"errors"
	"io"
	"io/fs"
	"os"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"testing/fstest"
	"time"

	"github.com/danielbodart/tally/internal/clock"
	"github.com/danielbodart/tally/internal/provider"
	"github.com/danielbodart/tally/internal/retry"
)

// wait is the longest real time that a test waits for a goroutine.
const wait = 5 * time.Second

func st(connected bool, bat int, ch provider.Charge, m provider.MicSwitch, bt bool) provider.HeadsetState {
	return provider.HeadsetState{Present: true, Connected: connected, Battery: bat, Charge: ch, Mic: m, Bluetooth: bt}
}

var off = st(false, -1, provider.ChargeUnknown, provider.MicUnknown, false)

func msg(s string) []byte {
	b, err := hex.DecodeString(strings.ReplaceAll(s, " ", ""))
	if err != nil {
		panic(err)
	}
	out := make([]byte, reportSize)
	copy(out, b)
	return out
}

func TestParse(t *testing.T) {
	on := func() tracker {
		tr := newTracker()
		tr.apply(msg("b0 03 03 42 03 64 64"))
		tr.apply(msg("52 01 00"))
		return tr
	}
	live := st(true, 66, provider.ChargeBattery, provider.MicLive, false)
	tests := []struct {
		name  string
		start tracker
		msg   string
		want  provider.HeadsetState
		again bool
	}{
		{"status connected", newTracker(), "b0 03 03 42 03 64 64", st(true, 66, provider.ChargeBattery, provider.MicUnknown, false), false},
		{"status charging", newTracker(), "b0 03 03 64 01", st(true, 100, provider.ChargeCharging, provider.MicUnknown, false), false},
		{"status plugged", newTracker(), "b0 03 03 64 02", st(true, 100, provider.ChargePlugged, provider.MicUnknown, false), false},
		{"status bad battery", newTracker(), "b0 03 03 ff 00", st(true, -1, provider.ChargeUnknown, provider.MicUnknown, false), false},
		{"status dongle only", on(), "b0 02 02 42 03 64 64", off, false},
		{"status searching", on(), "b0 01", off, false},
		{"status not paired", on(), "b0 00", off, false},
		{"mic muted", on(), "52 01 01", st(true, 66, provider.ChargeBattery, provider.MicMuted, false), false},
		{"mic live", on(), "52 01 00", live, false},
		{"mic off", on(), "52 ff ff", st(true, 66, provider.ChargeBattery, provider.MicUnknown, false), false},
		{"mode bluetooth", on(), "ab 01", known(st(true, 66, provider.ChargeBattery, provider.MicLive, true)), false},
		{"mode dongle", on(), "ab 00", known(live), false},
		{"bluetooth on", on(), "aa 01", known(st(true, 66, provider.ChargeBattery, provider.MicLive, true)), false},
		{"bluetooth off", on(), "aa 00", known(live), false},
		{"connection off", on(), "b9 02 02", off, false},
		{"connection on", newTracker(), "b9 03 02", st(true, -1, provider.ChargeUnknown, provider.MicUnknown, false), true},
		{"connection on again", on(), "b9 03 03", live, true},
		{"battery", on(), "b7 43", st(true, 67, provider.ChargeBattery, provider.MicLive, false), false},
		{"charge", on(), "bb 01", st(true, 66, provider.ChargeCharging, provider.MicLive, false), false},
		{"chatmix at the position of the status", on(), "45 64 64", live, false},
		{"chatmix moves", on(), "45 64 5c", withMix(live, 100, 92), false},
		{"chatmix to the other side", on(), "45 1d 64", withMix(live, 29, 100), false},
		{"chatmix out of range", on(), "45 65 64", live, false},
		{"chatmix while off", newTracker(), "45 64 5c", off, false},
		{"eq", on(), "a5 00 00 46 6c 61 74", live, false},
		{"eq bands", on(), "34 20 00 01 00 86 05", live, false},
		{"unknown", on(), "77 01 02", live, false},
		{"empty", on(), "", live, false},
		{"short status", newTracker(), "b0", off, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			tr := tc.start
			again := tr.apply(msg(tc.msg))
			if got := tr.state(); got != tc.want {
				t.Errorf("state = %+v, want %+v", got, tc.want)
			}
			if again != tc.again {
				t.Errorf("again = %v, want %v", again, tc.again)
			}
		})
	}
}

// known gives a state with the mode known.
func known(s provider.HeadsetState) provider.HeadsetState {
	s.ModeKnown = true
	return s
}

// The mode is known from an ab reply or an aa event, and a disconnect
// forgets it: at the next connect it is not known until the headset
// tells it again.
func TestTheModeIsKnownPerConnect(t *testing.T) {
	tr := newTracker()
	tr.apply(msg("b0 03 03 42 03 64 64"))
	if tr.state().ModeKnown {
		t.Fatal("known before ab")
	}
	tr.apply(msg("ab 01"))
	if s := tr.state(); !s.ModeKnown || !s.Bluetooth {
		t.Fatalf("after ab 01: %+v", s)
	}
	tr.apply(msg("b9 02 02"))
	tr.apply(msg("b9 03 02"))
	if s := tr.state(); s.ModeKnown || s.Bluetooth {
		t.Fatalf("after a reconnect: %+v", s)
	}
	tr.apply(msg("aa 00"))
	if s := tr.state(); !s.ModeKnown || s.Bluetooth {
		t.Fatalf("after aa 00: %+v", s)
	}
}

func withMix(s provider.HeadsetState, game, chat int) provider.HeadsetState {
	s.Mix = provider.ChatMix{Known: true, Game: game, Chat: chat}
	return s
}

// The dongle sends a 45 event at each connect of the headset, also when
// the wheel is not in ChatMix mode. It is not a move; the next one is.
func TestTheChatMixOfAConnectIsNotAMove(t *testing.T) {
	tr := newTracker()
	tr.apply(msg("b9 03 02"))
	tr.apply(msg("45 64 1f"))
	if got := tr.state().Mix; got.Known {
		t.Fatalf("the connect is a move: %+v", got)
	}
	// A later status with another position does not change the base.
	tr.apply(msg("b0 03 03 42 03 64 20"))
	tr.apply(msg("45 64 20"))
	if got := tr.state().Mix; got != (provider.ChatMix{Known: true, Game: 100, Chat: 32}) {
		t.Fatalf("the move: %+v", got)
	}
	// A disconnect forgets the position.
	tr.apply(msg("b9 02 02"))
	tr.apply(msg("b9 03 02"))
	tr.apply(msg("45 64 64"))
	if got := tr.state().Mix; got.Known {
		t.Errorf("after a connect again: %+v", got)
	}
}

func TestChatMixCommand(t *testing.T) {
	if q := query(cmdChatMix, 1); len(q) != 65 || q[0] != 0 || q[1] != 0x49 || q[2] != 1 || !bytes.Equal(q[3:], make([]byte, 62)) {
		t.Errorf("49 01 = % x", q)
	}
	x := startWith(t, provider.HeadsetOptions{ChatMix: true})
	cmd, ev := x.pair()
	got := writes(t, cmd, 4)
	if !bytes.Equal(got[0], query(cmdChatMix, 1)) {
		t.Errorf("the first write is % x, want 49 01", got[0])
	}
	wantQueries(t, got[1:])
	// The headset goes and comes: 49 01 again, then the queries.
	x.give(ev, msg("b9 02 02"))
	x.give(ev, msg("b9 03 02"))
	got = writes(t, cmd, 4)
	if !bytes.Equal(got[0], query(cmdChatMix, 1)) {
		t.Errorf("after the connect, the first write is % x, want 49 01", got[0])
	}
	wantQueries(t, got[1:])
	// The safety poll sends only the queries.
	x.clk.Advance(pollEvery)
	wantQueries(t, writes(t, cmd, 3))
	x.give(ev, msg("b7 42"))
	if len(cmd.wrote) != 0 {
		t.Errorf("%d more writes", len(cmd.wrote))
	}
}

// TestChatMixReplay replays two records of the wheel in ChatMix mode on
// Dan's headset: each 45 event with a new position is a move, and the
// last move is the position at the end.
func TestChatMixReplay(t *testing.T) {
	for _, name := range []string{"chatmix2.txt", "chatmix3.txt"} {
		t.Run(name, func(t *testing.T) {
			data, err := os.ReadFile("testdata/" + name)
			if err != nil {
				t.Fatal(err)
			}
			x := startWith(t, provider.HeadsetOptions{ChatMix: true})
			cmd, ev := x.pair()
			var got, want []provider.ChatMix
			var last provider.ChatMix
			base := false
			for _, line := range strings.Split(string(data), "\n") {
				fields := strings.Fields(line)
				if len(fields) < 3 || fields[1] == "OUT" {
					continue
				}
				node := cmd
				if fields[1] == "if5" {
					node = ev
				}
				m := msg(strings.Join(fields[2:], ""))
				switch {
				case m[0] == cmdStatus && !base:
					last, base = provider.ChatMix{Known: true, Game: int(m[5]), Chat: int(m[6])}, true
				case m[0] == evChatMix:
					p := provider.ChatMix{Known: true, Game: int(m[1]), Chat: int(m[2])}
					if p != last {
						want = append(want, p)
					}
					last = p
				}
				x.give(node, m)
				select {
				case s := <-x.out:
					if s.Mix.Known && (len(got) == 0 || got[len(got)-1] != s.Mix) {
						got = append(got, s.Mix)
					}
				default:
				}
			}
			if len(want) < 20 {
				t.Fatalf("only %d moves in the record", len(want))
			}
			if !slices.Equal(got, want) {
				t.Errorf("moves\n %v\nwant\n %v", got, want)
			}
		})
	}
}

func TestMicWhileOffShowsUnknown(t *testing.T) {
	tr := newTracker()
	tr.apply(msg("52 01 01"))
	if got := tr.state(); got != off {
		t.Errorf("state = %+v, want %+v", got, off)
	}
}

func TestQueryBytes(t *testing.T) {
	for _, c := range queries {
		q := query(c)
		if len(q) != 65 || q[0] != 0 || q[1] != c || !bytes.Equal(q[2:], make([]byte, 63)) {
			t.Errorf("query(%02x) = % x", c, q)
		}
	}
}

// uevent gives a uevent file of a HID node.
func uevent(id, phys string) *fstest.MapFile {
	return &fstest.MapFile{Data: []byte("DRIVER=hid-generic\nHID_ID=" + id + "\nHID_NAME=x\nHID_PHYS=" + phys + "\nHID_UNIQ=\n")}
}

const dongle = "0003:00001038:0000226D"

func dongleFS() fstest.MapFS {
	return fstest.MapFS{
		"hidraw2/device/uevent": uevent("0003:0000046D:0000C52B", "usb-0000:00:14.0-3/input3"),
		"hidraw4/device/uevent": uevent(dongle, "usb-0000:00:14.0-5/input3"),
		"hidraw5/device/uevent": uevent(dongle, "usb-0000:00:14.0-5/input4"),
		"hidraw6/device/uevent": uevent(dongle, "usb-0000:00:14.0-5/input5"),
		"hidraw7/device/uevent": uevent("0003:0000046D:0000C52B", "usb-0000:00:14.0-3/input5"),
	}
}

func TestFind(t *testing.T) {
	tests := []struct {
		name    string
		sys     fstest.MapFS
		cmd, ev string
		ok      bool
	}{
		{"dongle", dongleFS(), "/dev/hidraw4", "/dev/hidraw6", true},
		{"lower case", fstest.MapFS{
			"hidraw10/device/uevent": uevent("0003:00001038:0000226d", "usb-1/input5"),
			"hidraw9/device/uevent":  uevent("0003:00001038:0000226d", "usb-1/input3"),
		}, "/dev/hidraw9", "/dev/hidraw10", true},
		{"no events node", fstest.MapFS{
			"hidraw4/device/uevent": uevent(dongle, "usb-1/input3"),
			"hidraw5/device/uevent": uevent(dongle, "usb-1/input4"),
		}, "", "", false},
		{"two dongles", fstest.MapFS{
			"hidraw3/device/uevent":  uevent(dongle, "usb-2/input5"),
			"hidraw11/device/uevent": uevent(dongle, "usb-1/input5"),
			"hidraw12/device/uevent": uevent(dongle, "usb-1/input3"),
			"hidraw4/device/uevent":  uevent(dongle, "usb-2/input3"),
		}, "/dev/hidraw4", "/dev/hidraw3", true},
		{"other devices only", fstest.MapFS{
			"hidraw2/device/uevent": uevent("0003:0000046D:0000C52B", "usb-1/input3"),
			"hidraw3/device/uevent": uevent("0003:0000046D:0000C52B", "usb-1/input5"),
		}, "", "", false},
		{"empty", fstest.MapFS{}, "", "", false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			cmd, ev, ok := find(tc.sys, "/dev")
			if cmd != tc.cmd || ev != tc.ev || ok != tc.ok {
				t.Errorf("find = %q, %q, %v; want %q, %q, %v", cmd, ev, ok, tc.cmd, tc.ev, tc.ok)
			}
		})
	}
}

// fakeNode is a hidraw node. reads feeds Read, fail makes Read fail, and
// wrote gets each write.
type fakeNode struct {
	reads  chan []byte
	fail   chan error
	wrote  chan []byte
	closed chan struct{}
	once   sync.Once
	// werr, when it is set, is the error of each write.
	werr atomic.Pointer[error]
}

func newFakeNode() *fakeNode {
	return &fakeNode{
		reads:  make(chan []byte),
		fail:   make(chan error, 1),
		wrote:  make(chan []byte, 256),
		closed: make(chan struct{}),
	}
}

func (n *fakeNode) Read(p []byte) (int, error) {
	select {
	case b := <-n.reads:
		return copy(p, b), nil
	case err := <-n.fail:
		return 0, err
	case <-n.closed:
		return 0, os.ErrClosed
	}
}

func (n *fakeNode) Write(p []byte) (int, error) {
	select {
	case <-n.closed:
		return 0, os.ErrClosed
	default:
	}
	if err := n.werr.Load(); err != nil {
		return 0, *err
	}
	n.wrote <- append([]byte(nil), p...)
	return len(p), nil
}

func (n *fakeNode) Close() error {
	n.once.Do(func() { close(n.closed) })
	return nil
}

// feed gives one report to a node.
func (n *fakeNode) feed(t *testing.T, b []byte) {
	t.Helper()
	select {
	case n.reads <- b:
	case <-time.After(wait):
		t.Fatalf("nobody reads % x", b)
	}
}

type opened struct {
	node io.ReadWriteCloser
	err  error
}

// harness runs a Headset with fakes. Each open takes the next value of
// opens; calls gets the path of each open.
type harness struct {
	t     *testing.T
	clk   *clock.Fake
	out   <-chan provider.HeadsetState
	opens chan opened
	calls chan string
	seen  chan []byte
	mu    sync.Mutex
	logs  []string
}

func start(t *testing.T) *harness { return startWith(t, provider.HeadsetOptions{}) }

func startWith(t *testing.T, opts provider.HeadsetOptions) *harness {
	ctx, cancel := context.WithCancel(context.Background())
	x := &harness{
		t:     t,
		clk:   clock.NewFake(time.Date(2026, 12, 28, 7, 33, 42, 0, time.UTC)),
		opens: make(chan opened, 16),
		calls: make(chan string, 256),
		seen:  make(chan []byte, 256),
	}
	h := &Headset{
		Log: func(s string) {
			x.mu.Lock()
			x.logs = append(x.logs, s)
			x.mu.Unlock()
		},
		Clock: x.clk,
		sys:   dongleFS(),
		dev:   "/dev",
		open: func(path string, write bool) (io.ReadWriteCloser, error) {
			x.calls <- path
			select {
			case o := <-x.opens:
				return o.node, o.err
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		},
		seen: func(m []byte) { x.seen <- m },
	}
	x.out = h.Changes(ctx, opts)
	t.Cleanup(func() {
		cancel()
		for range x.out {
		}
	})
	return x
}

// pair makes the next open give a new pair of nodes.
func (x *harness) pair() (cmd, ev *fakeNode) {
	cmd, ev = newFakeNode(), newFakeNode()
	x.opens <- opened{node: cmd}
	x.opens <- opened{node: ev}
	return cmd, ev
}

func (x *harness) next() provider.HeadsetState {
	x.t.Helper()
	select {
	case s := <-x.out:
		return s
	case <-time.After(wait):
		x.t.Fatal("no state")
		return provider.HeadsetState{}
	}
}

// give feeds a report and waits until the session applied it.
func (x *harness) give(n *fakeNode, b []byte) {
	x.t.Helper()
	n.feed(x.t, b)
	select {
	case <-x.seen:
	case <-time.After(wait):
		x.t.Fatalf("session did not apply % x", b)
	}
}

// pending waits until the fake clock has n timers.
func (x *harness) pending(n int) {
	x.t.Helper()
	end := time.Now().Add(wait)
	for x.clk.Pending() != n {
		if time.Now().After(end) {
			x.t.Fatalf("pending timers = %d, want %d", x.clk.Pending(), n)
		}
		time.Sleep(time.Millisecond)
	}
}

func (x *harness) logged() []string {
	x.mu.Lock()
	defer x.mu.Unlock()
	return append([]string(nil), x.logs...)
}

// writes takes n writes of a node.
func writes(t *testing.T, n *fakeNode, count int) [][]byte {
	t.Helper()
	var out [][]byte
	for range count {
		select {
		case b := <-n.wrote:
			out = append(out, b)
		case <-time.After(wait):
			t.Fatalf("got %d writes, want %d", len(out), count)
		}
	}
	return out
}

func wantQueries(t *testing.T, got [][]byte) {
	t.Helper()
	for i, b := range got {
		if want := query(queries[i%len(queries)]); !bytes.Equal(b, want) {
			t.Errorf("write %d = % x, want % x", i, b, want)
		}
	}
}

func TestReplay(t *testing.T) {
	f, err := os.Open("testdata/watch.txt")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	x := start(t)
	cmd, ev := x.pair()
	var got []provider.HeadsetState
	s := bufio.NewScanner(f)
	for s.Scan() {
		fields := strings.Fields(s.Text())
		node := cmd
		if fields[2] == "if5" {
			node = ev
		}
		x.give(node, msg(strings.Join(fields[3:], "")))
		select {
		case st := <-x.out:
			got = append(got, st)
		default:
		}
	}
	battery := provider.ChargeBattery
	want := []provider.HeadsetState{
		st(true, 66, battery, provider.MicLive, false),
		st(true, 66, battery, provider.MicMuted, false),
		st(true, 66, battery, provider.MicLive, false),
		off,
		st(true, 66, battery, provider.MicUnknown, false),
		st(true, 67, battery, provider.MicUnknown, false),
		st(true, 67, battery, provider.MicLive, false),
		known(st(true, 67, battery, provider.MicLive, true)),
		known(st(true, 67, battery, provider.MicLive, false)),
		known(st(true, 66, battery, provider.MicLive, false)),
	}
	if len(got) != len(want) {
		t.Fatalf("got %d states, want %d:\n%+v", len(got), len(want), got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("state %d = %+v, want %+v", i, got[i], want[i])
		}
	}
	if len(ev.wrote) != 0 {
		t.Errorf("wrote %d reports to the events node", len(ev.wrote))
	}
	n := len(cmd.wrote)
	wantQueries(t, writes(t, cmd, n))
	// The open, and the two b9 03 events.
	if n != 9 {
		t.Errorf("wrote %d queries, want 9", n)
	}
}

func TestQueries(t *testing.T) {
	x := start(t)
	cmd, ev := x.pair()
	wantQueries(t, writes(t, cmd, 3))
	// The headset goes: no queries.
	x.give(ev, msg("b9 02 02"))
	x.give(ev, msg("b7 43"))
	if len(cmd.wrote) != 0 {
		t.Fatalf("wrote %d after b9 02", len(cmd.wrote))
	}
	// The headset comes: the queries again.
	x.give(ev, msg("b9 03 02"))
	x.give(ev, msg("b7 43"))
	if len(cmd.wrote) != 3 {
		t.Fatalf("wrote %d after b9 03, want 3", len(cmd.wrote))
	}
	wantQueries(t, writes(t, cmd, 3))
	// The safety poll.
	x.clk.Advance(pollEvery)
	wantQueries(t, writes(t, cmd, 3))
	x.give(ev, msg("b7 42"))
	if len(cmd.wrote) != 0 || len(ev.wrote) != 0 {
		t.Errorf("more writes: %d, %d", len(cmd.wrote), len(ev.wrote))
	}
}

func TestSettleWithoutReplies(t *testing.T) {
	x := start(t)
	x.pair()
	select {
	case s := <-x.out:
		t.Fatalf("state %+v before the replies", s)
	case <-time.After(20 * time.Millisecond):
	}
	x.pending(2) // the poll and the settle timer
	x.clk.Advance(settleWait)
	if got := x.next(); got != off {
		t.Errorf("state = %+v, want %+v", got, off)
	}
}

func TestUnplugReplug(t *testing.T) {
	x := start(t)
	cmd, ev := x.pair()
	x.give(cmd, msg("b0 03 03 42 03 64 64"))
	x.give(cmd, msg("52 01 00"))
	live := st(true, 66, provider.ChargeBattery, provider.MicLive, false)
	if got := x.next(); got != live {
		t.Fatalf("state = %+v, want %+v", got, live)
	}
	ev.fail <- syscall.EIO
	if got := x.next(); got != absent {
		t.Fatalf("state = %+v, want %+v", got, absent)
	}
	x.pending(1)
	cmd2, _ := x.pair()
	x.clk.Advance(retry.First)
	x.give(cmd2, msg("b0 03 03 42 03 64 64"))
	x.give(cmd2, msg("52 01 01"))
	muted := st(true, 66, provider.ChargeBattery, provider.MicMuted, false)
	if got := x.next(); got != muted {
		t.Fatalf("state = %+v, want %+v", got, muted)
	}
	want := []string{
		"arctis: the headset dongle is open",
		"arctis: the headset dongle went: input/output error",
		"arctis: the headset dongle is open",
	}
	if got := x.logged(); strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("logs = %q, want %q", got, want)
	}
}

func TestWriteErrorEndsSession(t *testing.T) {
	x := start(t)
	cmd, _ := x.pair()
	writes(t, cmd, 3)
	gone := error(syscall.ENODEV)
	cmd.werr.Store(&gone)
	// The settle timer sends the open state, then the poll fails.
	x.clk.Advance(settleWait)
	if got := x.next(); got != off {
		t.Fatalf("state = %+v, want %+v", got, off)
	}
	x.clk.Advance(pollEvery - settleWait)
	if got := x.next(); got != absent {
		t.Fatalf("state = %+v, want %+v", got, absent)
	}
}

func TestPermissionLogsOnce(t *testing.T) {
	x := start(t)
	denied := &fs.PathError{Op: "open", Path: "/dev/hidraw4", Err: syscall.EACCES}
	for i := range 5 {
		x.opens <- opened{err: denied}
		if p := <-x.calls; p != "/dev/hidraw4" {
			t.Fatalf("opened %q", p)
		}
		if i == 0 {
			if got := x.next(); got != absent {
				t.Fatalf("state = %+v, want %+v", got, absent)
			}
		}
		x.pending(1)
		x.clk.Advance(30 * time.Second)
	}
	want := "arctis: cannot open /dev/hidraw4: permission denied; the headset features are off. Add the udev rule of the README."
	if got := x.logged(); len(got) != 1 || got[0] != want {
		t.Errorf("logs = %q, want one line %q", got, want)
	}
	select {
	case s := <-x.out:
		t.Errorf("more states: %+v", s)
	default:
	}
}

func TestOtherOpenErrorLogsOnChange(t *testing.T) {
	x := start(t)
	for _, err := range []error{errors.New("busy"), errors.New("busy"), errors.New("gone")} {
		x.opens <- opened{err: err}
		<-x.calls
		x.pending(1)
		x.clk.Advance(30 * time.Second)
	}
	want := []string{"arctis: cannot open the headset dongle: busy", "arctis: cannot open the headset dongle: gone"}
	if got := x.logged(); strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("logs = %q, want %q", got, want)
	}
}

func TestNoDongle(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	clk := clock.NewFake(time.Now())
	var logs []string
	h := &Headset{Log: func(s string) { logs = append(logs, s) }, Clock: clk, sys: fstest.MapFS{}}
	out := h.Changes(ctx, provider.HeadsetOptions{})
	if got := <-out; got != absent {
		t.Errorf("state = %+v, want %+v", got, absent)
	}
	clk.Advance(time.Minute)
	cancel()
	for range out {
	}
	if len(logs) != 0 {
		t.Errorf("logs = %q", logs)
	}
}
