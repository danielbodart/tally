// Package status makes the faces of the ATEM, camera and headset keys.
// The faces of the generic key are in package face, the panels in
// package panel.
//
// TODO(step 7, step 8): the atem, camera and headset modules give these
// faces as overlays, and this package goes.
package status

// asciiLower lowers A to Z only. For the words that the parsers look for,
// this is what JavaScript's toLowerCase gives.
func asciiLower(s string) string {
	b := []byte(s)
	for i, c := range b {
		if c >= 'A' && c <= 'Z' {
			b[i] = c + 32
		}
	}
	return string(b)
}
