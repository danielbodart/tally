package cec

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/danielbodart/tally/clock"
	"github.com/danielbodart/tally/internal/core"
	"github.com/danielbodart/tally/internal/module"
	"github.com/danielbodart/tally/internal/state"
)

// logAddrs is the number of logical addresses of devices: 0 to 14.
const logAddrs = 15

// slot is what the scanner knows of one logical address.
type slot struct {
	// path is "" when not known.
	path    string
	present bool
	power   string
	name    string
	vendor  string
	typ     string
	// asking tells that a Give Physical Address to the slot runs.
	asking bool
}

// device is one device of the section, and its open sources.
type device struct {
	Device
	emits map[int]func(state.State)
	next  int
	// power and active are the last states, to emit only a change.
	power, active state.State
	has           bool
}

// scanner is the module on one host. The loop owns it, but bus and lane,
// which are safe from any goroutine.
type scanner struct {
	h      module.Host
	cfg    Config
	driver bool
	bus    Bus
	// lane is the adapter lane: one message at a time on the bus.
	lane *core.Lane

	up      bool
	self    int
	adapter string
	reason  string
	// scanned tells that a full scan ended since the bus came up.
	scanned bool
	// gen counts the times the bus came up, so the result of a scan of
	// an older bus is dropped.
	gen int
	// busGen is gen for the goroutines of the polls and scans: a
	// goroutine of an older bus stops before it sends on the new one.
	busGen atomic.Int64
	// awaiting are the logical addresses that took the last scan's
	// power poll and did not answer yet. The first scan ends when they
	// answered, or at the next tick, so no device shows "absent" while
	// its answer is on the way.
	awaiting    [logAddrs]bool
	pendingScan bool
	slots       [logAddrs]slot
	last        map[string]int
	active      string
	ticking     bool
	// scanning tells that a full scan runs: it asks for the power of
	// each device by itself.
	scanning bool
	lastScan int64
	timer    clock.Timer
	lastErr  string
	stopped  bool

	devices []*device
	byID    map[string]*device
	// adapter is the open sources of "cec.adapter".
	link device
}

func newScanner(h module.Host, c Config, driver bool) *scanner {
	s := &scanner{h: h, cfg: c, driver: driver, lane: core.NewLane(), last: map[string]int{}, byID: map[string]*device{},
		link: device{emits: map[int]func(state.State){}}}
	for _, d := range c.Devices {
		dv := &device{Device: d, emits: map[int]func(state.State){}}
		s.devices = append(s.devices, dv)
		s.byID[d.ID] = dv
	}
	return s
}

// arm sets the timer of the next tick.
func (s *scanner) arm() {
	s.timer = s.h.After(s.cfg.Every, s.tick)
}

func (s *scanner) stop() {
	s.stopped = true
	if s.timer != nil {
		s.timer.Stop()
	}
	if s.bus != nil {
		_ = s.bus.Close()
	}
}

// tick polls the power of the devices, or scans the bus when the last
// scan is older than rescan. A tick does nothing while the last one
// runs.
func (s *scanner) tick() {
	if s.stopped {
		return
	}
	s.arm()
	if !s.up || s.ticking {
		return
	}
	if s.pendingScan {
		s.finishScan()
		s.publish()
	}
	now := s.h.Clock().Now().UnixNano()
	if !s.scanned || now-s.lastScan >= int64(rescan) {
		s.scan()
		return
	}
	s.ticking = true
	gen := s.gen
	s.poll(s.pollTargets(), func() {
		if gen == s.gen {
			s.ticking = false
		}
	})
}

// pollTargets are the logical addresses to poll: each one with a
// device, and the last address of each device of the section that is
// not on the bus now, so its return shows. The TV is always at 0.
func (s *scanner) pollTargets() []int {
	var out []int
	seen := [logAddrs]bool{}
	add := func(la int) {
		if la >= 0 && la < logAddrs && la != s.self && !seen[la] {
			seen[la] = true
			out = append(out, la)
		}
	}
	for la, sl := range s.slots {
		if sl.present {
			add(la)
		}
	}
	for _, d := range s.devices {
		if la, ok := s.last[d.Path]; ok {
			add(la)
		} else if d.Path == tvPath {
			add(0)
		}
	}
	return out
}

