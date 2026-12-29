// Package cec is HDMI-CEC (Consumer Electronics Control) over the Linux
// kernel CEC API (linux/cec.h): /dev/cec0 and the other CEC adapters.
// It uses syscall ioctls only: no cgo, no libcec, no third-party module.
//
// The package has two parts:
//
//   - The messages: Message, the opcodes that tally uses, the builders
//     (GiveDevicePowerStatus, Standby, ...) and the readers of the
//     replies (PowerStatus, PhysicalAddress, ...). They work on every
//     system.
//   - The adapter (Linux only): Open, Info, Claim, Follow, Transmit,
//     Messages, Events, Release and Close. On other systems, Open fails
//     with ErrUnsupported.
//
// # Addresses
//
// A device on the bus has a physical address: its HDMI path, such as
// 1.1.0.0 (input 1 of the TV, then input 1 of the receiver). The path
// does not change. It also has a logical address (0 to 14), which it
// claims when it wakes. Logical addresses change when devices wake and
// sleep, so find a device by its physical address.
//
// # Other programs
//
// The kernel has one set of logical addresses for each adapter, for all
// programs. This package never takes them from another program:
//
//   - Claim fails with ErrInUse when another program (cec-client, for
//     example) has addresses on the adapter. The caller can try again
//     later.
//   - Follow asks for the shared follower mode, not the exclusive one.
//     If another program is the exclusive follower (libcec asks for
//     this), the kernel gives all received messages to that program
//     only. Transmit still works, but Messages gets nothing.
//   - Release gives back the addresses only when they are still the
//     ones that Claim got.
//
// If cec-client starts while a program of this package runs, cec-client
// clears the addresses and claims its own. The adapter then sends an
// Event with a new LogAddrMask. Transmit fails until a new Claim.
package cec

import (
	"errors"
	"strconv"
	"strings"
)

// PhysAddr is a physical address: an HDMI path, four 4-bit parts in 16
// bits. 1.1.0.0 is 0x1100.
type PhysAddr uint16

// InvalidPhysAddr is the physical address of an adapter with no HDMI
// link: f.f.f.f.
const InvalidPhysAddr PhysAddr = 0xffff

// String gives the address as "1.1.0.0".
func (p PhysAddr) String() string {
	const hex = "0123456789abcdef"
	return string([]byte{hex[p>>12&0xf], '.', hex[p>>8&0xf], '.', hex[p>>4&0xf], '.', hex[p&0xf]})
}

// ParsePhysAddr reads an address such as "1.1.0.0".
func ParsePhysAddr(s string) (PhysAddr, error) {
	parts := strings.Split(s, ".")
	if len(parts) != 4 {
		return 0, errors.New("cec: " + strconv.Quote(s) + " is not a physical address such as 1.1.0.0")
	}
	var p PhysAddr
	for _, part := range parts {
		n, err := strconv.ParseUint(part, 16, 4)
		if err != nil || len(part) != 1 {
			return 0, errors.New("cec: " + strconv.Quote(s) + " is not a physical address such as 1.1.0.0")
		}
		p = p<<4 | PhysAddr(n)
	}
	return p, nil
}

// LogAddr is a logical address, 0 to 15.
type LogAddr uint8

// Logical addresses with a fixed use.
const (
	TV LogAddr = 0
	// Record1, Record2 and Record3 are the recording devices. tally
	// claims one of them: the three playback addresses are often full.
	Record1 LogAddr = 1
	Record2 LogAddr = 2
	Record3 LogAddr = 9
	// AudioSystem is the AV receiver.
	AudioSystem LogAddr = 5
	// Broadcast is the destination of a message to all devices. As an
	// initiator, 15 is "unregistered".
	Broadcast LogAddr = 15
)

// Opcode is the first byte after the header.
type Opcode byte

