package streamdeck

import (
	"encoding/binary"
	"fmt"
	"image"
	"image/color"
)

// Report IDs and commands of the Stream Deck + (Elgato HID reference).
const (
	reportInput   = 0x01 // input report: keys, touch, encoders
	reportImage   = 0x02 // output report: images
	reportSet     = 0x03 // feature report: setters
	reportVersion = 0x05 // feature report: firmware version (AP2)
	reportSerial  = 0x06 // feature report: serial number

	inputKeys    = 0x00
	inputTouch   = 0x02
	inputEncoder = 0x03

	imageKey   = 0x07
	imageStrip = 0x0c

	setLogo       = 0x02
	setFillLCD    = 0x05
	setFillKey    = 0x06
	setBrightness = 0x08
	setSleep      = 0x0d
)

// The sizes of the reports. Each output report is 1024 bytes, with the
// header first and zeros after the last data byte.
const (
	ReportSize        = 1024
	keyHeaderSize     = 8
	stripHeaderSize   = 16
	featureReportSize = 32
)

// keyReports splits a key image into output reports: 0x02 0x07, the key,
// the last flag, the data size (uint16 LE) and the part (uint16 LE).
func keyReports(m Model, key int, jpeg []byte) ([][]byte, error) {
	if key < 0 || key >= m.Keys {
		return nil, fmt.Errorf("streamdeck: key %d is not 0 to %d", key, m.Keys-1)
	}
	return chunks(jpeg, keyHeaderSize, func(r []byte, part, size int, last bool) {
		r[0], r[1], r[2] = reportImage, imageKey, byte(key)
		r[3] = flag(last)
		binary.LittleEndian.PutUint16(r[4:], uint16(size))
		binary.LittleEndian.PutUint16(r[6:], uint16(part))
	})
}

// stripReports splits an image of a strip region into output reports:
// 0x02 0x0c, x, y, width, height (uint16 LE), the last flag, the part
// (uint16 LE), the data size (uint16 LE) and one reserved byte.
func stripReports(m Model, r image.Rectangle, jpeg []byte) ([][]byte, error) {
	if r.Empty() || !r.In(image.Rectangle{Max: m.Strip}) {
		return nil, fmt.Errorf("streamdeck: region %v is not inside the strip %v", r, m.Strip)
	}
	return chunks(jpeg, stripHeaderSize, func(b []byte, part, size int, last bool) {
		b[0], b[1] = reportImage, imageStrip
		binary.LittleEndian.PutUint16(b[2:], uint16(r.Min.X))
		binary.LittleEndian.PutUint16(b[4:], uint16(r.Min.Y))
		binary.LittleEndian.PutUint16(b[6:], uint16(r.Dx()))
		binary.LittleEndian.PutUint16(b[8:], uint16(r.Dy()))
		b[10] = flag(last)
		binary.LittleEndian.PutUint16(b[11:], uint16(part))
		binary.LittleEndian.PutUint16(b[13:], uint16(size))
	})
}

// chunks cuts data into 1024-byte reports. header writes the header of
// each report.
func chunks(data []byte, headerSize int, header func(r []byte, part, size int, last bool)) ([][]byte, error) {
	if len(data) == 0 {
		return nil, fmt.Errorf("streamdeck: the image is empty")
	}
	max := ReportSize - headerSize
	n := (len(data) + max - 1) / max
	if n > 0x10000 {
		return nil, fmt.Errorf("streamdeck: the image has %d bytes, too many", len(data))
	}
	out := make([][]byte, 0, n)
	for part := 0; part < n; part++ {
		body := data[part*max:]
		if len(body) > max {
			body = body[:max]
		}
		r := make([]byte, ReportSize)
		header(r, part, len(body), part == n-1)
		copy(r[headerSize:], body)
		out = append(out, r)
	}
	return out, nil
}

func flag(b bool) byte {
	if b {
		return 1
	}
	return 0
}

// brightnessReport is 0x03 0x08 <percent>, in 32 bytes, as
// @elgato-stream-deck/core sends it.
func brightnessReport(percent int) ([]byte, error) {
	if percent < 0 || percent > 100 {
		return nil, fmt.Errorf("streamdeck: brightness %d is not 0 to 100", percent)
	}
	r := make([]byte, featureReportSize)
	r[0], r[1], r[2] = reportSet, setBrightness, byte(percent)
	return r, nil
}

// logoReport is 0x03 0x02, in 32 bytes.
func logoReport() []byte {
	r := make([]byte, featureReportSize)
	r[0], r[1] = reportSet, setLogo
	return r
}

// sleepReport is 0x03 0x0d <seconds, int32 LE>, in 32 bytes. 0 turns
// sleep off.
func sleepReport(seconds int) ([]byte, error) {
	if seconds < 0 || seconds > 0x7fffffff {
		return nil, fmt.Errorf("streamdeck: sleep of %d s is not possible", seconds)
	}
	r := make([]byte, featureReportSize)
	r[0], r[1] = reportSet, setSleep
	binary.LittleEndian.PutUint32(r[2:], uint32(seconds))
	return r, nil
}

// fillKeysReport is 0x03 0x05 r g b 0, in 6 bytes. With black it is the
// report that clearPanel of @elgato-stream-deck/core sends
// (0x03 0x05 <panel 0> 0 0 0). It fills the keys.
func fillKeysReport(c color.RGBA) []byte {
	return []byte{reportSet, setFillLCD, c.R, c.G, c.B, 0}
}

// fillKeyReport is 0x03 0x06 key r g b, in 6 bytes, as
// @elgato-stream-deck/core sends it.
func fillKeyReport(m Model, key int, c color.RGBA) ([]byte, error) {
	if key < 0 || key >= m.Keys {
		return nil, fmt.Errorf("streamdeck: key %d is not 0 to %d", key, m.Keys-1)
	}
	return []byte{reportSet, setFillKey, byte(key), c.R, c.G, c.B}, nil
}

// parseString reads the ASCII text of a getter feature report, as
// @elgato-stream-deck/core does: byte 1 is the length of the data after
// byte 1, and the text starts at from.
func parseString(r []byte, from int) (string, error) {
	if len(r) < 2 {
		return "", fmt.Errorf("streamdeck: feature report of %d bytes is too short", len(r))
	}
	end := int(r[1]) + 2
	if end > len(r) {
		end = len(r)
	}
	if from > end {
		return "", nil
	}
	b := r[from:end]
	// The text ends at the first zero byte, if any.
	for i, c := range b {
		if c == 0 {
			b = b[:i]
			break
		}
	}
	return string(b), nil
}