// scan asks each logical address for its path, then each one that took
// it for its power, and for its name when not known. An address that
// takes nothing has no device.
func (s *scanner) scan() {
	s.ticking, s.scanning = true, true
	gen := s.gen
	named := [logAddrs]bool{}
	for la, sl := range s.slots {
		named[la] = sl.present && sl.name != ""
	}
	self := s.self
	s.h.Spawn(func(ctx context.Context) func() {
		acks := [logAddrs]bool{}
		errs := ""
		for la := 0; la < logAddrs; la++ {
			if la == self {
				continue
			}
			ok, err := s.send(ctx, gen, Command{Op: AskPath, To: la})
			if err != nil {
				errs = err.Error()
				break
			}
			acks[la] = ok
			if !ok {
				continue
			}
			if _, err := s.send(ctx, gen, Command{Op: AskPower, To: la}); err != nil {
				errs = err.Error()
				break
			}
			if !named[la] {
				_, _ = s.send(ctx, gen, Command{Op: AskName, To: la})
			}
		}
		return func() {
			if gen != s.gen || !s.up {
				return
			}
			s.ticking, s.scanning = false, false
			if errs != "" {
				s.logErr(errs)
				return
			}
			for la := 0; la < logAddrs; la++ {
				switch {
				case la == self:
				case !acks[la]:
					s.clear(la)
				case s.slots[la].power == "":
					s.awaiting[la] = true
				}
			}
			s.lastScan, s.pendingScan = s.h.Clock().Now().UnixNano(), true
			if s.scanned || !s.anyAwaiting() {
				s.finishScan()
			}
			s.publish()
		}
	})
}

// poll asks each logical address of las for its power. An address that
// takes nothing has no device. A power report from an address with no
// known path asks for its path (see device). done runs on the loop at
// the end.
func (s *scanner) poll(las []int, done func()) {
	gen := s.gen
	s.h.Spawn(func(ctx context.Context) func() {
		nacks := [logAddrs]bool{}
		errs := ""
		for _, la := range las {
			ok, err := s.send(ctx, gen, Command{Op: AskPower, To: la})
			if err != nil {
				errs = err.Error()
				break
			}
			nacks[la] = !ok
		}
		return func() {
			if done != nil {
				defer done()
			}
			if gen != s.gen || !s.up {
				return
			}
			if errs != "" {
				s.logErr(errs)
			}
			for la, n := range nacks {
				if n {
					s.clear(la)
				}
			}
			s.publish()
		}
	})
}

// errStale stops a poll or a scan of an older bus.
var errStale = errors.New("the bus changed")

// send sends one message on the adapter lane, for the bus of gen. It
// fails with errStale when the bus went down or up since.
func (s *scanner) send(ctx context.Context, gen int, c Command) (bool, error) {
	release, err := s.lane.Acquire(ctx)
	if err != nil {
		return false, err
	}
	defer release()
	if s.busGen.Load() != int64(gen) {
		return false, errStale
	}
	return s.bus.Send(ctx, c)
}

// anyAwaiting tells if a device of the last scan did not answer yet.
func (s *scanner) anyAwaiting() bool {
	for _, a := range s.awaiting {
		if a {
			return true
		}
	}
	return false
}

// finishScan ends the scan: the states now show.
func (s *scanner) finishScan() {
	s.scanned, s.pendingScan, s.awaiting = true, false, [logAddrs]bool{}
}

// logErr logs a failure of the bus once, until another one.
func (s *scanner) logErr(msg string) {
	if msg == s.lastErr {
		return
	}
	s.lastErr = msg
	s.h.Log("cec: " + msg)
}

// clear forgets the device at a logical address: it is not on the bus.
func (s *scanner) clear(la int) {
	sl := &s.slots[la]
	if sl.path != "" && sl.path == s.active {
		s.active = ""
	}
	*sl = slot{}
}

