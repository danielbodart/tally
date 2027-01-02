package radio

import (
	"context"
	"encoding/binary"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/danielbodart/tally/clock"
	"github.com/danielbodart/tally/driver/harmonyrf"
	"github.com/danielbodart/tally/internal/config"
	"github.com/danielbodart/tally/internal/player/link"
	"github.com/danielbodart/tally/internal/player/secure"
	"github.com/danielbodart/tally/internal/player/wire"
)

// typeTest is the first byte of a message of the tool on the radio. It is
// encrypted, as each frame of the session. Package wire does not use it.
const typeTest = 0x70

// The messages of the tool and of remote/src/radio.zig. On the cable they
// are 28 bytes with headerTool, which no frame of the session has.
// A message to the remote is the operation, a number of 16 bits, and for
// opBurst the id of the request.
const (
	opStatus = 1 // tell the state
	opPair   = 2 // look for a dongle; only over the cable
	opClear  = 3 // forget the pairing; only over the cable
	opPing   = 4 // answer with the same number
	opBurst  = 5 // send that many frames
	opFlood  = 6 // count this frame
	opCount  = 7 // tell the count
	// opSilence with a number: be silent for that many ms, then call until
	// tally answers. With 0, it is that answer, and the count of the status
	// is how many ms the calls took.
	opSilence = 8
)

// The states of the radio of the remote.
const (
	radioNone = iota
	radioUnknown
	radioUnpaired
	radioPairing
	radioPaired
	radioFailed
)

// echo is an answer of the remote over the radio.
type echo struct {
	op            byte
	number, count uint16
}

func parseEcho(f []byte) (e echo, ok bool) {
	if len(f) != 5 {
		return e, false
	}
	return echo{f[0], binary.LittleEndian.Uint16(f[1:]), binary.LittleEndian.Uint16(f[3:])}, true
}

// status is an answer of the remote over the cable.
type status struct {
	op       byte
	number   uint16
	state    byte
	slot     byte
	hub, own [4]byte
	count    uint16
}

func parseStatus(f []byte) (s status, ok bool) {
	if len(f) != 16 {
		return s, false
	}
	return status{f[0], binary.LittleEndian.Uint16(f[1:]), f[3], f[4], [4]byte(f[6:]), [4]byte(f[10:]),
		binary.LittleEndian.Uint16(f[14:])}, true
}

func request(op byte, number uint16, more ...byte) []byte {
	return append([]byte{op, byte(number), byte(number >> 8)}, more...)
}

// call sends a request over the cable, which can be out.
func (t *tool) call(op byte) {
	b, _ := pack(request(op, 0), true) // it always fits
	_, _ = t.cable.Write(b[:])
}

const (
	pings  = 200
	frames = 500
	// inside is how many frames of the test wait for the remote.
	inside = 16
	// rounds is how often the tool lets the radios lose each other for quiet:
	// the dongle looks for the remote after 1.5 s.
	rounds = 5
	quiet  = 2 * time.Second
	// assumed is the time for a frame that docs/harmony-remote.md uses.
	assumed = 4 * time.Millisecond
)

const toolUsage = `usage: tally radio --check | --surface NAME [--replace]
  Checks the RF dongle, pairs the remote with it if necessary, and measures
  the radio. Stop tally first: only one program can use the dongle. The
  program of tally must run on the remote. Pairing needs the USB cable.
  --surface NAME  the remote in "surfaces" of the config. The test uses its
                  key; over the cable, a new remote gets one
  --check         only look: do not pair and do not measure
  --replace       pair also if the remote belongs to a Harmony Hub now;
                  the remote then forgets that Hub
  --port NODE     the dongle, such as /dev/hidraw3 (default: the first one)
  --listen ADDR   the address of tally on the cable (default ` + config.DefaultListen + `)
  --remote ADDR   the address of the remote on the cable (default ` + config.DefaultRemote + `)`

// tool is one run of `tally radio`.
type tool struct {
	dongle  *harmonyrf.Dongle
	cable   *net.UDPConn      // nil if it is not there
	replies chan status       // over the cable
	frames  chan secure.Frame // of the session, over the cable
	sealed  *secure.Carrier
	tests   chan []byte // what the remote answers, without typeTest
	print   func(string)
	replace bool
	slot    byte
}

