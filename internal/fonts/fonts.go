// Package fonts holds the Barlow Condensed fonts that tally draws with.
// They are part of the binary, so a key looks the same on every machine.
// The text measure and the rasteriser both read them from here.
package fonts

import _ "embed"

// Family is the font family name that the SVG templates use.
const Family = "Barlow Condensed"

var (
	//go:embed BarlowCondensed-Medium.ttf
	medium []byte
	//go:embed BarlowCondensed-SemiBold.ttf
	semiBold []byte
	//go:embed BarlowCondensed-Bold.ttf
	bold []byte
	//go:embed OFL.txt
	license string
)

// Weights gives the weights that have a font, lightest first.
func Weights() []int { return []int{500, 600, 700} }

// TTF gives the font file for a weight: 500, 600 or 700. ok is false for
// any other weight. The bytes are shared: do not change them.
func TTF(weight int) (data []byte, ok bool) {
	switch weight {
	case 500:
		return medium, true
	case 600:
		return semiBold, true
	case 700:
		return bold, true
	}
	return nil, false
}

// License gives the SIL Open Font License text of the fonts.
func License() string { return license }