// report takes a report of the bus.
func (s *scanner) report(r Report) {
	if s.stopped {
		return
	}
	switch r.Kind {
	case Up:
		s.up, s.self, s.adapter, s.reason, s.lastErr = true, r.Self, r.Adapter, "", ""
		s.nextGen()
		s.scan()
	case Down:
		s.up, s.reason = false, r.Reason
		s.nextGen()
	case ActiveReport:
		s.active = r.Path
	case InactiveReport:
		if s.active == r.Path {
			s.active = ""
		}
	default:
		if r.From < 0 || r.From >= logAddrs || r.From == s.self || !s.up {
			return
		}
		s.device(r)
	}
	s.publish()
}

// nextGen forgets the bus: it went down or up.
func (s *scanner) nextGen() {
	s.gen++
	s.busGen.Store(int64(s.gen))
	s.slots = [logAddrs]slot{}
	s.scanned, s.ticking, s.scanning, s.active = false, false, false, ""
	s.pendingScan, s.awaiting = false, [logAddrs]bool{}
}

// device takes a report of the device at r.From.
func (s *scanner) device(r Report) {
	sl := &s.slots[r.From]
	switch r.Kind {
	case PathReport:
		for la := range s.slots {
			if la != r.From && s.slots[la].path == r.Path {
				// The device moved to another logical address.
				s.slots[la] = slot{}
			}
		}
		if sl.path != "" && sl.path != r.Path {
			// Another device has the address now.
			*sl = slot{}
		}
		sl.path = r.Path
		sl.present, sl.typ, sl.asking = true, r.Type, false
		s.last[r.Path] = r.From
		if sl.power == "" && !s.scanning {
			s.poll([]int{r.From}, nil)
		}
	case PowerReport:
		sl.power, sl.present = r.Power, true
		if s.awaiting[r.From] {
			s.awaiting[r.From] = false
			if s.pendingScan && !s.anyAwaiting() {
				s.finishScan()
			}
		}
		if sl.power == StateStandby && sl.path != "" && sl.path == s.active {
			s.active = ""
		}
		if sl.path == "" && !sl.asking {
			sl.asking = true
			s.askPath(r.From)
		}
	case NameReport:
		sl.name = r.Name
	case VendorReport:
		sl.vendor = r.Vendor
	}
}

// askPath asks a logical address for its path.
func (s *scanner) askPath(la int) {
	gen := s.gen
	s.h.Spawn(func(ctx context.Context) func() {
		_, _ = s.send(ctx, gen, Command{Op: AskPath, To: la})
		return func() {
			if gen == s.gen {
				s.slots[la].asking = false
			}
		}
	})
}

// find gives the logical address of the device at a path, if it is on
// the bus.
func (s *scanner) find(path string) (int, *slot) {
	for la := range s.slots {
		if sl := &s.slots[la]; sl.present && sl.path == path {
			return la, sl
		}
	}
	return -1, nil
}

// power gives a state of the source "cec.power", with the state of a source
// that it means.
func power(name string, kv ...string) state.State {
	s := state.New(name, kv...)
	switch name {
	case StateOn:
		s.As = StateReady
	case StateCooling, StateAbsent:
		s.As = StateStandby
	case StateNone:
		s.As = StateOffline
	}
	return s
}

// powerState gives the state of the source "cec.power" of d.
func (s *scanner) powerState(d *device) state.State {
	switch {
	case !s.driver:
		return power(StateNone, "path", d.Path)
	case !s.up || !s.scanned:
		return power(StateOffline, "path", d.Path)
	}
	la, sl := s.find(d.Path)
	if sl == nil || sl.power == "" {
		return power(d.Absent, "path", d.Path, "active", "false")
	}
	kv := []string{"path", d.Path, "address", strconv.FormatInt(int64(la), 16), "active", strconv.FormatBool(s.active == d.Path)}
	for _, f := range [][2]string{{"name", sl.name}, {"vendor", sl.vendor}, {"type", sl.typ}} {
		if f[1] != "" {
			kv = append(kv, f[0], f[1])
		}
	}
	return power(sl.power, kv...)
}

// activeState gives the state of the source "cec.active" of d.
func (s *scanner) activeState(d *device) state.State {
	switch {
	case !s.driver:
		return state.New(StateNone, "path", d.Path)
	case !s.up || !s.scanned:
		return state.New(StateOffline, "path", d.Path)
	}
	if _, sl := s.find(d.Path); sl != nil && s.active == d.Path {
		return state.New(StateActive, "path", d.Path)
	}
	return state.New(StateInactive, "path", d.Path)
}

