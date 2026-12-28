// Package arctis follows a SteelSeries Arctis Nova 3X headset through
// its USB dongle (1038:226d), on the hidraw nodes of Linux. Interface 3
// of the dongle takes queries and gives the replies. Interface 5 gives
// events. The package sends only the three queries b0 (status), 52
// (mic) and ab (audio mode). It never writes other commands.
package arctis

import "github.com/danielbodart/tally/internal/provider"

// The first bytes of the messages that the package reads. The first
// three are also the queries.
const (
	cmdStatus    = 0xb0 // b0 <conn> <bt> <battery%> <charging> <game> <chat>
	cmdMic       = 0x52 // 52 <jack> <mute>
	cmdMode      = 0xab // ab <mode>: 0 dongle, 1 Bluetooth
	evConnection = 0xb9 // b9 <conn> <bt>
	evBattery    = 0xb7 // b7 <battery%>
	evCharge     = 0xbb // bb <charging>
	evBluetooth  = 0xaa // aa <on>
)

// queries are the only commands that the package sends, in order.
var queries = []byte{cmdStatus, cmdMic, cmdMode}

// connConnected is the value of <conn> when the headset is on and
// linked to the dongle. 0 is not paired, 1 searching, 2 dongle only.
const connConnected = 3

// reportSize is the length of a report of the dongle.
const reportSize = 64

// query gives the 65 bytes to write for a command: no report ID (0),
// the command, then zeros.
func query(cmd byte) []byte {
	b := make([]byte, reportSize+1)
	b[1] = cmd
	return b
}

// absent is the state when there is no dongle.
var absent = provider.HeadsetState{Battery: -1}

// tracker keeps what the messages of an open dongle tell.
type tracker struct {
	connected bool
	battery   int
	charge    provider.Charge
	mic       provider.MicSwitch
	bluetooth bool
}

func newTracker() tracker { return tracker{battery: -1} }

// state gives the state of the open dongle. When the headset is not
// connected, it gives only Present: Battery is -1, and Charge, Mic and
// Bluetooth are not known (unknown, unknown, false).
func (t *tracker) state() provider.HeadsetState {
	if !t.connected {
		return provider.HeadsetState{Present: true, Battery: -1}
	}
	return provider.HeadsetState{
		Present:   true,
		Connected: true,
		Battery:   t.battery,
		Charge:    t.charge,
		Mic:       t.mic,
		Bluetooth: t.bluetooth,
	}
}

// apply reads one message (a reply or an event). It ignores messages
// that it does not know. It is true when the message is a b9 event that
// says that the headset is connected: then the caller queries again.
func (t *tracker) apply(msg []byte) bool {
	at := func(i int) byte {
		if i < len(msg) {
			return msg[i]
		}
		return 0
	}
	switch at(0) {
	case cmdStatus:
		t.link(at(1))
		t.battery = battery(at(3))
		t.charge = charge(at(4))
	case cmdMic:
		t.mic = mic(at(2))
	case cmdMode, evBluetooth:
		t.bluetooth = at(1) == 1
	case evConnection:
		t.link(at(1))
		return t.connected
	case evBattery:
		t.battery = battery(at(1))
	case evCharge:
		t.charge = charge(at(1))
	}
	return false
}

// link sets the connection. When the headset is not connected, the
// tracker forgets all values: the queries at the next connect give them
// again.
func (t *tracker) link(conn byte) {
	if conn != connConnected {
		*t = newTracker()
		return
	}
	t.connected = true
}

// battery gives a percent, or -1 for a value over 100.
func battery(v byte) int {
	if v > 100 {
		return -1
	}
	return int(v)
}

func charge(v byte) provider.Charge {
	switch v {
	case 1:
		return provider.ChargeCharging
	case 2:
		return provider.ChargePlugged
	case 3:
		return provider.ChargeBattery
	}
	return provider.ChargeUnknown
}

// mic reads <mute>: 1 muted, 0 live, other values (0xff when the
// headset is off) not known.
func mic(v byte) provider.MicSwitch {
	switch v {
	case 0:
		return provider.MicLive
	case 1:
		return provider.MicMuted
	}
	return provider.MicUnknown
}
