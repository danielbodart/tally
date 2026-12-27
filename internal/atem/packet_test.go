package atem

import (
	"bytes"
	"strings"
	"testing"
)

func TestHeaderRoundTrip(t *testing.T) {
	h := header{flags: flagAckRequest | flagAckReply, session: 0x8123, ackID: 7, retransmitFrom: 9, packetID: 32767}
	b := h.packet([]byte{1, 2, 3})
	got, ok := parseHeader(b)
	h.length = 15
	if !ok || got != h {
		t.Fatalf("got %+v, want %+v", got, h)
	}
	if !bytes.Equal(b[12:], []byte{1, 2, 3}) {
		t.Fatalf("payload %x", b[12:])
	}
	if _, ok := parseHeader(b[:11]); ok {
		t.Fatal("an 11-byte packet must not parse")
	}
}

func TestHelloIsTheHelloOfAtemConnection(t *testing.T) {
	want := []byte{0x10, 0x14, 0x53, 0xab, 0x00, 0x00, 0x00, 0x00, 0x00, 0x3a, 0x00, 0x00, 0x01, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00}
	if !bytes.Equal([]byte(hello), want) {
		t.Fatalf("hello %x", hello)
	}
	h, _ := parseHeader([]byte(hello))
	if h.flags != flagNewSessionID || h.length != 20 || h.session != 0x53ab {
		t.Fatalf("hello header %+v", h)
	}
}

func TestAckReplyBytes(t *testing.T) {
	got := header{flags: flagAckReply, session: 0x8123, ackID: 0x0102}.packet(nil)
	want := []byte{0x80, 0x0c, 0x81, 0x23, 0x01, 0x02, 0, 0, 0, 0, 0, 0}
	if !bytes.Equal(got, want) {
		t.Fatalf("ack %x, want %x", got, want)
	}
}

func TestCovered(t *testing.T) {
	cases := []struct {
		ack, id uint16
		want    bool
	}{
		{5, 5, true},
		{5, 4, true},
		{5, 6, false},
		{0, 32767, true},  // just before the wrap
		{32767, 0, false}, // just after the wrap
		{3, 32760, true},
		{16384, 1, true},
		{20000, 1, false}, // more than half the id space before
		{1, 20000, true},  // so it counts as before the wrap
		{100, 16483, false},
	}
	for _, c := range cases {
		if got := covered(c.ack, c.id); got != c.want {
			t.Errorf("covered(%d, %d) = %v, want %v", c.ack, c.id, got, c.want)
		}
	}
}

func TestSplitCommands(t *testing.T) {
	p := appendCommand(nil, Command{Name: "_ver", Data: []byte{0, 2, 0, 30}})
	p = appendCommand(p, Command{Name: "InCm"})
	p = appendCommand(p, Command{Name: "FtbS", Data: []byte{0, 1, 0, 0}})
	cmds, err := splitCommands(p)
	if err != nil {
		t.Fatal(err)
	}
	// InCm has no data: its 8 bytes are not "more than 8", but a command
	// follows it, so it is read.
	if len(cmds) != 3 || cmds[0].Name != "_ver" || cmds[1].Name != "InCm" || cmds[2].Name != "FtbS" {
		t.Fatalf("got %+v", cmds)
	}
	if !bytes.Equal(cmds[2].Data, []byte{0, 1, 0, 0}) {
		t.Fatalf("FtbS data %x", cmds[2].Data)
	}

	// A command of 8 bytes at the end is not read, as in atem-connection.
	last, _ := splitCommands(appendCommand(nil, Command{Name: "InCm"}))
	if len(last) != 0 {
		t.Fatalf("a lone 8-byte command gave %+v", last)
	}

	// A length under 8 ends the payload.
	bad := append(appendCommand(nil, Command{Name: "FtbP", Data: []byte{0, 25}}), 0, 4, 0, 0, 'X', 'X', 'X', 'X', 0)
	cmds, err = splitCommands(bad)
	if err != nil || len(cmds) != 1 {
		t.Fatalf("got %+v, %v", cmds, err)
	}

	// A length past the end is an error; the commands before it stay.
	long := append(appendCommand(nil, Command{Name: "FtbP", Data: []byte{0, 25}}), 0, 40, 0, 0, 'F', 't', 'b', 'S', 0)
	cmds, err = splitCommands(long)
	if err == nil || !strings.Contains(err.Error(), "command FtbS has length 40, but only 9 bytes remain") || len(cmds) != 1 {
		t.Fatalf("got %+v, %v", cmds, err)
	}
}

func TestBuildPayloads(t *testing.T) {
	small := Command{Name: "FtbA", Data: make([]byte, 4)} // 12 bytes
	big := Command{Name: "Big!", Data: make([]byte, 40)}  // 48 bytes
	got, err := buildPayloads([]Command{small, small, small, big, small}, 30)
	if err != nil {
		t.Fatal(err)
	}
	sizes := []int{}
	for _, p := range got {
		sizes = append(sizes, len(p))
	}
	if want := []int{24, 12, 48, 12}; !equalInts(sizes, want) {
		t.Fatalf("sizes %v, want %v", sizes, want)
	}

	if _, err := buildPayloads([]Command{{Name: "Ftb"}}, 100); err == nil {
		t.Fatal("a 3-letter name must fail")
	}
	_, err = buildPayloads([]Command{{Name: "Huge", Data: make([]byte, 2028)}}, 1404)
	if err == nil || err.Error() != "atem: command Huge is too large to send (2036 bytes, maximum is 2035 bytes)" {
		t.Fatalf("got %v", err)
	}
	if p, err := buildPayloads(nil, 100); err != nil || len(p) != 0 {
		t.Fatalf("no commands gave %v, %v", p, err)
	}
}

func equalInts(a, b []int) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
