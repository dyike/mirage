//go:build !android

#include "textflag.h"

// Read complete cache lines from aligned, write-combined Vulkan memory.
// dst may have arbitrary alignment. n is a positive multiple of 64.
TEXT ·copyLines(SB), NOSPLIT, $0-24
 MOVQ dst+0(FP), DI
 MOVQ src+8(FP), SI
 MOVQ n+16(FP), CX
 MFENCE
loop:
 MOVNTDQA (SI), X0
 MOVNTDQA 16(SI), X1
 MOVNTDQA 32(SI), X2
 MOVNTDQA 48(SI), X3
 MOVOU X0, (DI)
 MOVOU X1, 16(DI)
 MOVOU X2, 32(DI)
 MOVOU X3, 48(DI)
 ADDQ $64, SI
 ADDQ $64, DI
 SUBQ $64, CX
 JNZ loop
 MFENCE
 RET