// Command runs `tally radio` with the arguments after "radio". store gives
// the key of a surface.
func Command(args []string, store func(surface string) secure.Store, print func(string)) error {
	f := flag.NewFlagSet("radio", flag.ContinueOnError)
	f.SetOutput(io.Discard)
	check := f.Bool("check", false, "")
	surface := f.String("surface", "", "")
	replace := f.Bool("replace", false, "")
	port := f.String("port", "", "")
	listen := f.String("listen", config.DefaultListen, "")
	remote := f.String("remote", config.DefaultRemote, "")
	err := f.Parse(args)
	if err == nil && f.NArg() > 0 {
		err = fmt.Errorf("unknown argument %q", f.Arg(0))
	}
	if err == nil && !*check && *surface == "" {
		err = errors.New("--surface is not there")
	}
	if err != nil {
		print(toolUsage)
		return err
	}
	t := &tool{print: print, replace: *replace}
	if err := t.open(*port); err != nil {
		return err
	}
	defer t.dongle.Close()
	t.connect(*listen, *remote)
	if t.cable != nil {
		defer t.cable.Close()
	}
	paired, err := t.look()
	if err != nil || *check {
		return err
	}
	if !paired {
		if err := t.pair(); err != nil {
			return err
		}
	}
	t.sealed = secure.New(t.bench(), store(*surface), clock.Real(), func(s string) { t.say("link: %s", s) })
	defer t.sealed.Close()
	t.tests = make(chan []byte, 2*frames)
	go t.hear()
	return t.measure()
}

// hear always reads, because the handshake waits for it. It answers what the
// link of the remote says, so that the remote stays connected.
func (t *tool) hear() {
	defer close(t.tests)
	for f := range t.sealed.Receive() {
		if len(f) > 3 && f[0] == typeTest {
			select {
			case t.tests <- f[1:]:
			default:
			}
			continue
		}
		switch _, m, _ := wire.Decode(f); m := m.(type) {
		case wire.Hello:
			_ = t.sealed.Send(wire.Encode(1, wire.Ack{Next: m.First}))
		case wire.Event:
			_ = t.sealed.Send(wire.Encode(1, wire.Ack{Next: link.After(m.Seq)}))
		}
	}
}

// bench is the carrier below the encryption. The remote can start its
// handshake over the cable or the radio, but tally sends only over the radio.
type bench struct {
	base
	t *tool
}

func (t *tool) bench() secure.Below {
	b, air := &bench{t: t}, t.dongle.Frames()
	b.start(func(ctx context.Context) {
		for {
			select {
			case <-ctx.Done():
				return
			case f := <-t.frames:
				b.give(f)
			case f, ok := <-air:
				if !ok {
					return
				}
				if data, tool := unpack(f.Data); f.Slot == t.slot && len(data) > 0 && !tool {
					b.give(secure.Frame{Bytes: data, Reply: b.Send})
				}
			}
		}
	})
	return b
}

func (b *bench) Send(frame []byte) error { return sendTo(b.t.dongle, b.t.slot, frame) }

func (t *tool) say(format string, a ...any) { t.print(fmt.Sprintf(format, a...)) }

// open opens the dongle and tells what it is.
func (t *tool) open(port string) error {
	for _, n := range harmonyrf.List() {
		if port != "" && port != n.Path {
			continue
		}
		version := "not known: it has no console"
		if n.Console != "" {
			v, err := harmonyrf.Firmware(n.Console)
			if version = v; err != nil {
				version = "not known: " + err.Error()
			}
		}
		t.say("dongle: %s, firmware %s", n.Path, version)
		port = n.Path
		break
	}
	p, err := harmonyrf.Open(port)
	switch {
	case errors.Is(err, harmonyrf.ErrNotFound):
		return errors.New("no dongle: is it in a USB port, with the firmware of Harmony-NG (USB id cafe:4012)?")
	case errors.Is(err, harmonyrf.ErrBusy):
		return errors.New("another program uses the dongle: stop tally first")
	case err != nil:
		return err
	}
	if t.dongle, err = harmonyrf.Start(p, clock.Real()); err != nil {
		p.Close()
		return err
	}
	return nil
}

// connect opens the cable. The remote answers only to the address of tally.
func (t *tool) connect(listen, remote string) {
	from, err1 := net.ResolveUDPAddr("udp", listen)
	to, err2 := net.ResolveUDPAddr("udp", remote)
	if err := errors.Join(err1, err2); err != nil {
		t.say("cable: %v", err)
		return
	}
	c, err := net.DialUDP("udp", from, to)
	if err != nil {
		t.say("cable: not there, or tally still runs (%v)", err)
		return
	}
	t.cable, t.replies, t.frames = c, make(chan status, 16), make(chan secure.Frame, 16)
	go t.read(c)
}

