// Package denontest is a fake Denon receiver for tests: a TCP server
// on 127.0.0.1 that speaks the telnet protocol of package denon. It
// answers the queries, takes the commands that change its state and
// pushes the change, as the receiver does. As the real receiver, it
// takes one client only: it drops a second client at once.
package denontest

import (
	"bufio"
	"bytes"
	"net"
	"strconv"
	"strings"
	"sync"
)

// Input is one input of the fake receiver.
type Input struct {
	Code, Name string
	Used       bool
}

// Receiver is a fake receiver. Make it with New, and Close it at the
// end of the test.
type Receiver struct {
	ln net.Listener
	wg sync.WaitGroup

	mu   sync.Mutex
	cond *sync.Cond
	conn net.Conn // the client, or nil
	// silent makes the receiver take a client and send nothing.
	silent bool
	// ignore are the starts of the commands that the receiver takes
	// and does not act on, with no reply.
	ignore []string
	// dropOn is a line after which the receiver drops the client, with
	// no reply.
	dropOn string
	// got are the lines from the clients, in order.
	got []string
	// refused counts the clients that the receiver dropped because it
	// had one.
	refused int
	// accepted counts the clients that the receiver took.
	accepted int
	closed   bool

	on        bool
	input     string
	volume    float64
	max       float64
	muted     bool
	soundMode string
	inputs    []Input
}

// New starts a fake receiver with the state of the play room: on, the
// input AUX2, the volume 25.5, the maximum 98, not muted, the sound mode
// STEREO, and the inputs of docs/av-control.md.
func New() (*Receiver, error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	r := &Receiver{ln: ln, on: true, input: "AUX2", volume: 25.5, max: 98, soundMode: "STEREO", inputs: PlayRoom()}
	r.cond = sync.NewCond(&r.mu)
	r.wg.Add(1)
	go r.accept()
	return r, nil
}

// PlayRoom gives the inputs of the play room's receiver, from SSFUN and
// SSSOD, in the order of the real receiver (docs/av-control.md, "Input
// map"). SSFUN gives the named inputs in the same order. The real
// receiver sends no end line after the lists.
func PlayRoom() []Input {
	return []Input{
		{Code: "DVD", Name: "Playstation", Used: true},
		{Code: "BD", Name: "Blu-ray", Used: true},
		{Code: "TV", Name: "TV Audio", Used: true},
		{Code: "SAT/CBL", Name: "Sky", Used: true},
		{Code: "MPLAY", Name: "Google TV", Used: true},
		{Code: "BT", Used: true},
		{Code: "GAME", Name: "Switch", Used: true},
		{Code: "AUX1", Name: "AUX1", Used: true},
		{Code: "CD", Name: "CD", Used: false},
		{Code: "AUX2", Name: "PC", Used: true},
		{Code: "TUNER", Used: true},
		{Code: "USB/IPOD", Used: false},
		{Code: "FAVORITES", Used: false},
		{Code: "IRADIO", Used: true},
		{Code: "SIRIUSXM", Used: false},
		{Code: "SERVER", Used: true},
	}
}

// Host gives the address to dial.
func (r *Receiver) Host() string { return "127.0.0.1" }

// Port gives the TCP port to dial.
func (r *Receiver) Port() int { return r.ln.Addr().(*net.TCPAddr).Port }

// Close stops the receiver and drops its client. It waits until its
// goroutines stop.
func (r *Receiver) Close() error {
	r.mu.Lock()
	r.closed = true
	if r.conn != nil {
		_ = r.conn.Close()
	}
	r.cond.Broadcast()
	r.mu.Unlock()
	err := r.ln.Close()
	r.wg.Wait()
	return err
}

// Silent makes the receiver take the next clients and send them
// nothing, as a receiver that is busy with another client can do.
func (r *Receiver) Silent(on bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.silent = on
}

// Ignore makes the receiver take the commands that start with one of
// prefixes and not act on them, with no reply, as the real receiver
// can do: for example a volume command in standby. The queries still
// answer. No prefixes act on every command again.
func (r *Receiver) Ignore(prefixes ...string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.ignore = prefixes
}

// DropOn makes the receiver drop its client when it gets this line,
// with no reply. "" drops on no line.
func (r *Receiver) DropOn(line string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.dropOn = line
}

// Drop closes the connection of the client, as the receiver does when
// it restarts.
func (r *Receiver) Drop() {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.conn != nil {
		_ = r.conn.Close()
	}
}

// Push sends lines to the client, as push events: for example "SIGAME"
// after a change at the receiver's own buttons. The state of the fake
// does not change; use Set for that.
func (r *Receiver) Push(lines ...string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.send(lines...)
}

// Set takes a command as if the receiver's own buttons or remote gave
// it, and pushes the change: for example "MV30" or "PWSTANDBY".
func (r *Receiver) Set(cmd string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.send(r.command(cmd)...)
}

// Got gives the lines from the clients so far.
func (r *Receiver) Got() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]string(nil), r.got...)
}

// WaitGot waits until the receiver has n lines from the clients, and
// gives them. It gives what it has when the receiver closes.
func (r *Receiver) WaitGot(n int) []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	for len(r.got) < n && !r.closed {
		r.cond.Wait()
	}
	return append([]string(nil), r.got...)
}

// WaitAccepted waits until the receiver took n clients.
func (r *Receiver) WaitAccepted(n int) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for r.accepted < n && !r.closed {
		r.cond.Wait()
	}
}

// Refused gives the number of clients that the receiver dropped,
// because it had a client.
func (r *Receiver) Refused() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.refused
}