// answering tells that the device is on the bus, and its power is on
// the way: its state stays as it was until the answer.
func (s *scanner) answering(d *device) bool {
	_, sl := s.find(d.Path)
	return sl != nil && sl.power == ""
}

// adapterState gives the state of the source "cec.adapter".
func (s *scanner) adapterState() state.State {
	switch {
	case !s.driver:
		return state.New(StateNone)
	case !s.up || !s.scanned:
		if s.reason != "" {
			return state.New(StateOffline, "reason", s.reason)
		}
		return state.New(StateOffline)
	}
	return state.New(StateReady, "adapter", s.adapter)
}

// publish emits the states that changed.
func (s *scanner) publish() {
	if a := s.adapterState(); !s.link.has || !a.Equal(s.link.power) {
		s.link.power, s.link.has = a, true
		for id := 0; id < s.link.next; id++ {
			if e := s.link.emits[id]; e != nil {
				e(a)
			}
		}
	}
	for _, d := range s.devices {
		p, a := s.powerState(d), s.activeState(d)
		if d.has && (s.answering(d) || p.Equal(d.power) && a.Equal(d.active)) {
			continue
		}
		d.power, d.active, d.has = p, a, true
		for id := 0; id < d.next; id++ {
			if e := d.emits[id]; e != nil {
				e(p)
			}
		}
	}
}

// lookup gives the device of an id.
func (s *scanner) lookup(args []string, n int) (*device, error) {
	if len(args) != n {
		return nil, errors.New("takes " + strconv.Itoa(n) + " argument(s): the id of a device of the \"cec\" section first")
	}
	if d := s.byID[args[0]]; d != nil {
		return d, nil
	}
	return nil, errors.New("no device " + strconv.Quote(args[0]) + " in the \"cec\" section")
}

// source is "cec.power" or, with active, "cec.active".
type source struct {
	s      *scanner
	active bool
}

func (src source) Open(env core.Env, emit func(state.State)) core.Handle {
	s := src.s
	name := PowerSource
	if src.active {
		name = ActiveSource
	}
	d, err := s.lookup(env.Args, 1)
	if err != nil {
		env.Log(core.SourceRef{Name: name, Args: env.Args}.String() + ": " + err.Error())
		emit(state.New(StateNone))
		return handle{}
	}
	if !d.has {
		d.power, d.active, d.has = s.powerState(d), s.activeState(d), true
	}
	of := func() state.State { return d.power }
	if src.active {
		of = func() state.State { return d.active }
	}
	id := d.next
	d.next++
	d.emits[id] = func(state.State) { emit(of()) }
	emit(of())
	return handle{s: s, d: d, close: func() { delete(d.emits, id) }}
}

// adapterSource is "cec.adapter".
type adapterSource struct{ s *scanner }

func (src adapterSource) Open(env core.Env, emit func(state.State)) core.Handle {
	s := src.s
	if len(env.Args) != 0 {
		env.Log(core.SourceRef{Name: AdapterSource, Args: env.Args}.String() + ": takes no argument")
	}
	if !s.link.has {
		s.link.power, s.link.has = s.adapterState(), true
	}
	id := s.link.next
	s.link.next++
	s.link.emits[id] = func(state.State) { emit(s.link.power) }
	emit(s.link.power)
	return handle{close: func() { delete(s.link.emits, id) }}
}

// handle is an open source. A refresh polls the device's power.
type handle struct {
	s     *scanner
	d     *device
	close func()
}

func (h handle) Refresh(done func()) {
	if h.s == nil || !h.s.up {
		if done != nil {
			done()
		}
		return
	}
	s := h.s
	la, _ := s.find(h.d.Path)
	if la < 0 {
		if l, ok := s.last[h.d.Path]; ok {
			la = l
		} else if h.d.Path == tvPath {
			la = 0
		}
	}
	if la < 0 || la == s.self {
		if done != nil {
			done()
		}
		return
	}
	s.poll([]int{la}, done)
}

func (h handle) Close() {
	if h.close != nil {
		h.close()
	}
}

