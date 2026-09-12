//go:build linux && amd64

package ec

import (
	"fmt"
	"runtime"

	"golang.org/x/sys/unix"
)

// iopermPort provides byte-level IO port access on Linux/amd64 using the
// ioperm(2) syscall to grant access to a range of IO ports, then the
// privileged x86 IN/OUT instructions (implemented in port_linux_amd64.s).
//
// This does not rely on the legacy /dev/port character device, which is not
// present on kernels built without CONFIG_DEVPORT (e.g. Talos Linux >= v1.14.0).
//
// The process must have CAP_SYS_RAWIO (running as root satisfies this). ioperm
// only covers ports 0x000-0x3ff, which is sufficient for the ACPI EC ports
// (0x62/0x66).
//
// IMPORTANT: ioperm(2) grants the IO permission bitmap to the *calling OS
// thread only*, and the x86 IN/OUT instructions fault (SIGSEGV/GP) on any
// thread without that permission. Go multiplexes goroutines across OS threads
// and migrates them freely, so we cannot simply call ioperm once and then run
// IN/OUT from an arbitrary goroutine. Instead we own a single OS thread that is
// pinned for its entire lifetime (runtime.LockOSThread, never unlocked), grant
// ioperm on that thread, and marshal every IO operation onto it via a channel.
type iopermPort struct {
	from uint16
	num  uint16

	reqs chan func() // IO closures to run on the pinned thread
	quit chan struct{}
	done chan struct{}
}

// archInb / archOutb are implemented in port_linux_amd64.s.
func archInb(port uint16) byte
func archOutb(port uint16, val byte)

// openPort starts a dedicated, OS-thread-locked worker that holds IO permission
// for the data and command ports and executes all IN/OUT on that thread.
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

	p := &iopermPort{
		from: from,
		num:  num,
		reqs: make(chan func()),
		quit: make(chan struct{}),
		done: make(chan struct{}),
	}

	// Result of the initial ioperm, reported back before openPort returns.
	errc := make(chan error, 1)

	go func() {
		// Pin this goroutine to its OS thread for the whole worker lifetime and
		// never unlock it, so the thread (and only this thread) carries the IO
		// permission bitmap and is eventually destroyed when the goroutine exits.
		runtime.LockOSThread()

		if err := unix.Ioperm(int(from), int(num), 1); err != nil {
			errc <- fmt.Errorf("ioperm(0x%x, %d): %w", from, num, err)
			close(p.done)
			return
		}
		errc <- nil

		for {
			select {
			case fn := <-p.reqs:
				fn()
			case <-p.quit:
				// Best-effort: drop the IO permission before the thread dies.
				_ = unix.Ioperm(int(from), int(num), 0)
				close(p.done)
				return
			}
		}
	}()

	if err := <-errc; err != nil {
		return nil, err
	}
	return p, nil
}

// do runs fn on the pinned worker thread and waits for it to complete. All
// IN/OUT must go through here so they execute on the ioperm-privileged thread.
func (p *iopermPort) do(fn func()) {
	select {
	case <-p.done:
		// Worker has exited (Close called); ignore to avoid deadlock.
		return
	default:
	}
	ack := make(chan struct{})
	select {
	case p.reqs <- func() { fn(); close(ack) }:
		<-ack
	case <-p.done:
	}
}

func (p *iopermPort) Outb(addr uint16, val byte) {
	p.do(func() { archOutb(addr, val) })
}

func (p *iopermPort) Inb(addr uint16) byte {
	var v byte
	p.do(func() { v = archInb(addr) })
	return v
}

// Close stops the worker, which relinquishes the IO port permission and lets
// its locked OS thread terminate.
func (p *iopermPort) Close() error {
	select {
	case <-p.done:
		return nil // already closed
	default:
	}
	close(p.quit)
	<-p.done
	return nil
}
