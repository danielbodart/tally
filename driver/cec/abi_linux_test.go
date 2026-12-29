package cec

import (
	"errors"
	"os"
	"strings"
	"testing"
	"unsafe"
)

// The structs have the sizes and the offsets of linux/cec.h (6.x uapi),
// as gcc gives them on amd64 and arm64.
func TestTheLayoutIsTheKernels(t *testing.T) {
	var m cecMsg
	var l cecLogAddrs
	var e cecEvent
	for _, c := range []struct {
		what      string
		got, want uintptr
	}{
		{"sizeof(struct cec_msg)", unsafe.Sizeof(m), 56},
		{"sizeof(struct cec_caps)", unsafe.Sizeof(cecCaps{}), 76},
		{"sizeof(struct cec_log_addrs)", unsafe.Sizeof(l), 92},
		{"sizeof(struct cec_event)", unsafe.Sizeof(e), 80},
		{"cec_msg.len", unsafe.Offsetof(m.len), 16},
		{"cec_msg.sequence", unsafe.Offsetof(m.sequence), 24},
		{"cec_msg.msg", unsafe.Offsetof(m.msg), 32},
		{"cec_msg.reply", unsafe.Offsetof(m.reply), 48},
		{"cec_msg.rx_status", unsafe.Offsetof(m.rxStatus), 49},
		{"cec_msg.tx_status", unsafe.Offsetof(m.txStatus), 50},
		{"cec_msg.tx_error_cnt", unsafe.Offsetof(m.txErrorCnt), 54},
		{"cec_log_addrs.log_addr_mask", unsafe.Offsetof(l.logAddrMask), 4},
		{"cec_log_addrs.cec_version", unsafe.Offsetof(l.cecVersion), 6},
		{"cec_log_addrs.num_log_addrs", unsafe.Offsetof(l.numLogAddrs), 7},
		{"cec_log_addrs.vendor_id", unsafe.Offsetof(l.vendorID), 8},
		{"cec_log_addrs.flags", unsafe.Offsetof(l.flags), 12},
		{"cec_log_addrs.osd_name", unsafe.Offsetof(l.osdName), 16},
		{"cec_log_addrs.primary_device_type", unsafe.Offsetof(l.primaryDeviceType), 31},
		{"cec_log_addrs.log_addr_type", unsafe.Offsetof(l.logAddrType), 35},
		{"cec_log_addrs.all_device_types", unsafe.Offsetof(l.allDeviceTypes), 39},
		{"cec_log_addrs.features", unsafe.Offsetof(l.features), 43},
		{"cec_event.event", unsafe.Offsetof(e.event), 8},
		{"cec_event.flags", unsafe.Offsetof(e.flags), 12},
		{"cec_event union", unsafe.Offsetof(e.raw), 16},
	} {
		if c.got != c.want {
			t.Errorf("%s = %d, want %d", c.what, c.got, c.want)
		}
	}
}

// The ioctl numbers are _IOC(dir, 'a', nr, size) with the sizes above.
func TestTheIoctlNumbers(t *testing.T) {
	ioc := func(dir, nr, size uintptr) uintptr { return dir<<30 | size<<16 | 'a'<<8 | nr }
	const r, w = 2, 1
	for _, c := range []struct {
		what      string
		got, want uintptr
	}{
		{"CEC_ADAP_G_CAPS", ioctlGCaps, ioc(r|w, 0, unsafe.Sizeof(cecCaps{}))},
		{"CEC_ADAP_G_PHYS_ADDR", ioctlGPhysAddr, ioc(r, 1, 2)},
		{"CEC_ADAP_G_LOG_ADDRS", ioctlGLogAddrs, ioc(r, 3, unsafe.Sizeof(cecLogAddrs{}))},
		{"CEC_ADAP_S_LOG_ADDRS", ioctlSLogAddrs, ioc(r|w, 4, unsafe.Sizeof(cecLogAddrs{}))},
		{"CEC_TRANSMIT", ioctlTransmit, ioc(r|w, 5, unsafe.Sizeof(cecMsg{}))},
		{"CEC_RECEIVE", ioctlReceive, ioc(r|w, 6, unsafe.Sizeof(cecMsg{}))},
		{"CEC_DQEVENT", ioctlDQEvent, ioc(r|w, 7, unsafe.Sizeof(cecEvent{}))},
		{"CEC_G_MODE", ioctlGMode, ioc(r, 8, 4)},
		{"CEC_S_MODE", ioctlSMode, ioc(w, 9, 4)},
	} {
		if c.got != c.want {
			t.Errorf("%s = %#x, want %#x", c.what, c.got, c.want)
		}
	}
}

// A file that is not a CEC adapter, or no file, fails at Open.
func TestOpenNeedsAnAdapter(t *testing.T) {
	if _, err := Open("/dev/null"); err == nil || !strings.Contains(err.Error(), "/dev/null is not a CEC adapter") {
		t.Errorf("/dev/null: %v", err)
	}
	missing := t.TempDir() + "/cec9"
	if _, err := Open(missing); err == nil || !strings.Contains(err.Error(), "cannot open "+missing) {
		t.Errorf("missing: %v", err)
	}
	if _, err := os.Stat("/dev/cec0"); err == nil {
		t.Log("this host has /dev/cec0; the tests do not use it")
	}
}

// A claim holds while the adapter has its mask and its name. Another
// program's addresses, or none, end it.
func TestAClaimHolds(t *testing.T) {
	c := &claim{la: Record1, mask: 1 << Record1, name: "tally"}
	las := func(mask uint16, name string) *cecLogAddrs {
		l := &cecLogAddrs{logAddrMask: mask}
		copy(l.osdName[:], name)
		return l
	}
	if !c.holds(las(1<<Record1, "tally")) {
		t.Error("its own addresses do not hold")
	}
	for _, l := range []*cecLogAddrs{las(0, ""), las(0, "tally"), las(1<<Record1, "CECTester"), las(1<<Record2, "tally")} {
		if c.holds(l) {
			t.Errorf("%#x %q holds", l.logAddrMask, cstr(l.osdName[:]))
		}
	}
}

// When the kernel drops received messages, each transmit that waits
// fails with ErrStatusLost: its result can be lost, and it must not
// wait for ever.
func TestALostStatusFailsTheWaitingTransmits(t *testing.T) {
	a := &Adapter{pending: map[uint32]chan uint8{}}
	chs := []chan uint8{make(chan uint8, 1), make(chan uint8, 1)}
	a.pending[7], a.pending[8] = chs[0], chs[1]
	a.failPending()
	if len(a.pending) != 0 {
		t.Errorf("pending %v", a.pending)
	}
	for _, ch := range chs {
		err := txError(GiveDevicePowerStatus(4), <-ch)
		if !errors.Is(err, ErrStatusLost) || err.Error() != "cec: transmit 04:8f: the status of the transmit was lost" {
			t.Errorf("error %v", err)
		}
	}
}