// deviceAction is "cec.standby", "cec.on" and "cec.key": one message to
// one device. It takes the device lane, waits for the adapter (see
// withLink), then takes the adapter lane. It fails when the device is
// not on the bus, or it takes nothing.
type deviceAction struct {
	s  *scanner
	op Op
}

func (a deviceAction) Do(ctx context.Context, x core.Exec, args []string) core.Result {
	r := core.Result{}
	fail := func(msg string) core.Result {
		r.Code, r.Stderr = 1, msg
		return r
	}
	s := a.s
	if !s.driver {
		r.Code, r.Stderr, r.Missing = 1, "no CEC on this system", true
		return r
	}
	n := 1
	if a.op == SendKey {
		n = 2
	}
	var d *device
	var err error
	if !onLoop(ctx, s.h, func() { d, err = s.lookup(args, n) }) {
		return fail(ctx.Err().Error())
	}
	if err != nil {
		return fail(err.Error())
	}
	// The device lane first: the next commands to the device queue
	// behind this one while it waits for the adapter.
	release, err := s.h.DeviceLane(d.ID).Acquire(ctx)
	if err != nil {
		return fail(err.Error())
	}
	defer release()
	err = s.withLink(ctx, x, func(gen int) error {
		la := -1
		if !onLoop(ctx, s.h, func() {
			la, _ = s.find(d.Path)
			if la < 0 && d.Path == tvPath {
				la = 0
			}
		}) {
			return ctx.Err()
		}
		// It came on by an earlier command, and is not on the bus while it
		// warms up: confirm waits for it.
		warms := a.op == SendImageViewOn && d.Absent == StateWarming
		if la < 0 && warms {
			return nil
		}
		if la < 0 {
			return errors.New(d.ID + " (" + d.Path + ") is not on the CEC bus")
		}
		c := Command{Op: a.op, To: la}
		switch {
		case a.op == SendKey:
			c.Key = args[1]
		case a.op == SendImageViewOn && d.Path != tvPath:
			c = Command{Op: SendKey, To: la, Key: "power-on"}
		}
		acked, err := s.send(ctx, gen, c)
		if err == nil && !acked && !warms {
			return errors.New(d.ID + " did not take the message: it is not on the CEC bus")
		}
		return err
	})
	if err != nil {
		return fail(err.Error())
	}
	switch a.op {
	case SendImageViewOn:
		return s.confirm(ctx, x, d, r, ConfirmOnFor, StateOn)
	case SendStandby:
		return s.confirm(ctx, x, d, r, ConfirmStandbyFor, StateStandby, StateAbsent)
	}
	// A key has no answer: the device does not tell that it took it.
	r.Unchecked = true
	return r
}

// confirm waits until the power of d is one of want, as the device
// itself tells it: it asks the device each ConfirmEvery, and tells each
// state that it sees on the way, such as "warming". It fails after
// limit. With no Exec (no clock to wait on), it confirms nothing.
func (s *scanner) confirm(ctx context.Context, x core.Exec, d *device, r core.Result, limit time.Duration, want ...string) core.Result {
	if x == nil {
		r.Unchecked = true
		return r
	}
	core.Sent(ctx)
	h := handle{s: s, d: d}
	last := ""
	pause := core.ActionRef{Name: core.WaitFor, Wait: core.Wait{Delay: ConfirmEvery}}
	for waited := time.Duration(0); ; waited += ConfirmEvery {
		var now string
		ch := make(chan struct{})
		if !onLoop(ctx, s.h, func() {
			h.Refresh(func() {
				now = s.powerState(d).Name
				close(ch)
			})
		}) {
			r.Code, r.Stderr = 1, ctx.Err().Error()
			return r
		}
		select {
		case <-ch:
		case <-ctx.Done():
			r.Code, r.Stderr = 1, ctx.Err().Error()
			return r
		}
		if slices.Contains(want, now) {
			return r
		}
		if now != last {
			core.Checking(ctx, now)
			last = now
		}
		if waited >= limit {
			r.Code, r.Stderr = 1, d.ID+" is still "+now+" after "+limit.String()+"; want "+strings.Join(want, " or ")
			return r
		}
		if pr := x.Run(ctx, pause, nil); pr.Failed() {
			r.Code, r.Stderr = 1, "stopped"
			return r
		}
	}
}

