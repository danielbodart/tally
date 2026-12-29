package streamdeck_test

import (
	"fmt"
	"image"
	"image/color"

	"github.com/danielbodart/tally/driver/streamdeck"
)

// This opens the first Stream Deck + of the system, fills its keys and
// its strip, and prints its input events until it is unplugged.
func Example() {
	decks, err := streamdeck.List()
	if err != nil {
		panic(err)
	}
	for _, info := range decks {
		if !info.Model.Supported() {
			continue
		}
		d, err := streamdeck.Open(info.Path)
		if err != nil {
			panic(err)
		}
		defer d.Close()
		_ = d.SetBrightness(60)
		_ = d.FillKeys(color.RGBA{R: 0x2B, G: 0xD4, B: 0x6A, A: 0xFF})
		_ = d.FillStrip(color.RGBA{A: 0xFF})
		for e := range d.Events() {
			switch e.Kind {
			case streamdeck.KeyDown:
				fmt.Println("key", e.Index, "down")
			case streamdeck.DialTurn:
				fmt.Println("dial", e.Index, "turns", e.Ticks)
			case streamdeck.Tap:
				fmt.Println("tap at", e.Pos)
			}
		}
		fmt.Println("deck lost:", d.Err())
		return
	}
}

// A key takes a JPEG of Model.KeySize px. A region of the strip takes a
// JPEG of the size of the region: here the first of the four panels.
func ExampleDeck_SetStripJPEG() {
	d, err := streamdeck.Open("/dev/hidraw3")
	if err != nil {
		panic(err)
	}
	defer d.Close()
	var jpeg []byte // a 200 x 100 JPEG, for example from look/jpeg444
	_ = d.SetStripJPEG(image.Rect(0, 0, 200, 100), jpeg)
}
