//go:build !(linux && amd64)

package ec

import (
	"fmt"
	"runtime"
)

// openPort is unsupported on platforms other than Linux/amd64. Direct x86 IO
// port access via ioperm(2) and the IN/OUT instructions is architecture and
// OS specific; the FIREBAT AM02 (ARB19L-F) is an amd64 board.
func openPort(dataAddr, cmdAddr uint16) (portIO, error) {
	return nil, fmt.Errorf("ec: IO port access unsupported on %s/%s (requires linux/amd64)", runtime.GOOS, runtime.GOARCH)
}