// read takes what comes over the cable, until it closes.
func (t *tool) read(c *net.UDPConn) {
	b := make([]byte, 64)
	for {
		n, err := c.Read(b)
		if errors.Is(err, net.ErrClosed) {
			return
		}
		if err != nil {
			time.Sleep(100 * time.Millisecond) // the program does not listen now
			continue
		}
		if n == harmonyrf.FrameSize {
			f, tool := unpack([harmonyrf.FrameSize]byte(b))
			if s, ok := parseStatus(f); ok && tool {
				select {
				case t.replies <- s:
				default:
				}
			}
		} else if n <= link.MaxFrame {
			f := secure.Frame{Bytes: slices.Clone(b[:n]), Cable: c.RemoteAddr().String(), Reply: func(b []byte) error {
				_, err := c.Write(b)
				return err
			}}
			select {
			case t.frames <- f:
			default:
			}
		}
	}
}

// ask asks the remote over the cable.
func (t *tool) ask(op byte) (status, error) {
	if t.cable == nil {
		return status{}, errors.New("the cable is not there")
	}
	for range 10 {
		t.call(op)
		for late := time.After(300 * time.Millisecond); ; {
			select {
			case s := <-t.replies:
				if s.op == op {
					return s, nil
				}
				continue
			case <-late:
			}
			break
		}
	}
	return status{}, errors.New("the remote does not answer over the cable: is it awake, and does the program of this tally run on it?")
}

// look tells what both sides know, and if they know each other.
func (t *tool) look() (paired bool, err error) {
	own, err := t.dongle.Address()
	if err != nil {
		return false, err
	}
	remotes, err := t.dongle.Remotes()
	if err != nil {
		return false, err
	}
	t.say("dongle: address %x, %d of %d places used", own, len(remotes), harmonyrf.Slots)
	for _, r := range remotes {
		t.say("dongle: place %d has the remote %x %q", r.Slot, r.Address, r.Name)
	}
	// The first question starts the radio of the remote.
	s, err := t.until(5*time.Second, func(s status) bool { return s.state != radioNone && s.state != radioUnknown })
	if err != nil && s.op == 0 {
		t.say("remote: %v", err)
		if len(remotes) == 1 {
			t.say("remote: the dongle has one remote, so this can go on over the radio")
			t.slot = remotes[0].Slot
			return true, nil
		}
		return false, errors.New("cannot tell if the remote is paired: connect its cable")
	}
	switch {
	case s.state == radioNone:
		return false, errors.New("the program on the remote cannot open its radio, /dev/rfspi")
	case s.state == radioUnknown:
		return false, errors.New("the radio of the remote does not tell its pairing: try again, then start the remote again")
	case s.hub == [4]byte{}:
		t.say("remote: address %x, not paired", s.own)
		return false, nil
	case s.hub != own:
		t.say("remote: address %x, PAIRED WITH ANOTHER HUB, %x", s.own, s.hub)
		return false, nil
	}
	t.say("remote: address %x, paired with this dongle", s.own)
	// The remote always knows its place. The dongle can have lost it.
	i := slices.IndexFunc(remotes, func(r harmonyrf.Remote) bool { return r.Address == s.own })
	if i < 0 && len(remotes) == 1 {
		i = 0 // the dongle tells the address in another way than the remote
	}
	if i < 0 {
		t.say("dongle: it does not have this remote any more")
		return false, nil
	}
	t.slot = remotes[i].Slot
	return true, nil
}

