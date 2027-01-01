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
	// Stay keeps the display on: a press that began on the surface runs.
	Stay bool
	// App tells that the pages are those of an app.
	App bool
}

// The screen of a surface with pages, in px. The title is at its bottom.
const (
	BookWidth, BookHeight = 240, 320
	TitleHeight           = 26
)

// Page is one page of a Book. A page that is too tall scrolls.
type Page struct {
	Name  byte   // the same number for the same page when its content changes
	Title string // the words at the bottom of the screen
	Items []Item
	// Top is the place in px to scroll to, while the person did not scroll the
	// page.
	Top int
	// Pad makes the page a trackpad: a pad on the whole screen, with a short
	// help in it. It has no Items, and no Title.
	Pad bool
	// Gamepad makes the page a gamepad. The surface tells where the finger is,
	// and how a person holds it: sideways, with its top to the left. The page
	// has the whole screen, with no Title. Its Items have a Cap, a Stick or
	// Hints, and their words are turned for the person.
	Gamepad bool
	// Sideways makes the page one for a person who holds the surface as for a
	// gamepad. The page has the whole screen, with no Title, and its Items have a Cap.
	Sideways bool
}

// Item is a part of a page that shows a face, and that a finger can touch.
type Item struct {
	ID         byte // what a touch gives back; 0 takes no finger
	X, Y, W, H int  // px, with the gap round the face inside
	// Face is the face of an item, which can be wider than it is high.
	// Face.Hold is not read: Hold and
	// Running say what moves, and the surface moves it by itself.
	Face Face
	// Cap, when it is not "", is a small key with only this text, in place of
	// Face: the key of a keyboard. It can be wider than it is high. Dim makes
	// it darker, for a key that is not a letter.
	Cap string
	Dim bool
	// Color, when it is not "", makes a Cap a gamepad button with a letter of this
	// colour. It is filled with the colour while it is lit.
	Color string
	// Stick, when it is not 0, is a pad with a knob, in place of Face.
	Stick Stick
	// Reach is how far the knob of a Stick goes from the middle, in px.
	Reach int
	// Hints, when there are some, are a short help, in place of Face.
	Hints []Hint
	// Step, when it is not nil, is a row of the work queue, in place of Face.
	Step *StepRow
	// Hold tells that a long touch acts. The ring grows round the item then.
	Hold bool
	// InView tells that the item shows in full when its page comes on the
	// screen. The page scrolls for it only if it must, and never while a
	// person looks at the page.
	InView bool
	// Running tells that the item runs: the ring of theme.RunningTone goes
	// round it.
	Running bool
	// Ring is the number of that ring. It starts at the top in the first book
	// that has it. Items with the same number go round together.
	Ring byte
}

// Stick is a stick of a gamepad.
type Stick byte

const (
	TiltX      Stick = iota + 1 // a bar: the tilt of the surface moves the knob across the screen
	TiltY                       // and up and down
	ThumbStick                  // a round field: a finger moves the knob
)

// Hint tells what a key or a gesture does.
type Hint struct{ Key, Does string }

// StepRow is an entry of the work queue. Title, on the first row in view, names
// what runs.
type StepRow struct {
	StripStep
	Title string
}

// HardKey is the use of one key beside the screen. A key that is not in
// the Book does nothing.
type HardKey struct {
	Code    uint16 // the Linux key code
	Short   bool   // a short press acts
	Long    bool   // a long press acts
	Repeats bool   // the press acts again while the key is down
	Held    bool   // on a Gamepad page, only its state counts, up or down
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
