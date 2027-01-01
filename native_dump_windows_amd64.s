#include "textflag.h"

TEXT ·dumpContinueAddress(SB),NOSPLIT,$0-8
	LEAQ dumpContinue<>(SB), AX
	MOVQ AX, ret+0(FP)
	RET

// Windows x64 ABI: CX = EXCEPTION_POINTERS*. Go 的继续处理器会先于
// 顶层筛选器退出。不能从 Go 异常栈回调 Go，先检查 NT_TIB 栈边界和异常地址。
TEXT dumpContinue<>(SB),NOSPLIT|NOFRAME,$0
	CMPQ SP, 0x10(GS)
	JB skip
	CMPQ SP, 0x08(GS)
	JAE skip
	MOVQ (CX), AX
	MOVQ 16(AX), DX
	CMPQ DX, ·dumpImageBase(SB)
	JB native
	CMPQ DX, ·dumpImageEnd(SB)
	JB skip
native:
	// 仅处理原生故障，不参与 C++ 异常、调试事件等正常控制流。
	MOVL (AX), DX
	CMPL DX, $0xc0000005
	JE capture
	CMPL DX, $0xc0000006
	JE capture
	CMPL DX, $0xc000001d
	JE capture
	CMPL DX, $0xc0000094
	JNE skip
capture:
	MOVQ ·dumpContinueCallback(SB), AX
	JMP AX
skip:
	XORL AX, AX
	RET

