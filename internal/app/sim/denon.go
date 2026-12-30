package sim

import (
	"bufio"
	"bytes"
	"net"
	"strconv"
	"strings"
	"sync"
)

// denonInputs are the inputs of the play room's receiver, from SSFUN
// and SSSOD, in the order of the real receiver (docs/av-control.md,
// "Input map"). SSFUN gives the named inputs in the same order. A name
// "" has no SSFUN line. driver/denon/denontest has the same list: the
// sim cannot import a driver.
func denonInputs() []struct {
	code, name string
	used       bool
} {
	return []struct {
		code, name string
		used       bool
	}{
		{"DVD", "Playstation", true}, {"BD", "Blu-ray", true}, {"TV", "TV Audio", true},
		{"SAT/CBL", "Sky", true}, {"MPLAY", "Google TV", true}, {"BT", "", true}, {"GAME", "Switch", true},
		{"AUX1", "AUX1", true}, {"CD", "CD", false}, {"AUX2", "PC", true}, {"TUNER", "", true},
		{"USB/IPOD", "", false}, {"FAVORITES", "", false}, {"IRADIO", "", true}, {"SIRIUSXM", "", false},
		{"SERVER", "", true},
	}
}

// denonLine takes one line from tally and gives the reply. A query
// always answers. A command logs, and the receiver ignores it in
// standby (but power) and for DenonDeaf after it turns on, as the real
// one does.
func (r *Room) denonLine(line string) []string {
	r.lock()
	defer r.unlock()
	if strings.HasSuffix(line, "?") {
		return r.denonQuery(line)
	}
	r.log("denon <- " + line)
	dn := &r.denon
	power := strings.HasPrefix(line, "PW") || strings.HasPrefix(line, "ZM")
	switch {
	case dn.on && r.clk.Now().Before(dn.deafUntil):
		r.log("denon: ignores " + line + " (it just turned on)")
		return nil
	case !dn.on && !power:
		r.log("denon: ignores " + line + " (standby)")
		return nil
	}
	return r.denonSet(line)
}

// denonQuery answers a query. The caller has mu.
func (r *Room) denonQuery(line string) []string {
	dn := r.denon
	switch line {
	case "PW?":
		return []string{r.denonPower()}
	case "ZM?":
		return []string{strings.Replace(r.denonPower(), "PWSTANDBY", "ZMOFF", 1)}
	case "SI?":
		return []string{"SI" + dn.input, "SVOFF"}
	case "MV?":
		return []string{"MV" + level(dn.volume), "MVMAX " + level(dn.maxVolume)}
	case "MU?":
		return []string{r.denonMute()}
	case "MS?":
		return []string{"MS" + dn.soundMode, "PSDRC AUTO", "PSLFE 00", "PSBAS 50", "PSTRE 50", "PSTONE CTRL OFF"}
	case "SSFUN ?":
		var out []string
		for _, in := range denonInputs() {
			if in.name != "" {
				out = append(out, "SSFUN"+in.code+" "+in.name)
			}
		}
		return out
	case "SSSOD ?":
		var out []string
		for _, in := range denonInputs() {
			use := "DEL"
			if in.used {
				use = "USE"
			}
			out = append(out, "SSSOD"+in.code+" "+use)
		}
		return out
	}
	return nil
}

// denonSet acts on a command, logs the change and gives its push. The
// caller has mu.
func (r *Room) denonSet(cmd string) []string {
	dn := &r.denon
	switch {
	case cmd == "PWON", cmd == "ZMON":
		r.denonOn()
		return nil
	case cmd == "PWSTANDBY", cmd == "ZMOFF":
		r.denonStandby()
		return nil
	case cmd == "MUON", cmd == "MUOFF":
		dn.muted = cmd == "MUON"
		r.log("denon: mute " + strings.ToLower(cmd[2:]))
		return []string{r.denonMute()}
	case cmd == "MVUP", cmd == "MVDOWN":
		if cmd == "MVUP" {
			dn.volume = min(dn.maxVolume, dn.volume+0.5)
		} else {
			dn.volume = max(0, dn.volume-0.5)
		}
		r.log("denon: volume " + strconv.FormatFloat(dn.volume, 'f', -1, 64))
		return []string{"MV" + level(dn.volume)}
	case strings.HasPrefix(cmd, "MV"):
		if l, ok := parseLevel(cmd[2:]); ok {
			dn.volume = min(dn.maxVolume, l)
			r.log("denon: volume " + strconv.FormatFloat(dn.volume, 'f', -1, 64))
			return []string{"MV" + level(dn.volume)}
		}
	case strings.HasPrefix(cmd, "SI") && len(cmd) > 2:
		dn.input = cmd[2:]
		r.log("denon: input " + dn.input)
		return []string{"SI" + dn.input}
	case strings.HasPrefix(cmd, "MS") && len(cmd) > 2:
		dn.soundMode = cmd[2:]
		r.log("denon: sound mode " + dn.soundMode)
		return []string{"MS" + dn.soundMode}
	}
	r.log("denon: does not know " + cmd)
	return nil
}

