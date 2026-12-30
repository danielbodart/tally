// Package cec is the HDMI-CEC module: the power of the devices on the
// HDMI bus, the active source, and the CEC commands. It gives:
//
//   - the section "cec": {"adapter": "auto", "osdName": "tally",
//     "every": "10s", "devices": {"<id>": {"path": "1.1.0.0"}}}. A device
//     is found by its path (its physical address), never by its logical
//     address or its name: the logical addresses change when devices
//     wake. The id of a device names it in the sources and the actions,
//     and it is the device lane of the device.
//   - the source "cec.power", with the id of a device as its argument.
//     Its state is the power: "on", "standby", "warming" or "cooling"
//     (the device tells a transition), "absent" (the device is not on
//     the bus; a device can give another name for this with "absent"),
//     "offline" (tally has no adapter, or no scan ended yet) or "none"
//     (no CEC on this system). The fields are "path", "address" (the
//     logical address now, in hex), "name" (the OSD name), "vendor",
//     "type" and "active" ("true" or "false").
//   - the source "cec.active", with the id of a device: "active" when the
//     device is the active source, else "inactive"; "offline" and
//     "none" as above. The active source is not reliable: a device does
//     not always tell it.
//   - the source "cec.adapter", with no argument: "ready" when the
//     adapter has its HDMI link and the first scan ended, else
//     "offline"; "none" as above. The field "adapter" is its path.
//   - the actions "cec.standby <id>", "cec.on <id>" (Image View On for
//     the TV at 0.0.0.0; the key "power-on" for the others),
//     "cec.standbyAll" (one broadcast Standby), "cec.key <id> <key>" and
//     "cec.raw <hex>": the escape hatches.
//
// The scanner keeps a map from logical address to path, power, name and
// vendor. Messages on the bus change it: Report Physical Address, Report
// Power Status, Set OSD Name, Device Vendor ID, Active Source, Routing
// Change. A poll of Give Device Power Status runs every "every" (some
// devices tell no change), and a full scan of Give Physical Address to
// each logical address runs every rescan. A refresh of a source polls
// its device at once.
//
// CEC is one shared bus. Every message goes through the adapter lane,
// one at a time. A command to a device takes the device lane first.
//
// An action that finds the adapter offline waits until it is ready
// again, for LinkWait at most, then sends. The link drops for about 3 s
// when the Denon turns on. The action holds its device lane while it
// waits, so the next commands to the device queue behind it. A send
// that fails because the link dropped during it waits and sends again.
package cec

import (
	"context"
	"errors"
	"regexp"
	"strconv"
	"time"

	"github.com/danielbodart/tally/internal/jsonx"
	"github.com/danielbodart/tally/internal/module"
	"github.com/danielbodart/tally/internal/state"
)

// The names of the module.
const (
	Name         = "cec"
	PowerSource  = "cec.power"
	ActiveSource = "cec.active"
	// AdapterSource is the adapter: "ready", "offline" or "none".
	AdapterSource = "cec.adapter"
	Standby       = "cec.standby"
	On            = "cec.on"
	StandbyAll    = "cec.standbyAll"
	Key           = "cec.key"
	Raw           = "cec.raw"
)

// The state names of the sources.
const (
	StateOn       = "on"
	StateStandby  = "standby"
	StateWarming  = "warming"
	StateCooling  = "cooling"
	StateAbsent   = "absent"
	StateOffline  = "offline"
	StateNone     = "none"
	StateActive   = "active"
	StateInactive = "inactive"
	StateReady    = "ready"
)

// The times of the scanner.
const (
	// Every is the default time between two power polls.
	Every = 10 * time.Second
	// rescan is the time between two full scans.
	rescan = time.Minute
	// LinkWait is the longest time that an action waits for the
	// adapter. The HDMI link drops for about 3 s when the Denon turns
	// on (a hotplug), so an action waits for it, and does not fail.
	LinkWait = 15 * time.Second
	// ConfirmEvery is the time between two power polls of an action
	// that waits for its effect: cec.on, cec.standby and
	// cec.standbyAll.
	ConfirmEvery = 2 * time.Second
	// ConfirmOnFor is the longest time that cec.on waits for the device
	// to say on. The projector warms up for about 30 s; a player in deep
	// standby can take 60 to 90 s.
	ConfirmOnFor = 120 * time.Second
	// ConfirmStandbyFor is the longest time that a standby waits for the
	// device to say standby, or to leave the bus.
	ConfirmStandbyFor = 30 * time.Second
)

// tvPath is the path of the TV (or the projector): its logical address
// is always 0.
const tvPath = "0.0.0.0"

// Op is a message that the module sends.
type Op int