// The opcodes of this package.
const (
	OpFeatureAbort          Opcode = 0x00
	OpImageViewOn           Opcode = 0x04
	OpStandby               Opcode = 0x36
	OpUserControlPressed    Opcode = 0x44
	OpUserControlReleased   Opcode = 0x45
	OpGiveOSDName           Opcode = 0x46
	OpSetOSDName            Opcode = 0x47
	OpRoutingChange         Opcode = 0x80
	OpRoutingInformation    Opcode = 0x81
	OpActiveSource          Opcode = 0x82
	OpGivePhysicalAddress   Opcode = 0x83
	OpReportPhysicalAddress Opcode = 0x84
	OpRequestActiveSource   Opcode = 0x85
	OpSetStreamPath         Opcode = 0x86
	OpDeviceVendorID        Opcode = 0x87
	OpGiveDeviceVendorID    Opcode = 0x8c
	OpGiveDevicePowerStatus Opcode = 0x8f
	OpReportPowerStatus     Opcode = 0x90
	OpInactiveSource        Opcode = 0x9d
	OpCECVersion            Opcode = 0x9e
)

// Message is one CEC message. Data is the opcode and its operands;
// empty Data is a poll, which only tells if To is there.
type Message struct {
	From, To LogAddr
	Data     []byte
}

// Opcode gives the opcode, if the message has one.
func (m Message) Opcode() (Opcode, bool) {
	if len(m.Data) == 0 {
		return 0, false
	}
	return Opcode(m.Data[0]), true
}

// Frame gives the bytes on the bus: the header, then Data.
func (m Message) Frame() []byte {
	return append([]byte{byte(m.From&0xf)<<4 | byte(m.To&0xf)}, m.Data...)
}

// String gives the frame as cec-client writes it: "10:36".
func (m Message) String() string {
	const hex = "0123456789abcdef"
	var b strings.Builder
	for i, c := range m.Frame() {
		if i > 0 {
			b.WriteByte(':')
		}
		b.WriteByte(hex[c>>4])
		b.WriteByte(hex[c&0xf])
	}
	return b.String()
}

// MaxFrame is the longest frame: the header and 15 bytes.
const MaxFrame = 16

// ParseFrame reads a frame: the header, then the opcode and operands.
func ParseFrame(f []byte) (Message, error) {
	if len(f) == 0 || len(f) > MaxFrame {
		return Message{}, errors.New("cec: a frame has 1 to 16 bytes")
	}
	return Message{From: LogAddr(f[0] >> 4), To: LogAddr(f[0] & 0xf), Data: append([]byte(nil), f[1:]...)}, nil
}

// ParseHex reads a frame as cec-client writes it: "10:36", "1f:86:11:00"
// or "1036".
func ParseHex(s string) (Message, error) {
	s = strings.ReplaceAll(strings.TrimSpace(s), ":", "")
	if len(s)%2 != 0 || s == "" {
		return Message{}, errors.New("cec: " + strconv.Quote(s) + " is not a frame in hex, such as 10:36")
	}
	f := make([]byte, 0, len(s)/2)
	for i := 0; i < len(s); i += 2 {
		n, err := strconv.ParseUint(s[i:i+2], 16, 8)
		if err != nil {
			return Message{}, errors.New("cec: " + strconv.Quote(s) + " is not a frame in hex, such as 10:36")
		}
		f = append(f, byte(n))
	}
	return ParseFrame(f)
}

// Power is a power status (Report Power Status).
type Power byte

// The power statuses.
const (
	PowerOn Power = 0
	// PowerStandby is light standby: the device is still on the bus.
	PowerStandby Power = 1
	// PowerWarming is "in transition standby to on".
	PowerWarming Power = 2
	// PowerCooling is "in transition on to standby".
	PowerCooling Power = 3
)

// String gives "on", "standby", "warming", "cooling", or "unknown".
func (p Power) String() string {
	switch p {
	case PowerOn:
		return "on"
	case PowerStandby:
		return "standby"
	case PowerWarming:
		return "warming"
	case PowerCooling:
		return "cooling"
	}
	return "unknown"
}

// DeviceType is the primary device type of Report Physical Address.
type DeviceType byte

// The device types.
const (
	TypeTV          DeviceType = 0
	TypeRecord      DeviceType = 1
	TypeTuner       DeviceType = 3
	TypePlayback    DeviceType = 4
	TypeAudioSystem DeviceType = 5
	TypeSwitch      DeviceType = 6
	TypeProcessor   DeviceType = 7
)

