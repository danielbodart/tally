package lirc

import "testing"

// The numbers of linux/lirc.h on the usual systems (amd64, arm64).
func TestIoctlNumbers(t *testing.T) {
	if iocDirShift != 30 {
		t.Skip("not the generic _IOC layout")
	}
	for got, want := range map[uintptr]uintptr{
		getFeatures: 0x80046900, setRecMode: 0x40046912, setSendCarrier: 0x40046913,
		setSendDutyCycle: 0x40046915, setTransmitterMask: 0x40046917, setRecTimeoutReport: 0x40046919,
	} {
		if got != want {
			t.Errorf("%#x, want %#x", got, want)
		}
	}
}

func TestOpenNotLIRC(t *testing.T) {
	if _, err := Open("/dev/null"); err == nil {
		t.Error("/dev/null opened as a LIRC device")
	}
}