// The messages of the module.
const (
	// AskPath is Give Physical Address: the device answers with a
	// broadcast Report Physical Address.
	AskPath Op = iota + 1
	// AskPower is Give Device Power Status.
	AskPower
	// AskName is Give OSD Name.
	AskName
	SendStandby
	SendImageViewOn
	// SendKey is a press and a release of Command.Key.
	SendKey
	// SendRaw is Command.Raw: a frame in hex, such as "1f:36". The bus
	// sets the initiator.
	SendRaw
)

// Command is one message to the bus. To is a logical address, 0 to 15
// (15 is all devices).
type Command struct {
	Op  Op
	To  int
	Key string
	Raw string
}

// Kind is the kind of a Report.
type Kind int

// The kinds of a Report.
const (
	// Up: the bus has an adapter with a logical address: Adapter, Self
	// and Path (of the adapter).
	Up Kind = iota + 1
	// Down: the bus has no adapter now; Reason tells why.
	Down
	// PathReport: From has Path, and Type.
	PathReport
	// PowerReport: From has Power.
	PowerReport
	// NameReport: From has Name.
	NameReport
	// VendorReport: From has Vendor.
	VendorReport
	// ActiveReport: Path is the active source or route now.
	ActiveReport
	// InactiveReport: Path is no longer the active source.
	InactiveReport
)

// Report is what the bus tells: a change of the adapter, or a message
// from a device.
type Report struct {
	Kind Kind
	// From is the logical address of the sender.
	From int
	// Path is a path such as "1.1.0.0".
	Path              string
	Power, Name, Type string
	Vendor            string
	Adapter, Reason   string
	Self              int
}

// Bus is the driver: one CEC adapter. It opens, claims a logical
// address and opens again with backoff, by itself.
type Bus interface {
	// Send sends one message and waits until the bus took it. acked is
	// false when no device took it: the destination is not on the bus.
	// err is another failure, such as no adapter.
	Send(ctx context.Context, c Command) (acked bool, err error)
	// Close releases the logical address and closes the adapter. The
	// bus tells nothing after Close.
	Close() error
}

// Setup is what the bus needs from the section.
type Setup struct {
	// Adapter is a path such as /dev/cec0, or "auto": the adapter with
	// an HDMI link.
	Adapter string
	OSDName string
}

// Options are the drivers of the module.
type Options struct {
	// Open opens the bus and returns at once. tell gets each report,
	// from a goroutine of the bus, until Close. nil is no CEC on this
	// system: every source is "none", and every action fails.
	Open func(s Setup, log func(string), tell func(Report)) Bus
}

// Config is the parsed "cec" section.
type Config struct {
	Setup
	Every time.Duration
	// Devices are in the order of the file.
	Devices []Device
}

// Device is one device of the section.
type Device struct {
	ID, Path string
	// Absent is the state name when the device is not on the bus:
	// "absent", or for a projector that leaves the bus while it warms,
	// "warming".
	Absent string
}

// New gives the CEC module.
func New(o Options) module.Module { return &mod{o: o} }

type mod struct{ o Options }

func (*mod) Name() string { return Name }

func (*mod) Provides() module.Provides {
	return module.Provides{Sources: []string{PowerSource, ActiveSource, AdapterSource},
		Actions: []string{Standby, On, StandbyAll, Key, Raw}}
}

func (*mod) Section() module.Section {
	return module.Section{Key: Name, Check: check, Args: args}
}

// args gives the ids of the devices: the arguments of the sources.
func args(parsed any) map[string][]string {
	c, _ := parsed.(Config)
	ids := []string{}
	for _, d := range c.Devices {
		ids = append(ids, d.ID)
	}
	return map[string][]string{PowerSource: ids, ActiveSource: ids}
}

var (
	idRE   = regexp.MustCompile(`^[A-Za-z0-9_.-]+$`)
	pathRE = regexp.MustCompile(`^[0-9a-fA-F]\.[0-9a-fA-F]\.[0-9a-fA-F]\.[0-9a-fA-F]$`)
	nameRE = regexp.MustCompile(`^[ -~]{1,14}$`)
)

// powers are the names that "absent" can give.
var powers = []string{StateAbsent, StateOn, StateStandby, StateWarming, StateCooling}

