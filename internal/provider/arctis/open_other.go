//go:build !linux

package arctis

import (
	"errors"
	"io"
)

// openNode fails: only Linux has hidraw nodes. On other systems find
// also finds no dongle, so Changes sends one state with Present false.
func openNode(string, bool) (io.ReadWriteCloser, error) {
	return nil, errors.ErrUnsupported
}
