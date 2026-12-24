//go:build (darwin || linux) && !android

#include "textflag.h"

// void leaf(leafCall *c): calls c.fn with c.a, on C's stack, and puts its
// result in c.a[0].
TEXT ·leaf(SB), NOSPLIT|NOFRAME, $0-0
	STP.W (R29, R30), -32(RSP)
	MOVD  R19, 16(RSP)
	MOVD  RSP, R29
	MOVD  R0, R19
	LDP   24(R19), (R2, R3)
	LDP   40(R19), (R4, R5)
	MOVD  0(R19), R9
	LDP   8(R19), (R0, R1)
	BL    (R9)
	MOVD  R0, 8(R19)
	MOVD  16(RSP), R19
	LDP.P 32(RSP), (R29, R30)
	MOVD  $0, R0
	RET

// func leafAddr() uintptr
TEXT ·leafAddr(SB), NOSPLIT, $0-8
	MOVD $·leaf(SB), R0
	MOVD R0, ret+0(FP)
	RET

// uintptr_t callback(uintptr_t a[6]), on C's stack: puts a callbackArgs there
// and has callbackGo fill in its result. crosscall2 keeps the registers C
// asks a function to, but for R27, which loading a global uses, and R30.
TEXT ·callback(SB), NOSPLIT|NOFRAME, $0-0
	SUB  $80, RSP
	STP  (R0, R1), 0(RSP)
	STP  (R2, R3), 16(RSP)
	STP  (R4, R5), 32(RSP)
	STP  (R27, R30), 56(RSP)
	MOVD R29, 72(RSP)
	MOVD ·callbackCall(SB), R0
	MOVD (R0), R0
	MOVD RSP, R1
	MOVD $0, R2
	MOVD $0, R3
	BL   crosscall2(SB)
	MOVD 48(RSP), R0
	MOVD 72(RSP), R29
	LDP  56(RSP), (R27, R30)
	ADD  $80, RSP
	RET

// func callbackAddr() uintptr
TEXT ·callbackAddr(SB), NOSPLIT, $0-8
	MOVD $·callback(SB), R0
	MOVD R0, ret+0(FP)
	RET
