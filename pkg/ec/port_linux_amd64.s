//go:build linux && amd64

#include "textflag.h"

// func archInb(port uint16) byte
// Reads one byte from the given x86 IO port using the IN instruction.
// The DX register holds the port address; AL receives the byte.
TEXT ·archInb(SB), NOSPLIT, $0-9
	MOVW port+0(FP), DX
	INB      // reads port in DX into AL
	MOVB AL, ret+8(FP)
	RET

// func archOutb(port uint16, val byte)
// Writes one byte to the given x86 IO port using the OUT instruction.
// The DX register holds the port address; AL holds the byte to write.
TEXT ·archOutb(SB), NOSPLIT, $0-3
	MOVW port+0(FP), DX
	MOVB val+2(FP), AX
	OUTB     // writes AL to port in DX
	RET
