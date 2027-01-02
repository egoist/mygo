//go:build (darwin || linux) && !android

#include "textflag.h"

// void leaf(leafCall *c): calls c.fn with c.a, on C's stack, and puts its
// result in c.a[0].
TEXT ·leaf(SB), NOSPLIT|NOFRAME, $0-0
	PUSHQ BX
	MOVQ  DI, BX
	MOVQ  0(BX), R11
	MOVQ  8(BX), DI
	MOVQ  16(BX), SI
	MOVQ  24(BX), DX
	MOVQ  32(BX), CX
	MOVQ  40(BX), R8
	MOVQ  48(BX), R9
	XORL  AX, AX
	CALL  R11
	MOVQ  AX, 8(BX)
	POPQ  BX
	XORL  AX, AX
	RET

// func leafAddr() uintptr
TEXT ·leafAddr(SB), NOSPLIT, $0-8
	LEAQ ·leaf(SB), AX
	MOVQ AX, ret+0(FP)
	RET

// uintptr_t callback(uintptr_t a[6]), on C's stack: puts a callbackArgs there
// and has callbackGo fill in its result. crosscall2 keeps the registers C
// asks a function to.
TEXT ·callback(SB), NOSPLIT|NOFRAME, $0-0
	PUSHQ BP
	MOVQ  SP, BP
	SUBQ  $64, SP
	MOVQ  DI, 0(SP)
	MOVQ  SI, 8(SP)
	MOVQ  DX, 16(SP)
	MOVQ  CX, 24(SP)
	MOVQ  R8, 32(SP)
	MOVQ  R9, 40(SP)
	MOVQ  ·callbackCall(SB), DI
	MOVQ  (DI), DI
	MOVQ  SP, SI
	XORL  DX, DX
	XORL  CX, CX
	CALL  crosscall2(SB)
	MOVQ  48(SP), AX
	ADDQ  $64, SP
	POPQ  BP
	RET

// func callbackAddr() uintptr
TEXT ·callbackAddr(SB), NOSPLIT, $0-8
	LEAQ ·callback(SB), AX
	MOVQ AX, ret+0(FP)
	RET