// String gives "tv", "record", "tuner", "playback", "audio", "switch",
// "processor" or "unknown".
func (t DeviceType) String() string {
	switch t {
	case TypeTV:
		return "tv"
	case TypeRecord:
		return "record"
	case TypeTuner:
		return "tuner"
	case TypePlayback:
		return "playback"
	case TypeAudioSystem:
		return "audio"
	case TypeSwitch:
		return "switch"
	case TypeProcessor:
		return "processor"
	}
	return "unknown"
}

// Abort reasons of Feature Abort.
const (
	AbortUnrecognized byte = 0
	AbortWrongMode    byte = 1
	AbortRefused      byte = 4
)

// The builders. From stays 0: Transmit sets it to the claimed address.

func msg(to LogAddr, op Opcode, operands ...byte) Message {
	return Message{To: to, Data: append([]byte{byte(op)}, operands...)}
}

func path(p PhysAddr) []byte { return []byte{byte(p >> 8), byte(p)} }

// GivePhysicalAddress asks to for its physical address. It answers with
// a broadcast Report Physical Address.
func GivePhysicalAddress(to LogAddr) Message { return msg(to, OpGivePhysicalAddress) }

// GiveDevicePowerStatus asks to for its power: Report Power Status.
func GiveDevicePowerStatus(to LogAddr) Message { return msg(to, OpGiveDevicePowerStatus) }

// GiveOSDName asks to for its name: Set OSD Name.
func GiveOSDName(to LogAddr) Message { return msg(to, OpGiveOSDName) }

// GiveDeviceVendorID asks to for its vendor: a broadcast Device Vendor
// ID.
func GiveDeviceVendorID(to LogAddr) Message { return msg(to, OpGiveDeviceVendorID) }

// Standby puts to in standby. To Broadcast, it puts all devices in
// standby.
func Standby(to LogAddr) Message { return msg(to, OpStandby) }

// ImageViewOn turns on the TV (to is TV).
func ImageViewOn(to LogAddr) Message { return msg(to, OpImageViewOn) }

// UserControlPressed is the press of a remote key. Send
// UserControlReleased after it.
func UserControlPressed(to LogAddr, key Key) Message { return msg(to, OpUserControlPressed, byte(key)) }

// UserControlReleased is the end of a key press.
func UserControlReleased(to LogAddr) Message { return msg(to, OpUserControlReleased) }

// ReportPowerStatus tells to the power of the sender.
func ReportPowerStatus(to LogAddr, p Power) Message { return msg(to, OpReportPowerStatus, byte(p)) }

// FeatureAbort tells to that the sender does not do op.
func FeatureAbort(to LogAddr, op Opcode, reason byte) Message {
	return msg(to, OpFeatureAbort, byte(op), reason)
}

// ActiveSource tells all devices that p is the active source.
func ActiveSource(p PhysAddr) Message { return msg(Broadcast, OpActiveSource, path(p)...) }

// SetStreamPath asks the device at p to be the active source.
func SetStreamPath(p PhysAddr) Message { return msg(Broadcast, OpSetStreamPath, path(p)...) }

// The readers. Each one is false for a message of another opcode or a
// short message.

func (m Message) is(op Opcode, n int) bool {
	o, ok := m.Opcode()
	return ok && o == op && len(m.Data) >= 1+n
}

func (m Message) pathAt(i int) PhysAddr { return PhysAddr(m.Data[i])<<8 | PhysAddr(m.Data[i+1]) }

// PhysicalAddress reads Report Physical Address: the path and the type
// of the sender.
func (m Message) PhysicalAddress() (PhysAddr, DeviceType, bool) {
	if !m.is(OpReportPhysicalAddress, 3) {
		return 0, 0, false
	}
	return m.pathAt(1), DeviceType(m.Data[3]), true
}

// PowerStatus reads Report Power Status.
func (m Message) PowerStatus() (Power, bool) {
	if !m.is(OpReportPowerStatus, 1) {
		return 0, false
	}
	return Power(m.Data[1]), true
}

