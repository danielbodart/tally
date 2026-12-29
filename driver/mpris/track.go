package mpris

// Track is what the active media player plays. Position and Length are
// in microseconds; -1 is not known.
type Track struct {
	// Status is "Playing", "Paused" or "Stopped", as MPRIS gives it.
	Status, Player, URL, Title, Artist, Album, ArtURL string
	Position, Length                                  int64
}