// withLink runs send when the adapter is ready, with the generation of
// its bus. If the adapter is offline, it waits until it is ready, for
// LinkWait at most. If the link drops during the send, it waits and
// runs send again, two times at most.
func (s *scanner) withLink(ctx context.Context, x core.Exec, send func(gen int) error) error {
	wait := core.ActionRef{Name: core.WaitFor, Wait: core.Wait{Source: core.SourceRef{Name: AdapterSource}, State: StateReady, Timeout: LinkWait}}
	for tries := 0; ; tries++ {
		if tries > 4 {
			// The link comes and goes.
			return errNoLink
		}
		var up bool
		var gen int
		if !onLoop(ctx, s.h, func() { up, gen = s.up && s.scanned, s.gen }) {
			return ctx.Err()
		}
		if !up {
			if x == nil {
				return errOffline
			}
			if r := x.Run(ctx, wait, nil); r.Failed() {
				if ctx.Err() != nil {
					return ctx.Err()
				}
				return errNoLink
			}
			continue
		}
		err := send(gen)
		if err == nil {
			return nil
		}
		var lost bool
		if !onLoop(ctx, s.h, func() { lost = gen != s.gen || !s.up }) {
			return ctx.Err()
		}
		switch {
		case lost && tries < 2:
		case errors.Is(err, errStale):
			return errNoLink
		default:
			return err
		}
	}
}

// busAction is "cec.standbyAll" and, with raw, "cec.raw <hex>". It
// waits for the adapter (see withLink), and takes the adapter lane
// only.
type busAction struct {
	s   *scanner
	raw bool
}

func (a busAction) Do(ctx context.Context, x core.Exec, args []string) core.Result {
	r := core.Result{}
	fail := func(msg string) core.Result {
		r.Code, r.Stderr = 1, msg
		return r
	}
	s := a.s
	if !s.driver {
		r.Code, r.Stderr, r.Missing = 1, "no CEC on this system", true
		return r
	}
	c := Command{Op: SendStandby, To: 15}
	if a.raw {
		if len(args) != 1 {
			return fail("takes one argument: a frame in hex, such as 1f:36")
		}
		c = Command{Op: SendRaw, Raw: args[0]}
	} else if len(args) != 0 {
		return fail("takes no argument")
	}
	err := s.withLink(ctx, x, func(gen int) error {
		acked, err := s.send(ctx, gen, c)
		if err == nil && !acked && a.raw {
			return errors.New("no device took " + args[0])
		}
		return err
	})
	if err != nil {
		return fail(err.Error())
	}
	if a.raw {
		r.Unchecked = true
		return r
	}
	return s.confirmAll(ctx, x, r)
}

// confirmAll waits until each device of the section that was on the bus
// is in standby or has left it, as confirm does for one device.
func (s *scanner) confirmAll(ctx context.Context, x core.Exec, r core.Result) core.Result {
	var ds []*device
	if !onLoop(ctx, s.h, func() {
		for _, c := range s.cfg.Devices {
			d := s.byID[c.ID]
			if la, _ := s.find(d.Path); la >= 0 && la != s.self {
				ds = append(ds, d)
			}
		}
	}) {
		r.Code, r.Stderr = 1, ctx.Err().Error()
		return r
	}
	if x == nil || len(ds) == 0 {
		r.Unchecked = len(ds) > 0
		return r
	}
	core.Sent(ctx)
	for _, d := range ds {
		core.Checking(ctx, d.ID)
		if c := s.confirm(ctx, x, d, core.Result{}, ConfirmStandbyFor, StateStandby, StateAbsent); c.Failed() {
			r.Code, r.Stderr = c.Code, c.Stderr
			return r
		}
	}
	return r
}

// onLoop runs f on the loop and waits for it. It is false when ctx ends
// first: the engine stopped.
func onLoop(ctx context.Context, h module.Host, f func()) bool {
	ch := make(chan struct{})
	h.Post(func() {
		f()
		close(ch)
	})
	select {
	case <-ch:
		return true
	case <-ctx.Done():
		return false
	}
}