// OSDName reads Set OSD Name.
func (m Message) OSDName() (string, bool) {
	if !m.is(OpSetOSDName, 1) {
		return "", false
	}
	return string(m.Data[1:]), true
}

// VendorID reads Device Vendor ID: a 24-bit IEEE OUI.
func (m Message) VendorID() (uint32, bool) {
	if !m.is(OpDeviceVendorID, 3) {
		return 0, false
	}
	return uint32(m.Data[1])<<16 | uint32(m.Data[2])<<8 | uint32(m.Data[3]), true
}

// Path reads the path of Active Source, Inactive Source, Set Stream
// Path and Routing Information.
func (m Message) Path() (PhysAddr, bool) {
	o, ok := m.Opcode()
	if !ok || len(m.Data) < 3 {
		return 0, false
	}
	switch o {
	case OpActiveSource, OpInactiveSource, OpSetStreamPath, OpRoutingInformation:
		return m.pathAt(1), true
	}
	return 0, false
}

// RoutingChange reads Routing Change: the old and the new path.
func (m Message) RoutingChange() (from, to PhysAddr, ok bool) {
	if !m.is(OpRoutingChange, 4) {
		return 0, 0, false
	}
	return m.pathAt(1), m.pathAt(3), true
}

// FeatureAborted reads Feature Abort: the opcode that the sender does
// not do, and why.
func (m Message) FeatureAborted() (Opcode, byte, bool) {
	if !m.is(OpFeatureAbort, 2) {
		return 0, 0, false
	}
	return Opcode(m.Data[1]), m.Data[2], true
}

// requests are the opcodes of the requests that a follower must answer:
// with its power for Give Device Power Status, else with Feature Abort.
// The kernel answers Give Physical Address, Give OSD Name, Give Device
// Vendor ID, Get CEC Version, Give Features and Abort itself. Replies
// and notices (Report Power Status, Set OSD Name, Report Audio Status,
// Deck Status, Vendor ID, ...) are not here: they never get Feature
// Abort.
var requests = [256]bool{
	0x05: true, // Tuner Step Increment
	0x06: true, // Tuner Step Decrement
	0x08: true, // Give Tuner Device Status
	0x09: true, // Record On
	0x0b: true, // Record Off
	0x0f: true, // Record TV Screen
	0x1a: true, // Give Deck Status
	0x33: true, // Clear Analogue Timer
	0x34: true, // Set Analogue Timer
	0x41: true, // Play
	0x42: true, // Deck Control
	0x44: true, // User Control Pressed
	0x64: true, // Set OSD String
	0x67: true, // Set Timer Program Title
	0x70: true, // System Audio Mode Request
	0x71: true, // Give Audio Status
	0x7d: true, // Give System Audio Mode Status
	0x89: true, // Vendor Command
	0x8a: true, // Vendor Remote Button Down
	0x8d: true, // Menu Request
	0x8f: true, // Give Device Power Status
	0x91: true, // Get Menu Language
	0x92: true, // Select Analogue Service
	0x93: true, // Select Digital Service
	0x97: true, // Set Digital Timer
	0x99: true, // Clear Digital Timer
	0x9a: true, // Set Audio Rate
	0xa0: true, // Vendor Command With ID
	0xa1: true, // Clear External Timer
	0xa2: true, // Set External Timer
	0xa4: true, // Request Short Audio Descriptor
	0xc3: true, // Request ARC Initiation
	0xc4: true, // Request ARC Termination
}

// Answer gives the answer that a follower at self owes for m, if any:
// Give Device Power Status gets "on", and another request (see
// requests) gets Feature Abort. A broadcast, a reply or a notice gets no
// answer.
func Answer(m Message, self LogAddr) (Message, bool) {
	o, ok := m.Opcode()
	if !ok || m.To != self || m.To == Broadcast || m.From == Broadcast || !requests[o] {
		return Message{}, false
	}
	if o == OpGiveDevicePowerStatus {
		return ReportPowerStatus(m.From, PowerOn), true
	}
	return FeatureAbort(m.From, o, AbortUnrecognized), true
}
