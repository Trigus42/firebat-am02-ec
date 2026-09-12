//go:build linux && amd64

package ec

import (
	"runtime"
	"sync"
	"testing"

	"golang.org/x/sys/unix"
)

// gettid returns the current OS thread ID.
func gettid() int {
	return unix.Gettid()
}

// lockAndReportThread pins the calling goroutine to its OS thread (mirroring the
// production worker) and reports that thread's TID.
func lockAndReportThread(out chan<- int) {
	runtime.LockOSThread()
	out <- unix.Gettid()
}

// TestIopermPortSingleThread is a regression test for the SIGSEGV that occurred
// when IN/OUT ran on an OS thread that never received the ioperm(2) bitmap.
//
// ioperm grants IO permission to the calling thread only, and Go migrates
// goroutines across threads. The fix pins a single OS thread for all IO. This
// test does not perform real IO (which requires CAP_SYS_RAWIO and would fault
// in CI); instead it verifies the core invariant: every closure dispatched via
// do(), from many concurrent goroutines, executes on one and the same OS thread.
func TestIopermPortSingleThread(t *testing.T) {
	// Build a port with a worker but skip the real ioperm call by constructing
	// it directly and running an equivalent locked-thread worker.
	p := &iopermPort{
		reqs: make(chan func()),
		quit: make(chan struct{}),
		done: make(chan struct{}),
	}

	workerTID := make(chan int, 1)
	go func() {
		lockAndReportThread(workerTID)
		for {
			select {
			case fn := <-p.reqs:
				fn()
			case <-p.quit:
				close(p.done)
				return
			}
		}
	}()
	pinnedTID := <-workerTID
	defer p.Close()

	const goroutines = 16
	const perGoroutine = 50
	var mu sync.Mutex
	seen := map[int]int{}

	var wg sync.WaitGroup
	for g := 0; g < goroutines; g++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < perGoroutine; i++ {
				p.do(func() {
					tid := gettid()
					mu.Lock()
					seen[tid]++
					mu.Unlock()
				})
			}
		}()
	}
	wg.Wait()

	if len(seen) != 1 {
		t.Fatalf("IO ran on %d distinct OS threads %v, want exactly 1 (the pinned worker)", len(seen), seen)
	}
	for tid := range seen {
		if tid != pinnedTID {
			t.Errorf("IO ran on thread %d, want pinned worker thread %d", tid, pinnedTID)
		}
	}
}