// pair pairs the two over the cable.
func (t *tool) pair() error {
	own, err := t.dongle.Address()
	if err != nil {
		return err
	}
	s, err := t.ask(opStatus)
	if err != nil {
		return err
	}
	if s.hub != [4]byte{} {
		if s.hub != own && !t.replace {
			return errors.New("the remote belongs to another Hub, and nothing changed. To pair it with the dongle, use --replace: it then forgets that Hub")
		}
		t.say("pairing: the remote forgets %x", s.hub)
		if _, err := t.ask(opClear); err != nil {
			return err
		}
		if s, err = t.until(5*time.Second, func(s status) bool { return s.state == radioUnpaired }); err != nil {
			return fmt.Errorf("the remote does not forget its Hub: %w", err)
		}
	}
	remotes, err := t.dongle.Remotes()
	if err != nil {
		return err
	}
	used := len(remotes)
	for _, r := range remotes {
		if r.Address == s.own {
			t.say("pairing: the dongle forgets the old place %d of this remote", r.Slot)
			if err := t.dongle.Unpair(r.Slot); err != nil {
				return err
			}
			used--
		}
	}
	if used >= harmonyrf.Slots {
		return errors.New("the dongle has no free place")
	}
	t.say("pairing: up to 30 s. Keep the remote near the dongle")
	type result struct {
		slot byte
		err  error
	}
	done := make(chan result, 1)
	go func() {
		slot, err := t.dongle.Pair(30 * time.Second)
		done <- result{slot, err}
	}()
	time.Sleep(100 * time.Millisecond)
	if _, err := t.ask(opPair); err != nil {
		t.dongle.StopPairing()
		<-done
		return err
	}
	r := <-done
	if r.err != nil {
		return r.err
	}
	t.slot = r.slot
	if _, err := t.until(5*time.Second, func(s status) bool { return s.state == radioPaired && s.hub == own }); err != nil {
		return fmt.Errorf("the dongle has the remote in place %d, but the remote does not know it: %w", r.slot, err)
	}
	t.say("pairing: done, place %d", r.slot)
	return nil
}

// until asks over the cable until the state is ok.
func (t *tool) until(in time.Duration, ok func(status) bool) (status, error) {
	for end := time.Now().Add(in); ; time.Sleep(200 * time.Millisecond) {
		s, err := t.ask(opStatus)
		if err != nil || ok(s) {
			return s, err
		}
		if time.Now().After(end) {
			return s, fmt.Errorf("its state is %d", s.state)
		}
	}
}

// send sends an encrypted message of the test over the radio.
func (t *tool) send(b []byte) error { return t.sealed.Send(append([]byte{typeTest}, b...)) }

// next gives the next frame of the test, or false after a time.
func (t *tool) next(in time.Duration) ([]byte, bool, error) {
	select {
	case f, ok := <-t.tests:
		if !ok {
			return nil, false, errors.Join(errors.New("the dongle went away"), t.dongle.Err())
		}
		return f, true, nil
	case <-time.After(in):
		return nil, false, nil
	}
}

// ping sends one ping and waits for its answer.
func (t *tool) ping(op byte, number uint16, in time.Duration) (e echo, took time.Duration, ok bool, err error) {
	start := time.Now()
	if err := t.send(request(op, number)); err != nil && !errors.Is(err, harmonyrf.ErrFull) && !errors.Is(err, secure.ErrNoSession) {
		return e, 0, false, err
	}
	for {
		b, got, err := t.next(in - time.Since(start))
		if err != nil || !got {
			return e, 0, false, err
		}
		if e, ok := parseEcho(b); ok && e.op == op && e.number == number {
			return e, time.Since(start), true, nil
		}
	}
}

func (t *tool) count(number uint16) (uint16, error) {
	for range 20 {
		if s, _, ok, err := t.ping(opCount, number, 300*time.Millisecond); err != nil || ok {
			return s.count, err
		}
	}
	return 0, errors.New("the remote does not answer over the radio any more")
}

