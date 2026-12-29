package streamdeck

import (
	"image"
	"reflect"
	"testing"
)

// The reports as hidraw gives them: report ID 0x01 first, then the
// command, the length (uint16 LE) and the data. Real reports are 512
// bytes, with zeros after the data.
func report(b ...byte) []byte {
	r := make([]byte, 512)
	copy(r, b)
	return r
}

func keys(states ...byte) []byte {
	return report(append([]byte{0x01, 0x00, 0x08, 0x00}, states...)...)
}

func TestParseKeys(t *testing.T) {
	p := NewParser(Plus())
	steps := []struct {
		report []byte
		want   []Event
	}{
		{keys(0, 0, 0, 0, 0, 0, 0, 0), nil},
		{keys(1, 0, 0, 0, 0, 0, 0, 0), []Event{{Kind: KeyDown, Index: 0, At: at}}},
		// The same state again gives nothing.
		{keys(1, 0, 0, 0, 0, 0, 0, 0), nil},
		{keys(1, 0, 0, 0, 0, 0, 1, 1), []Event{{Kind: KeyDown, Index: 6, At: at}, {Kind: KeyDown, Index: 7, At: at}}},
		{keys(0, 0, 0, 0, 0, 0, 1, 0), []Event{{Kind: KeyUp, Index: 0, At: at}, {Kind: KeyUp, Index: 7, At: at}}},
		{keys(0, 0, 0, 0, 0, 0, 0, 0), []Event{{Kind: KeyUp, Index: 6, At: at}}},
	}
	for i, s := range steps {
		if got := p.Parse(s.report, at, nil); !reflect.DeepEqual(got, s.want) {
			t.Errorf("step %d: got %+v, want %+v", i, got, s.want)
		}
	}
}

func TestParseEncoders(t *testing.T) {
	p := NewParser(Plus())
	press := func(s ...byte) []byte { return report(append([]byte{0x01, 0x03, 0x05, 0x00, 0x00}, s...)...) }
	turn := func(s ...byte) []byte { return report(append([]byte{0x01, 0x03, 0x05, 0x00, 0x01}, s...)...) }
	steps := []struct {
		report []byte
		want   []Event
	}{
		{press(0, 1, 0, 0), []Event{{Kind: DialDown, Index: 1, At: at}}},
		{press(0, 1, 0, 1), []Event{{Kind: DialDown, Index: 3, At: at}}},
		{press(0, 0, 0, 0), []Event{{Kind: DialUp, Index: 1, At: at}, {Kind: DialUp, Index: 3, At: at}}},
		{turn(1, 0, 0, 0), []Event{{Kind: DialTurn, Index: 0, Ticks: 1, At: at}}},
		// Ticks are int8: 0xfd is -3. One report can turn more than one dial.
		{turn(0, 0xfd, 4, 0x80), []Event{
			{Kind: DialTurn, Index: 1, Ticks: -3, At: at},
			{Kind: DialTurn, Index: 2, Ticks: 4, At: at},
			{Kind: DialTurn, Index: 3, Ticks: -128, At: at},
		}},
		{turn(0, 0, 0, 0), nil},
		// A turn does not change the press state.
		{press(0, 0, 0, 0), nil},
	}
	for i, s := range steps {
		if got := p.Parse(s.report, at, nil); !reflect.DeepEqual(got, s.want) {
			t.Errorf("step %d: got %+v, want %+v", i, got, s.want)
		}
	}
}

func TestParseTouch(t *testing.T) {
	p := NewParser(Plus())
	cases := []struct {
		name   string
		report []byte
		want   []Event
	}{
		// 01 02 <len 0a 00> <type> <reserved> <x16> <y16>
		{"tap", report(0x01, 0x02, 0x0a, 0x00, 0x01, 0x00, 0x2c, 0x01, 0x32, 0x00),
			[]Event{{Kind: Tap, Pos: image.Pt(300, 50), At: at}}},
		{"long tap", report(0x01, 0x02, 0x0a, 0x00, 0x02, 0x00, 0x1f, 0x03, 0x63, 0x00),
			[]Event{{Kind: LongTap, Pos: image.Pt(799, 99), At: at}}},
		// 01 02 <len 0e 00> 03 <reserved> <x16> <y16> <end x16> <end y16>
		{"swipe", report(0x01, 0x02, 0x0e, 0x00, 0x03, 0x00, 0x0a, 0x00, 0x14, 0x00, 0x90, 0x01, 0x1e, 0x00),
			[]Event{{Kind: Swipe, Pos: image.Pt(10, 20), End: image.Pt(400, 30), At: at}}},
		{"unknown type", report(0x01, 0x02, 0x0a, 0x00, 0x07, 0x00, 0x01, 0x00, 0x01, 0x00), nil},
	}
	for _, c := range cases {
		if got := p.Parse(c.report, at, nil); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: got %+v, want %+v", c.name, got, c.want)
		}
	}
}

func TestParseIgnores(t *testing.T) {
	p := NewParser(Plus())
	for name, r := range map[string][]byte{
		"empty":           nil,
		"one byte":        {0x01},
		"other report ID": {0x02, 0x00, 0x08, 0x00, 1, 1, 1, 1, 1, 1, 1, 1},
		"short keys":      {0x01, 0x00, 0x08, 0x00, 1, 1},
		"short encoder":   {0x01, 0x03, 0x05, 0x00},
		"short turn":      {0x01, 0x03, 0x05, 0x00, 0x01, 1},
		"short touch":     {0x01, 0x02, 0x0a, 0x00, 0x01, 0x00, 0x01},
		"short swipe":     {0x01, 0x02, 0x0e, 0x00, 0x03, 0x00, 1, 0, 1, 0, 1, 0},
		"unknown command": report(0x01, 0x04, 0x02, 0x00, 1, 1),
		"unknown encoder": report(0x01, 0x03, 0x05, 0x00, 0x02, 1, 1, 1, 1),
	} {
		if got := p.Parse(r, at, nil); len(got) != 0 {
			t.Errorf("%s: got %+v", name, got)
		}
	}
	// A short keys report does not change the kept state.
	if got := p.Parse(keys(1, 0, 0, 0, 0, 0, 0, 0), at, nil); len(got) != 1 || got[0].Kind != KeyDown {
		t.Errorf("after the short reports: %+v", got)
	}
}

func TestParseAppends(t *testing.T) {
	p := NewParser(Plus())
	out := []Event{{Kind: Tap}}
	out = p.Parse(keys(0, 1, 0, 0, 0, 0, 0, 0), at, out)
	if len(out) != 2 || out[1].Kind != KeyDown || out[1].Index != 1 {
		t.Errorf("got %+v", out)
	}
}