// denonOn turns the receiver on: it pushes the change, ignores commands
// for DenonDeaf, and the HDMI link of the Pi drops. The caller has mu.
func (r *Room) denonOn() {
	dn := &r.denon
	if dn.on {
		r.pushes = append(r.pushes, "PWON")
		return
	}
	dn.on, dn.deafUntil = true, r.clk.Now().Add(r.t.DenonDeaf)
	r.log("denon: on")
	r.dev("denon").power = on
	r.pushes = append(r.pushes, "ZMON", "PWON")
	r.hotplug()
}

// denonStandby puts the receiver in standby. The caller has mu.
func (r *Room) denonStandby() {
	dn := &r.denon
	if !dn.on {
		r.pushes = append(r.pushes, "PWSTANDBY")
		return
	}
	dn.on = false
	r.log("denon: standby")
	r.dev("denon").power = standby
	r.pushes = append(r.pushes, "ZMOFF", "PWSTANDBY")
}

func (r *Room) denonPower() string {
	if r.denon.on {
		return "PWON"
	}
	return "PWSTANDBY"
}

func (r *Room) denonMute() string {
	if r.denon.muted {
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

// denonServer is the telnet side of the Denon: a TCP server on
// 127.0.0.1 with one client, as the real receiver has.
type denonServer struct {
	r  *Room
	ln net.Listener
	wg sync.WaitGroup

	mu     sync.Mutex
	conn   net.Conn
	closed bool
}

// Listen starts the telnet server of the Denon on 127.0.0.1, on a free
// port. Close stops it.
func (r *Room) Listen() error {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return err
	}
	s := &denonServer{r: r, ln: ln}
	r.lock()
	r.server, r.push, r.drop = s, s.send, s.dropClient
	r.unlock()
	s.wg.Add(1)
	go s.accept()
	return nil
}

// Port gives the TCP port of the Denon, or 0 before Listen.
func (r *Room) Port() int {
	r.lock()
	defer r.unlock()
	if r.server == nil {
		return 0
	}
	return r.server.ln.Addr().(*net.TCPAddr).Port
}

// Close stops the telnet server and the timers of the devices. It waits
// until the goroutines of the server end.
func (r *Room) Close() error {
	r.lock()
	s := r.server
	r.server, r.push, r.drop = nil, nil, nil
	r.open, r.tell = false, nil
	for _, d := range r.devs {
		r.still(d)
	}
	r.linkGen++
	r.unlock()
	if s == nil {
		return nil
	}
	return s.close()
}

func (s *denonServer) close() error {
	s.mu.Lock()
	s.closed = true
	if s.conn != nil {
		_ = s.conn.Close()
	}
	s.mu.Unlock()
	err := s.ln.Close()
	s.wg.Wait()
	return err
}

func (s *denonServer) accept() {
	defer s.wg.Done()
	for {
		c, err := s.ln.Accept()
		if err != nil {
			return
		}
		s.mu.Lock()
		if s.conn != nil || s.closed {
			s.mu.Unlock()
			_ = c.Close()
			continue
		}
		s.conn = c
		s.mu.Unlock()
		s.wg.Add(1)
		go s.serve(c)
	}
}

func (s *denonServer) serve(c net.Conn) {
	defer s.wg.Done()
	defer func() {
		s.mu.Lock()
		if s.conn == c {
			s.conn = nil
		}
		s.mu.Unlock()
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
		s.write(c, s.r.denonLine(sc.Text()))
	}
}

// send pushes lines to the client, if it has one.
func (s *denonServer) send(lines []string) {
	s.mu.Lock()
	c := s.conn
	s.mu.Unlock()
	if c != nil {
		s.write(c, lines)
	}
}

func (s *denonServer) write(c net.Conn, lines []string) {
	if len(lines) == 0 {
		return
	}
	var b strings.Builder
	for _, l := range lines {
		b.WriteString(l + "\r")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	_, _ = c.Write([]byte(b.String()))
}

// dropClient closes the connection of the client, as the receiver does
// when it restarts.
func (s *denonServer) dropClient() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.conn != nil {
		_ = s.conn.Close()
	}
}
