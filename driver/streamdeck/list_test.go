package streamdeck

import (
	"reflect"
	"testing"
	"testing/fstest"
)

func uevent(id, uniq string) *fstest.MapFile {
	return &fstest.MapFile{Data: []byte("DRIVER=hid-generic\nHID_ID=" + id + "\nHID_NAME=Elgato Systems Stream Deck +\nHID_PHYS=usb-0000:00:14.0-2/input0\nHID_UNIQ=" + uniq + "\nMODALIAS=hid:b0003g0001v00000FD9p00000084\n")}
}

func TestListHidraw(t *testing.T) {
	sys := fstest.MapFS{
		"hidraw10/device/uevent": uevent("0003:00000FD9:00000084", "A00SA2"),
		"hidraw2/device/uevent":  uevent("0003:00000FD9:00000084", "A00SA1"),
		"hidraw3/device/uevent":  uevent("0003:00000FD9:00000080", "MK2"),
		"hidraw4/device/uevent":  uevent("0003:0000046D:0000C52B", "mouse"),
		"hidraw5/device/uevent":  {Data: []byte("HID_ID=broken\n")},
		"hidraw6/nothing":        {Data: nil},
		"other/device/uevent":    uevent("0003:00000FD9:00000084", "X"),
	}
	got, err := listHidraw(sys, "/dev")
	if err != nil {
		t.Fatal(err)
	}
	mk2, _ := ModelByUSB(VendorElgato, 0x0080)
	want := []Info{
		{Model: Plus(), Path: "/dev/hidraw2", Serial: "A00SA1"},
		{Model: mk2, Path: "/dev/hidraw3", Serial: "MK2"},
		{Model: Plus(), Path: "/dev/hidraw10", Serial: "A00SA2"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got  %+v\nwant %+v", got, want)
	}
}

func TestListHidrawEmpty(t *testing.T) {
	got, err := listHidraw(fstest.MapFS{}, "/dev")
	if err != nil || len(got) != 0 {
		t.Errorf("got %+v, %v", got, err)
	}
}

func TestParseUevent(t *testing.T) {
	v, p, s, ok := parseUevent([]byte("HID_ID=0003:00000FD9:00000084\nHID_UNIQ=\n"))
	if !ok || v != 0x0fd9 || p != 0x0084 || s != "" {
		t.Errorf("got %x %x %q %v", v, p, s, ok)
	}
	for _, bad := range []string{"", "HID_ID=0003:0FD9\n", "HID_ID=0003:XYZ:0084\n", "HID_ID=0003:100000:0084\n"} {
		if _, _, _, ok := parseUevent([]byte(bad)); ok {
			t.Errorf("%q: ok", bad)
		}
	}
}
