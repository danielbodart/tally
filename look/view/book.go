package view

// Book is all that a surface with pages shows, such as a remote with a
// touchscreen: the pages side by side, and the use of its hard keys. It
// is plain data. The adapter of the surface draws it.
type Book struct {
	// Turn makes the surface go to the page Open when it changes. Else the
	// surface stays on the page with the same Name.
	Turn  byte
	Open  int
	Pages []Page
	Keys  []HardKey
}

// Page is one page of a Book. A page that is too tall scrolls.
type Page struct {
	Name  byte   // the same number for the same page when its content changes
	Title string // the words at the bottom of the screen
	Items []Item
	// Pad makes the page a trackpad: a pad, with a short help under it. It
	// has no Items.
	Pad bool
}

// Item is a part of a page that shows a face, and that a finger can touch.
type Item struct {
	ID         byte // what a touch gives back; 0 takes no finger
	X, Y, W, H int  // px, with the gap round the face inside
	// Face is the face of a square item. Face.Hold is not read: Hold and
	// Waiting say what moves, and the surface moves it by itself.
	Face Face
	// Cap, when it is not "", is a small key with only this text, in place of
	// Face: the key of a keyboard. It can be wider than it is high. Dim makes
	// it darker, for a key that is not a letter.
	Cap string
	Dim bool
	// Line, when it is not "", is a line of text in place of Face, such as
	// the text that a person types. Its start is cut if it is too long.
	Line string
	// Hold tells that a long touch acts. The ring grows round the item then.
	Hold bool
	// Waiting tells that tally waits for the device: a ring in the colour of
	// the state word goes round the item.
	Waiting bool
}

// HardKey is the use of one key beside the screen. A key that is not in
// the Book does nothing.
type HardKey struct {
	Code    uint16 // the Linux key code
	Short   bool   // a short press acts
	Long    bool   // a long press acts
	Repeats bool   // the press acts again while the key is down
	// Signal is the infrared code that the surface sends by itself for a
	// short press when tally does not answer. Nil is none.
	Signal *Signal
}

// Signal is an infrared code that a surface can send.
type Signal struct {
	Protocol string // "sky" or "sony"
	Code     uint32
	Frames   int
}