// check reads the "cec" section.
func check(o *jsonx.Object, _ module.CheckEnv) (_ any, err error) {
	defer jsonx.Catch(&err)
	const path = "config.cec"
	o = jsonx.Obj(o, path, "adapter", "osdName", "every", "devices")
	c := Config{Setup: Setup{Adapter: "auto", OSDName: "tally"}, Every: Every}
	if v := jsonx.OptStr(o.Get("adapter"), path+".adapter"); v != nil {
		if *v != "auto" && !regexp.MustCompile(`^/dev/\S+$`).MatchString(*v) {
			jsonx.Fail(path+".adapter", `must be "auto" or the path of an adapter, such as "/dev/cec0"`)
		}
		c.Adapter = *v
	}
	if v := jsonx.OptStr(o.Get("osdName"), path+".osdName"); v != nil {
		if !nameRE.MatchString(*v) {
			jsonx.Fail(path+".osdName", "must be 1 to 14 ASCII characters")
		}
		c.OSDName = *v
	}
	if v := jsonx.OptStr(o.Get("every"), path+".every"); v != nil {
		d, err := time.ParseDuration(*v)
		if err != nil || d < time.Second {
			jsonx.Fail(path+".every", `must be a time of 1s or more, such as "10s"`)
		}
		c.Every = d
	}
	if !jsonx.Defined(o.Get("devices")) {
		return c, nil
	}
	ds, ok := o.Get("devices").(*jsonx.Object)
	if !ok {
		jsonx.Fail(path+".devices", `must be an object from an id to a device, such as {"sky": {"path": "1.1.0.0"}}`)
	}
	seen := map[string]string{}
	for _, id := range ds.Keys() {
		p := path + ".devices." + id
		if !idRE.MatchString(id) {
			jsonx.Fail(p, "must be letters, digits, _, . or -, such as \"sky\"")
		}
		do := jsonx.Obj(ds.Get(id), p, "path", "absent")
		dp := jsonx.Str(do.Get("path"), p+".path")
		if !pathRE.MatchString(dp) {
			jsonx.Fail(p+".path", `must be an HDMI path (a physical address), such as "1.1.0.0"`)
		}
		dp = lower(dp)
		if other, dup := seen[dp]; dup {
			jsonx.Fail(p+".path", "is the path of "+strconv.Quote(other)+" too")
		}
		seen[dp] = id
		d := Device{ID: id, Path: dp, Absent: StateAbsent}
		if v := jsonx.OptStr(do.Get("absent"), p+".absent"); v != nil {
			if !contains(powers, *v) {
				jsonx.Fail(p+".absent", `must be one of "absent", "on", "standby", "warming", "cooling"`)
			}
			d.Absent = *v
		}
		c.Devices = append(c.Devices, d)
	}
	return c, nil
}

func lower(s string) string {
	b := []byte(s)
	for i, c := range b {
		if c >= 'A' && c <= 'F' {
			b[i] = c + 'a' - 'A'
		}
	}
	return string(b)
}

func contains(l []string, s string) bool {
	for _, x := range l {
		if x == s {
			return true
		}
	}
	return false
}

// Samples are sample states of the sources, for `tally render`.
func (*mod) Samples(src string) []module.Sample {
	at := func(name string, kv ...string) state.State {
		return state.New(name, append([]string{"path", "1.1.0.0"}, kv...)...)
	}
	switch src {
	case PowerSource:
		return []module.Sample{
			{Name: "on", State: at(StateOn, "address", "4", "name", "Sky", "active", "true")},
			{Name: "standby", State: at(StateStandby, "address", "4", "name", "Sky", "active", "false")},
			{Name: "warming", State: at(StateWarming, "active", "false")},
			{Name: "cooling", State: at(StateCooling, "active", "false")},
			{Name: "absent", State: at(StateAbsent, "active", "false")},
			{Name: "offline", State: at(StateOffline)},
		}
	case AdapterSource:
		return []module.Sample{
			{Name: "ready", State: state.New(StateReady, "adapter", "/dev/cec0")},
			{Name: "offline", State: state.New(StateOffline)},
		}
	case ActiveSource:
		return []module.Sample{
			{Name: "active", State: at(StateActive)},
			{Name: "inactive", State: at(StateInactive)},
			{Name: "offline", State: at(StateOffline)},
		}
	}
	return nil
}

var _ module.Sampler = (*mod)(nil)

func (m *mod) Mount(h module.Host, parsed any) func() {
	c, _ := parsed.(Config)
	if c.Every == 0 {
		c.Every = Every
	}
	if c.Adapter == "" {
		c.Setup = Setup{Adapter: "auto", OSDName: "tally"}
	}
	s := newScanner(h, c, m.o.Open != nil)
	h.Source(PowerSource, source{s, false})
	h.Source(ActiveSource, source{s, true})
	h.Source(AdapterSource, adapterSource{s})
	h.Action(Standby, deviceAction{s, SendStandby})
	h.Action(On, deviceAction{s, SendImageViewOn})
	h.Action(Key, deviceAction{s, SendKey})
	h.Action(StandbyAll, busAction{s, false})
	h.Action(Raw, busAction{s, true})
	if m.o.Open == nil {
		return nil
	}
	s.bus = m.o.Open(c.Setup, h.Log, func(r Report) { h.Post(func() { s.report(r) }) })
	s.arm()
	return s.stop
}

// errOffline is the failure of a command with no adapter.
var errOffline = errors.New("the CEC adapter is offline")

// errNoLink is the failure of a command that waited LinkWait for the
// adapter.
var errNoLink = errors.New("the CEC adapter is offline: it did not come back in " + LinkWait.String())
