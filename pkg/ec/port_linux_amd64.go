//go:build linux && amd64

package ec

import (
	"fmt"

	"golang.org/x/sys/unix"
)

// iopermPort provides byte-level IO port access on Linux/amd64 using the
// ioperm(2) syscall to grant the process access to a range of IO ports, then
// the privileged x86 IN/OUT instructions (implemented in port_linux_amd64.s).
//
// This does not rely on the legacy /dev/port character device, which is not
// present on kernels built without CONFIG_DEVPORT (e.g. Talos Linux >= v1.14.0).
//
// The process must have CAP_SYS_RAWIO (running as root in a privileged
// container satisfies this). ioperm only covers ports 0x000-0x3ff, which is
// sufficient for the ACPI EC ports (0x62/0x66).
type iopermPort struct {
	from uint16
	num  uint16
}

// archInb / archOutb are implemented in port_linux_amd64.s.
func archInb(port uint16) byte
func archOutb(port uint16, val byte)

// openPort grants IO permission covering the data and command ports and
// returns a port backed by the raw IN/OUT instructions.
func openPort(dataAddr, cmdAddr uint16) (portIO, error) {
	// Grant access to a contiguous range spanning both ports. The EC ports are
	// adjacent (0x62/0x66) but computing the span keeps this correct for any
	// WithPorts override within the ioperm-addressable range.
	lo, hi := dataAddr, cmdAddr
	if hi < lo {
		lo, hi = hi, lo
	}
	from := lo
	num := hi - lo + 1

	if err := unix.Ioperm(int(from), int(num), 1); err != nil {
		return nil, fmt.Errorf("ioperm(0x%x, %d): %w", from, num, err)
	}

	return &iopermPort{from: from, num: num}, nil
}

func (p *iopermPort) Outb(addr uint16, val byte) {
	archOutb(addr, val)
}

func (p *iopermPort) Inb(addr uint16) byte {
	return archInb(addr)
}

// Close relinquishes the IO port permission granted in openPort.
func (p *iopermPort) Close() error {
	if p.num == 0 {
		return nil
	}
	if err := unix.Ioperm(int(p.from), int(p.num), 0); err != nil {
		return fmt.Errorf("ioperm(0x%x, %d, off): %w", p.from, p.num, err)
	}
	p.num = 0
	return nil
}
