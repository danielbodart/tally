package view

import "github.com/danielbodart/tally/look/theme"

// The views over the whole strip: the controls (blocks on a grid of 8
// units) and the big view of a dial. Each panel draws its Part of the
// view, as for Strip. The views are values, so two equal views are
// equal with ==.

// Units is the number of grid units of the strip: one unit is 100 px.
const Units = 8

// UnitWidth is the width of one grid unit in px.
const UnitWidth = 100

// MaxParts is the most parts of a cycle, a choice or a status block.
const MaxParts = 6

// BlockKind tells what a block of the controls shows.
type BlockKind int

const (
	BlockNone BlockKind = iota
	// BlockControls shows the source, the name of the controls and their
	// place, such as "Sound 2/5", with the names of the controls above
	// and below. A tap shows the next controls.
	BlockControls
	// BlockButton is one action, with an icon or a label.
	BlockButton
	// BlockCycle shows the value now, and the values. A tap sends the
	// next value.
	BlockCycle
	// BlockChoice splits its span into equal parts. A tap sends the
	// value of its part.
	BlockChoice
	// BlockText is a caption and a large text.
	BlockText
	// BlockStatus is a list of short state lines, each with a dot.
	BlockStatus
	// BlockDial labels the zone of a dial that steps a navigation: Label is
	// what a turn does, Caption what a push does, Icon and Icon2 the two
	// directions.
	BlockDial
)

// Block is one block of the controls.
type Block struct {
	Kind BlockKind
	// Start and Span are the first unit and the number of units.
	Start, Span int
	Icon, Icon2 *theme.Icon
	// Label is the text of a button, the caption of a cycle or a choice,
	// the name of the controls, or the large text of a text block.
	Label string
	// Caption is the source of a controls block, or the caption of a
	// text block.
	Caption string
	// Pos is the place of the controls, such as "2/5". Above and Below
	// name the controls one turn back and one turn on, or "".
	Pos, Above, Below string
	// Value is the value now of a cycle.
	Value string
	// Parts are the values of a cycle, the parts of a choice, or the
	// lines of a status block; Count of them are set. Colors are the
	// swatches of a choice. Tones are the tones of the lines of a status
	// block: the theme gives the colour of each dot ("" is idle).
	Parts  [MaxParts]string
	Colors [MaxParts]string
	Tones  [MaxParts]string
	Count  int
	// On is the part of the value now, or -1.
	On int
	// Pressed shows a tap: -1 none, else the part (0 for a block with no
	// parts).
	Pressed int
	// Warn draws the amber failure border.
	Warn bool
}

// Row is the blocks of one controls, left to right.
type Row struct {
	Blocks [Units]Block
	Count  int
}

// Controls is the controls view: Row shows. A change of the controls
// is a slide of the whole strip (see Frame), not a part of this view.
type Controls struct {
	Row  Row
	Part int
}

// Panels is the number of panels of the strip: one over each dial, each
// 2 units wide.
const Panels = Units / 2

// Frame is the whole strip at one time: the view of each panel. The
// deck gets all the panels of a frame as one image, so they change
// together.
//
// During a slide, a panel with Moving set shows From going out and
// Panels coming in. Shift (0 to 1) is how far the slide came. Dir 1
// brings the new view in from below; -1 brings it from above. All the
// moving panels use the same Shift, so they move as one. A panel that
// does not move shows its view of Panels in place.
type Frame struct {
	Panels [Panels]Panel
	From   [Panels]Panel
	Moving [Panels]bool
	Shift  float64
	Dir    int
}

// Slides tells if a panel of the frame moves.
func (f Frame) Slides() bool {
	for _, m := range f.Moving {
		if m {
			return true
		}
	}
	return false
}

// BigKind tells what a big view shows.
type BigKind int

const (
	// BigLevel is a level: a large number, a bar and two captions.
	BigLevel BigKind = iota
	// BigList is a row of 8 tiles over a list that wraps round.
	BigList
)

// A tile of a big list is TileUnits wide, so BigTiles show at a time.
const (
	TileUnits = 2
	BigTiles  = Units / TileUnits
)

// Tile is one item of a big list.
type Tile struct {
	// Caption is small on top (the value), Name large.
	Caption, Name string
	// Now marks the item now (a white bar and NOW), Live an item that is
	// live (a green dot and LIVE), Selected the highlight.
	Now, Live, Selected bool
	// Seam marks the place where the last item joins the first: a grey
	// line at the left of this tile.
	Seam bool
}

// Big is the big view of a dial.
type Big struct {
	Kind    BigKind
	Caption string
	// Value is the large number, Unit after it ("%").
	Value, Unit string
	// Fraction is the bar, 0 to 1.
	Fraction float64
	Muted    bool
	// Detail and Hint are the captions below the bar, at the left and
	// the right.
	Detail, Hint string
	Icon         *theme.Icon
	// Tiles are the tiles of a list; Count of them are set.
	Tiles [Units]Tile
	Count int
	// Left is the part of the hold time that is left, 0 to 1: a thin bar
	// at the bottom. 0 is no bar.
	Left float64
	Part int
}