// Connected tells if the receiver has a client.
func (r *Receiver) Connected() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.conn != nil
}

func (r *Receiver) accept() {
	defer r.wg.Done()
	for {
		c, err := r.ln.Accept()
		if err != nil {
			return
		}
		r.mu.Lock()
		if r.conn != nil || r.closed {
			r.refused++
			r.cond.Broadcast()
			r.mu.Unlock()
			_ = c.Close()
			continue
		}
		r.conn = c
		r.accepted++
		r.cond.Broadcast()
		r.mu.Unlock()
		r.wg.Add(1)
		go r.serve(c)
	}
}

func (r *Receiver) serve(c net.Conn) {
	defer r.wg.Done()
	defer func() {
		r.mu.Lock()
		if r.conn == c {
			r.conn = nil
		}
		r.cond.Broadcast()
		r.mu.Unlock()
		_ = c.Close()
	}()
	sc := bufio.NewScanner(c)
	sc.Split(func(data []byte, atEOF bool) (int, []byte, error) {
		if i := bytes.IndexByte(data, '\r'); i >= 0 {
			return i + 1, data[:i], nil
		}
		if atEOF && len(data) > 0 {
			return len(data), data, nil
		}
		return 0, nil, nil
	})
	for sc.Scan() {
		line := sc.Text()
		r.mu.Lock()
		r.got = append(r.got, line)
		r.cond.Broadcast()
		if r.dropOn != "" && line == r.dropOn {
			r.mu.Unlock()
			return
		}
		if !r.silent && !r.ignored(line) {
			r.send(r.answer(line)...)
		}
		r.mu.Unlock()
	}
}

// ignored tells if the receiver ignores a command. The caller has r.mu.
func (r *Receiver) ignored(line string) bool {
	if strings.HasSuffix(line, "?") {
		return false
	}
	for _, p := range r.ignore {
		if strings.HasPrefix(line, p) {
			return true
		}
	}
	return false
}

// send writes lines to the client. The caller has r.mu.
func (r *Receiver) send(lines ...string) {
	if r.conn == nil || len(lines) == 0 {
		return
	}
	var b strings.Builder
	for _, l := range lines {
		b.WriteString(l + "\r")
	}
	_, _ = r.conn.Write([]byte(b.String()))
}

// answer gives the reply to a line from the client. The caller has r.mu.
func (r *Receiver) answer(line string) []string {
	switch line {
	case "PW?":
		return []string{r.power()}
	case "ZM?":
		return []string{strings.Replace(r.power(), "PWSTANDBY", "ZMOFF", 1)}
	case "SI?":
		return []string{"SI" + r.input, "SVOFF"}
	case "MV?":
		return []string{"MV" + level(r.volume), "MVMAX " + level(r.max)}
	case "MU?":
		return []string{r.mute()}
	case "MS?":
		return []string{"MS" + r.soundMode, "PSDRC AUTO", "PSLFE 00", "PSBAS 50", "PSTRE 50", "PSTONE CTRL OFF"}
	case "SSFUN ?":
		var out []string
		for _, in := range r.inputs {
			if in.Name != "" {
				out = append(out, "SSFUN"+in.Code+" "+in.Name)
			}
		}
		return out
	case "SSSOD ?":
		var out []string
		for _, in := range r.inputs {
			use := "DEL"
			if in.Used {
				use = "USE"
			}
			out = append(out, "SSSOD"+in.Code+" "+use)
		}
		return out
	}
	return r.command(line)
}

// command changes the state, and gives the push of the change. The
// caller has r.mu.
func (r *Receiver) command(cmd string) []string {
	switch {
	case cmd == "PWON":
		r.on = true
		return []string{"ZMON", "PWON"}
	case cmd == "PWSTANDBY":
		r.on = false
		return []string{"ZMOFF", "PWSTANDBY"}
	case cmd == "MUON", cmd == "MUOFF":
		r.muted = cmd == "MUON"
		return []string{r.mute()}
	case cmd == "MVUP":
		r.volume = min(r.max, r.volume+0.5)
		return []string{"MV" + level(r.volume)}
	case cmd == "MVDOWN":
		r.volume = max(0, r.volume-0.5)
		return []string{"MV" + level(r.volume)}
	case strings.HasPrefix(cmd, "MV"):
		if l, ok := parseLevel(cmd[2:]); ok {
			r.volume = min(r.max, l)
			return []string{"MV" + level(r.volume)}
		}
	case strings.HasPrefix(cmd, "SI") && len(cmd) > 2:
		r.input = cmd[2:]
		return []string{"SI" + r.input}
	case strings.HasPrefix(cmd, "MS") && len(cmd) > 2:
		r.soundMode = cmd[2:]
		return []string{"MS" + r.soundMode}
	}
	return nil
}

func (r *Receiver) power() string {
	if r.on {
		return "PWON"
	}
	return "PWSTANDBY"
}

func (r *Receiver) mute() string {
	if r.muted {
		return "MUON"
	}
	return "MUOFF"
}

// level writes a volume as the receiver does: "25" or "255".
func level(v float64) string {
	halves := int(v*2 + 0.5)
	s := strconv.Itoa(halves / 2)
	if len(s) < 2 {
		s = "0" + s
	}
	if halves%2 == 1 {
		s += "5"
	}
	return s
}

func parseLevel(s string) (float64, bool) {
	n, err := strconv.Atoi(s)
	if err != nil || n < 0 || (len(s) != 2 && len(s) != 3) {
		return 0, false
	}
	if len(s) == 3 {
		return float64(n) / 10, true
	}
	return float64(n), true
}
