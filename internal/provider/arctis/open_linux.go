package arctis

import (
	"io"
	"os"
	"syscall"
)

// openNode opens a hidraw node: read and write for the commands, read
// only for the events. It takes no lock: other programs can share the
// node.
func openNode(path string, write bool) (io.ReadWriteCloser, error) {
	flag := os.O_RDONLY
	if write {
		flag = os.O_RDWR
	}
	return os.OpenFile(path, flag|syscall.O_CLOEXEC, 0)
}