// measure measures the radio in both directions.
func (t *tool) measure() error {
	t.say("test: press a key on the remote if its display is off, and leave it on until the end")
	found := false
	for i := range uint16(120) {
		if t.cable != nil {
			t.call(opStatus) // the radio is silent while the cable is there
		}
		_, _, ok, err := t.ping(opPing, 0xff00+i, 500*time.Millisecond)
		if err != nil {
			return err
		}
		if found = ok; ok {
			break
		}
	}
	if !found {
		if errors.Is(t.send(request(opPing, 0)), secure.ErrNoSession) && t.cable == nil {
			t.say("link: no encrypted link. A remote without the key of this surface needs the cable once")
		}
		return fmt.Errorf("the remote does not answer over the radio in 60 s (%+v)", t.dongle.Stats())
	}
	if t.cable != nil {
		// The remote also asks over the cable, and bench answers only over the
		// radio. In the test of a silence it would get no answer, start a new
		// session, and refuse what the tool sends with the old one.
		t.cable.Close()
		t.cable = nil
	}

	var times []time.Duration
	for i := range uint16(pings) {
		_, took, ok, err := t.ping(opPing, i, 300*time.Millisecond)
		if err != nil {
			return err
		}
		if ok {
			times = append(times, took)
		}
	}
	if len(times) == 0 {
		return errors.New("the remote does not answer over the radio any more")
	}
	slices.Sort(times)
	at := func(part float64) string { return millis(times[int(part*float64(len(times)-1))]) }
	t.say("delay: there and back %s, 95%% in %s, at most %s; %d of %d answers did not come",
		at(0.5), at(0.95), at(1), pings-len(times), pings)

	before, err := t.count(1)
	if err != nil {
		return err
	}
	start, sent, base := time.Now(), 0, t.dongle.Stats().Fetched
	for moved := time.Now(); sent < frames; {
		if sent-(t.dongle.Stats().Fetched-base) < inside {
			if err := t.send(request(opFlood, uint16(sent))); err != nil {
				return err
			}
			sent++
			moved = time.Now()
			continue
		}
		if time.Since(moved) > 2*time.Second {
			break
		}
		time.Sleep(time.Millisecond)
	}
	for end := time.Now().Add(time.Second); t.dongle.Stats().Fetched-base < sent && time.Now().Before(end); {
		time.Sleep(time.Millisecond)
	}
	took := time.Since(start)
	after, err := t.count(2)
	if err != nil {
		return err
	}
	down := t.report("to the remote", int(after-before), sent, took)

	if err := t.wake(); err != nil {
		return err
	}

	id := byte(time.Now().UnixNano())
	id = max(id, 1)
	got, first, last := 0, time.Time{}, time.Time{}
	for range 5 {
		if err := t.send(request(opBurst, frames, id)); err != nil {
			return err
		}
	}
	seen := map[uint16]bool{}
	for {
		b, ok, err := t.next(time.Second)
		if err != nil {
			return err
		}
		if !ok {
			break
		}
		if n := binary.LittleEndian.Uint16(b[1:]); b[0] == opBurst && !seen[n] {
			seen[n] = true
			if got++; got == 1 {
				first = time.Now()
			}
			last = time.Now()
		}
	}
	t.report("from the remote", got, frames, last.Sub(first))
	s := t.dongle.Stats()
	t.say("dongle: %d frames came, %d went, %d were taken; %d waited too long, %d had no room", s.Received, s.Sent, s.Fetched, s.Stale, s.Full)
	switch {
	case down == 0:
		return errors.New("nothing arrives at the remote")
	case down > 2*assumed:
		t.say("result: SLOW. A frame needs %s, and the design counts on %s: is the transfer mode 0x30 on?", millis(down), millis(assumed))
	default:
		t.say("result: good. A frame needs %s, and the design counts on %s", millis(down), millis(assumed))
	}
	return nil
}

// wake measures how long the radios need to find each other after a
// silence, as after a wake of the remote.
func (t *tool) wake() error {
	var took []string
	for try := 0; len(took) < rounds && try < 3*rounds; try++ {
		// Only once: a copy would wait in the dongle until the silence is over.
		if err := t.send(request(opSilence, uint16(quiet/time.Millisecond))); err != nil {
			return err
		}
		called := false // an answer before the first call is of the last round
		for end := time.Now().Add(quiet + 3*time.Second); ; {
			b, ok, err := t.next(time.Until(end))
			if err != nil {
				return err
			}
			if !ok {
				break // the request got lost, or the remote does not come back
			}
			if e, ok := parseEcho(b); ok && e.op == opSilence && called {
				took = append(took, strconv.Itoa(int(e.count)))
				break
			}
			if b[0] == opSilence && len(b) == 3 {
				called = true
				_ = t.send(request(opSilence, 0))
			}
		}
		time.Sleep(200 * time.Millisecond) // for the last calls and answers
	}
	if len(took) == 0 {
		return errors.New("the remote does not come back after a silence")
	}
	t.say("after a silence of %s: found again in %s ms", quiet, strings.Join(took, ", "))
	return nil
}

// report tells a throughput, and gives the time for each frame.
func (t *tool) report(way string, got, sent int, took time.Duration) time.Duration {
	if got == 0 || took <= 0 {
		t.say("%s: nothing of %d frames came", way, sent)
		return 0
	}
	t.say("%s: %d of %d frames came (%.1f%% lost), %.0f frames/s, %.1f KB/s of blocks", way, got, sent,
		100*float64(max(sent-got, 0))/float64(sent), float64(got)/took.Seconds(), float64(got)*wire.PartSize/1000/took.Seconds())
	return took / time.Duration(got)
}

func millis(d time.Duration) string {
	return strings.TrimSuffix(fmt.Sprintf("%.1f", float64(d)/1e6), ".0") + " ms"
}
