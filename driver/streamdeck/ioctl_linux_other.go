//go:build linux && (mips || mipsle || mips64 || mips64le || ppc64 || ppc64le || sparc64)

package streamdeck

// The _IOC layout of Linux on MIPS, PowerPC and SPARC: 13 size bits and
// 3 direction bits.
const (
	iocWrite     = 4
	iocRead      = 2
	iocSizeShift = 16
	iocDirShift  = 29
)
