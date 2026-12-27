package arm7

import (
	"encoding/binary"
	"fmt"
	"os"
	"reflect"
	"unsafe"

	"github.com/aabalke/gojit"
	"github.com/aabalke/guac/common/debug"
	"github.com/aabalke/queso"
	"golang.org/x/exp/constraints"
)

type Cpu struct {
	Bus          Bus
	Mem          Mem
	TestJit, Jit *Jit
	CyclesFunc   func(addr, width, seq uint32, inst bool)
	IdleFunc     func(cycles int64)
	PcPtr        unsafe.Pointer
	Reg          Reg
	Op           [2]uint32
	Seq          uint32
	Isa          queso.Isa
	Halted       bool
	LastWasDma   bool
	IrqLine      bool
	Reload       bool
	LowVector    bool
	Timestamp    int64
	Leftover     int64

	IsArm9 bool

	OpAddr [2]uint32

	Printer func() string
}

type Mem interface {
	Read8(addr uint32) uint32
	Read16(addr uint32) uint32
	Read32(addr uint32) uint32
	Write8(addr uint32, v uint8)
	Write16(addr uint32, v uint16)
	Write32(addr, v uint32)
	ReadPtr(addr uint32) unsafe.Pointer
	WritePtr(addr uint32) unsafe.Pointer
}

type Bus interface {
	Mem
	Read32Block(addr, seq uint32) uint32
	Write32Block(addr, v, seq uint32)
}

type Reg struct {
	R    [16]uint32
	CPSR Cond

	SP   [6]uint32
	LR   [6]uint32
	FIQ  [5]uint32 // r8 - r12
	USR  [5]uint32 // r8 - r12
	SPSR [6]Cond
}

type Cond struct {
	Mode                   CpuMode
	N, Z, C, V, Q, I, F, T bool
}

//go:nosplit
func (c *Cond) Get() uint32 {
	v := uint32(c.Mode) | 0x10

	if c.N {
		v |= 1 << N
	}
	if c.Z {
		v |= 1 << Z
	}
	if c.C {
		v |= 1 << C
	}
	if c.V {
		v |= 1 << V
	}
	if c.Q {
		v |= 1 << Q
	}
	if c.I {
		v |= 1 << I
	}
	if c.F {
		v |= 1 << F
	}
	if c.T {
		v |= 1 << T
	}

	return v
}

//go:nosplit
func (c *Cond) Set(v uint32) {
	c.N = (v>>N)&1 != 0
	c.Z = (v>>Z)&1 != 0
	c.C = (v>>C)&1 != 0
	c.V = (v>>V)&1 != 0
	c.Q = (v>>Q)&1 != 0
	c.I = (v>>I)&1 != 0
	c.F = (v>>F)&1 != 0
	c.T = (v>>T)&1 != 0
	c.Mode = CpuMode((v & 0x1F) | 0x10)
}

const (
	SP = 13
	LR = 14
	PC = 15

	N = 31
	Z = 30
	C = 29
	V = 28
	Q = 27
	I = 7
	F = 6
	T = 5

	NONSEQ = 0
	SEQ    = 1
)

type CpuMode uint32

const (
	MODE_USR CpuMode = 0x10
	MODE_FIQ CpuMode = 0x11
	MODE_IRQ CpuMode = 0x12
	MODE_SWI CpuMode = 0x13
	MODE_ABT CpuMode = 0x17
	MODE_UND CpuMode = 0x1B
	MODE_SYS CpuMode = 0x1F
)

//go:nosplit
func ModeBank(mode CpuMode) uint32 {
	switch mode | 0x10 {
	case MODE_USR, MODE_SYS:
		return 0
	case MODE_FIQ:
		return 1
	case MODE_IRQ:
		return 2
	case MODE_SWI:
		return 3
	case MODE_ABT:
		return 4
	case MODE_UND:
		return 5
	default:
		panic(fmt.Sprintf("not possible mode bank %02X", mode))
	}
}

type ExceptionVector uint32

const (
	VEC_RES ExceptionVector = 0xFFFF0000
	VEC_UND ExceptionVector = 0xFFFF0004
	VEC_SWI ExceptionVector = 0xFFFF0008
	VEC_PRE ExceptionVector = 0xFFFF000C
	VEC_IRQ ExceptionVector = 0xFFFF0018
	VEC_FIQ ExceptionVector = 0xFFFF001C
)

func (c *Cond) CheckCond(cond uint32) bool {
	switch cond {
	case 0xE, 0xF: // AL (always) and RESERVED
		return true
	case 0x0: // EQ
		return c.Z
	case 0x1: // NE
		return !c.Z
	case 0x2: // CS/HS
		return c.C
	case 0x3: // CC/LO
		return !c.C
	case 0x4: // MI
		return c.N
	case 0x5: // PL
		return !c.N
	case 0x6: // VS
		return c.V
	case 0x7: // VC
		return !c.V
	case 0x8: // HI
		return c.C && !c.Z
	case 0x9: // LS
		return !c.C || c.Z
	case 0xA: // GE
		return c.N == c.V
	case 0xB: // LT
		return c.N != c.V
	case 0xC: // GT
		return !c.Z && (c.N == c.V)
	case 0xD: // LE
		return c.Z || (c.N != c.V)
	default:
		panic("not possible")
	}
}

func NewCpu(mem Mem, jitConfig JitConfig, cycles func(addr, width, seq uint32, inst bool), idle func(cycles int64)) *Cpu {
	c := &Cpu{
		Mem:        mem,
		CyclesFunc: cycles,
		IdleFunc:   idle,
		LowVector:  true,
	}

	c.Isa = queso.Isa{
		Arch:            queso.ARMv4T,
		Order:           binary.BigEndian,
		RegisterNaming:  queso.ConventionNaming,
		UndefinedOutput: "unknown",
		HexOffset:       true,
	}

	cpuPtrs := GetCpuPtrs(c)

	if jitConfig.Enabled {
		c.Jit = NewJit(c, mem, jitConfig, cpuPtrs)
	} else {
		c.TestJit = NewJit(c, mem, jitConfig, cpuPtrs)
	}

	c.Bus = &Bus7{
		c: c,
	}

	return c
}

func GetCpuPtrs(cpu *Cpu) CpuPtrs {
	var (
		reg  = int32(unsafe.Offsetof(Cpu{}.Reg))
		r    = reg + int32(unsafe.Offsetof(Reg{}.R))
		cpsr = reg + int32(unsafe.Offsetof(Reg{}.CPSR))
		op   = int32(unsafe.Offsetof(Cpu{}.Op))
	)

	c := CpuPtrs{
		Mode:    gojit.Indirect{Base: CPU, Offset: cpsr + int32(unsafe.Offsetof(Cond{}.Mode)), Bits: 32},
		N:       gojit.Indirect{Base: CPU, Offset: cpsr + int32(unsafe.Offsetof(Cond{}.N)), Bits: 8},
		Z:       gojit.Indirect{Base: CPU, Offset: cpsr + int32(unsafe.Offsetof(Cond{}.Z)), Bits: 8},
		C:       gojit.Indirect{Base: CPU, Offset: cpsr + int32(unsafe.Offsetof(Cond{}.C)), Bits: 8},
		V:       gojit.Indirect{Base: CPU, Offset: cpsr + int32(unsafe.Offsetof(Cond{}.V)), Bits: 8},
		Q:       gojit.Indirect{Base: CPU, Offset: cpsr + int32(unsafe.Offsetof(Cond{}.Q)), Bits: 8},
		T:       gojit.Indirect{Base: CPU, Offset: cpsr + int32(unsafe.Offsetof(Cond{}.T)), Bits: 8},
		IrqLine: gojit.Indirect{Base: CPU, Offset: int32(unsafe.Offsetof(Cpu{}.IrqLine)), Bits: 8},
		Reload:  gojit.Indirect{Base: CPU, Offset: int32(unsafe.Offsetof(Cpu{}.Reload)), Bits: 8},
		Seq:     gojit.Indirect{Base: CPU, Offset: int32(unsafe.Offsetof(Cpu{}.Seq)), Bits: 32},
		PcPtr:   gojit.Indirect{Base: CPU, Offset: int32(unsafe.Offsetof(Cpu{}.PcPtr)), Bits: 64},
		Spsr:    uintptr(unsafe.Pointer(&cpu.Reg.SPSR)),
		Cpsr:    uintptr(unsafe.Pointer(&cpu.Reg.CPSR)),
		Cpu:     uintptr(unsafe.Pointer(cpu)),
	}

	for i := range 16 {
		c.R[i] = gojit.Indirect{Base: CPU, Offset: r + int32(i*4), Bits: 32}
	}

	for i := range 2 {
		c.Op[i] = gojit.Indirect{Base: CPU, Offset: op + int32(i*4), Bits: 32}
	}

	return c
}

func (c *Cpu) DoIrq() {
	var (
		cpsr  = &c.Reg.CPSR
		thumb = cpsr.T
		addr  = uint32(VEC_IRQ)
		seq   = c.Seq
	)

	c.Seq = SEQ

	// prefetch next instruction for proper timing
	if thumb {
		c.Cycles(c.Reg.R[PC], 2, seq, true)
	} else {
		c.Cycles(c.Reg.R[PC], 4, seq, true)
	}

	c.ModeSwitch(cpsr.Mode, MODE_IRQ)

	i := ModeBank(MODE_IRQ)
	c.Reg.SPSR[i] = *cpsr

	c.Reg.R[LR] = c.Reg.R[PC]
	if !thumb {
		c.Reg.R[LR] -= 4
	}

	cpsr.Mode = MODE_IRQ
	cpsr.T = false
	cpsr.I = true

	if c.LowVector {
		addr &= 0xFFFF
	}

	c.Reg.R[PC] = addr
}

func (c *Cpu) Step() {
	p1(c.Op[0], c.OpAddr[0])

	if c.IrqLine {

		//panic("irq7")

		c.Halted = false

		if !c.Reg.CPSR.I {
			c.DoIrq()
			c.ReloadPipe()
		}
	}

	inst := c.Op[0]

	seq := c.Seq
	c.Seq = SEQ
	c.Op[0] = c.Op[1]
	c.OpAddr[0] = c.OpAddr[1]

	w := uint32(4)
	if c.Reg.CPSR.T {
		w = 2
	}

	c.Cycles(c.Reg.R[PC], w, seq, true)

	if c.PcPtr == nil {
		if w == 4 {
			c.Op[1] = c.Mem.Read32(c.Reg.R[PC])
		} else {
			c.Op[1] = c.Mem.Read16(c.Reg.R[PC])
		}
	} else {
		// 0xFFFF_FFFF uint32, 0xFFFF uint16
		mask := uint32(0xFFFF_FFFF >> ((w & 2) * 8))
		c.Op[1] = *(*uint32)(c.PcPtr) & mask
	}

	c.OpAddr[1] = c.Reg.R[PC]

	//fmt.Printf("PC %08X OP %08X %s\n", c.Reg.R[15], inst, c.DecodeOp(inst, w == 2))

	if w == 4 {
		c.DecodeArm(inst)
	} else {
		c.DecodeThumb(inst)
	}

	if c.Reload {
		c.ReloadPipe()
	} else {
		c.Reg.R[PC] += w
		if c.PcPtr != nil {
			c.PcPtr = unsafe.Add(c.PcPtr, w)
		}
	}

	if w == 4 && (((inst>>27)&1 != 0) || (inst>>12)&0xF == 0xF) {
		if c.Jit != nil {
			w := uint32(4)
			if c.Reg.CPSR.T {
				w = 2
			}

			jitted := c.Jit.TryJit(c.Reg.R[PC], w)
			if !jitted {
				c.Jit.UpdateMetrics(c.Reg.R[PC], w)
			}
		}
	}

	p2(c)
}

// var cnt, mask, min_cnt, max_cnt = 0, 0x0, 334280, min_cnt + 25
// var cnt, mask, min_cnt, max_cnt = 0, 0x0, 327980, min_cnt + 1_000
// var cnt, mask, min_cnt, max_cnt = 0, 0x0, 0, min_cnt + 1_000_000
// var cnt, mask, min_cnt, max_cnt = 0, 0xFF, 0, min_cnt + 10_000_000
var cnt, mask, min_cnt, max_cnt = 0, 0, 333_000, min_cnt + 10000

const isPrinting = !true

func p1(inst, addr uint32) {
	if !isPrinting {
		return
	}

	debug.B[2] = cnt >= min_cnt

	if cnt < min_cnt {
		return
	}

	if cnt&mask != 0 {
		return
	}

	fmt.Printf("%08d,%08X,%08X,", cnt, addr, inst)
}

func p2(c *Cpu) {
	if !isPrinting {
		return
	}
	defer func() {
		if cnt >= max_cnt {
			os.Exit(0)
		}
		cnt++

		//debug.B[1] = cnt >= 1034
	}()

	if cnt < min_cnt {
		return
	}

	if cnt&mask != 0 {
		return
	}

	fmt.Printf("%08d,%s\n", c.Timestamp, c.Printer())
}

func (c *Cpu) ReloadPipe() {
	w := uint32(4)
	if c.Reg.CPSR.T {
		w = 2
	}
	pc := c.Reg.R[PC] &^ (w - 1)

	c.PcPtr = c.Mem.ReadPtr(pc)

	c.Cycles(pc+0, w, NONSEQ, true)
	c.Cycles(pc+w, w, SEQ, true)

	if c.PcPtr == nil {
		c.Op[0] = c.Mem.Read32(pc + 0)
		c.Op[1] = c.Mem.Read32(pc + w)
	} else {
		// 0xFFFF_FFFF uint32, 0xFFFF uint16
		mask := uint32(0xFFFF_FFFF >> ((w & 2) * 8))
		c.Op[0] = *(*uint32)(c.PcPtr) & mask
		c.PcPtr = unsafe.Add(c.PcPtr, w)
		c.Op[1] = *(*uint32)(c.PcPtr) & mask
		c.PcPtr = unsafe.Add(c.PcPtr, w)
	}

	c.OpAddr[0] = pc
	c.OpAddr[1] = pc + w

	c.Reg.R[PC] += w * 2
	c.Seq = SEQ
	c.Reload = false

	//if c.Jit != nil {
	//	w := uint32(4)
	//	if c.Reg.CPSR.T {
	//		w = 2
	//	}
	//	jitted := c.Jit.TryJit(c.Reg.R[PC], w)
	//	if !jitted {
	//		c.Jit.UpdateMetrics(c.Reg.R[PC], w)
	//	}
	//}
}

func (c *Cpu) ReloadPipeSpecial() {
	panic("reload pipe special, seems to cause 3x the cycles")

	w := uint32(4)
	if c.Reg.CPSR.T {
		w = 2
	}
	pc := c.Reg.R[PC] &^ (w - 1)

	c.PcPtr = c.Mem.ReadPtr(pc)

	c.Cycles(pc+0, w, NONSEQ, true)
	c.Cycles(pc+w, w, SEQ, true)

	if c.PcPtr == nil {
		c.Op[0] = c.Mem.Read32(pc + 0)
		c.Op[1] = c.Mem.Read32(pc + w)
	} else {
		// 0xFFFF_FFFF uint32, 0xFFFF uint16
		mask := uint32(0xFFFF_FFFF >> ((w & 2) * 8))
		c.Op[0] = *(*uint32)(c.PcPtr) & mask
		c.PcPtr = unsafe.Add(c.PcPtr, w)
		c.Op[1] = *(*uint32)(c.PcPtr) & mask
		c.PcPtr = unsafe.Add(c.PcPtr, w)
	}

	c.OpAddr[0] = pc
	c.OpAddr[1] = pc + w

	c.Reg.R[PC] += w * 2
	c.Seq = SEQ
	c.Reload = false

	//w2 := uint32(4)
	//if c.Reg.CPSR.T {
	//	w2 = 2
	//}
	//jitted := c.Jit.TryJit(c.Reg.R[PC], w2)
	//if !jitted {
	//	c.Jit.UpdateMetrics(c.Reg.R[PC], w2)
	//}
}

func (c *Cpu) ToggleThumb() {
	c.Reg.CPSR.T = c.Reg.R[PC]&1 != 0

	c.Reload = true

	if c.Reg.CPSR.T {
		c.Reg.R[PC] &^= 1
		return
	}
	c.Reg.R[PC] &^= 3
}

func (c *Cpu) Write8(addr uint32, v uint8)         { c.Bus.Write8(addr, v) }
func (c *Cpu) Write16(addr uint32, v uint16)       { c.Bus.Write16(addr, v) }
func (c *Cpu) Write32(addr, v uint32)              { c.Bus.Write32(addr, v) }
func (c *Cpu) Write32Block(addr, v, seq uint32)    { c.Bus.Write32Block(addr, v, seq) }
func (c *Cpu) Read8(addr uint32) uint32            { return c.Bus.Read8(addr) }
func (c *Cpu) Read16(addr uint32) uint32           { return c.Bus.Read16(addr) }
func (c *Cpu) Read32(addr uint32) uint32           { return c.Bus.Read32(addr) }
func (c *Cpu) Read32Block(addr, seq uint32) uint32 { return c.Bus.Read32Block(addr, seq) }
func (c *Cpu) ReadPtr(addr uint32) unsafe.Pointer  { panic("not possible") }
func (c *Cpu) WritePtr(addr uint32) unsafe.Pointer { panic("not possible") }

//go:nosplit
func (c *Cpu) idleMul(rs uint32, sign bool) int64 {
	if c.IsArm9 {
		return 3
	}

	cycles := int64(1)
	mask := uint32(0xFFFFFF00)
	for {
		rs &= mask
		if rs == 0 {
			break
		}
		if sign && (rs == mask) {
			break
		}
		mask <<= 8
		cycles++
	}
	return cycles
}

func (c *Cpu) ModeSwitch(curr, next CpuMode) {
	// NOTE: do not reload pipe after calling mode switch

	r := &c.Reg.R

	if curr != MODE_FIQ {
		for i := range 5 {
			c.Reg.USR[i] = r[8+i]
		}
	}

	c.Reg.SP[ModeBank(curr)] = r[SP]
	c.Reg.LR[ModeBank(curr)] = r[LR]

	if curr == MODE_FIQ {
		for i := range 5 {
			c.Reg.FIQ[i] = r[8+i]
		}
	}

	if next != MODE_FIQ {
		for i := range 5 {
			r[8+i] = c.Reg.USR[i]
		}
	}

	r[SP] = c.Reg.SP[ModeBank(next)]
	r[LR] = c.Reg.LR[ModeBank(next)]

	if next == MODE_FIQ {
		for i := range 5 {
			r[8+i] = c.Reg.FIQ[i]
		}
	}
}

func (c *Cpu) Exception(addr ExceptionVector, mode CpuMode) {
	cpsr := &c.Reg.CPSR
	thumb := cpsr.T

	c.ModeSwitch(cpsr.Mode, mode)

	i := ModeBank(mode)
	c.Reg.SPSR[i] = *cpsr

	if thumb {
		c.Reg.R[LR] = c.Reg.R[PC] - 2
	} else {
		c.Reg.R[LR] = c.Reg.R[PC] - 4
	}

	cpsr.Mode = mode
	cpsr.T = false
	cpsr.I = true
	if mode == MODE_FIQ {
		cpsr.F = true
	}

	if c.LowVector {
		addr &= 0xFFFF
	}

	c.Reg.R[PC] = uint32(addr)

	c.Reload = true
}

func (c *Cpu) ExitException(mode CpuMode) {
	c.Reg.CPSR = c.Reg.SPSR[ModeBank(mode)]
	c.ModeSwitch(mode, c.Reg.CPSR.Mode)
}

func (c *Cpu) Idle(cycles int64)                   { c.IdleFunc(cycles) }
func (c *Cpu) Cycles(pc, w, seq uint32, inst bool) { c.CyclesFunc(pc, w, seq, inst) }

func (c *Cpu) UseJit[T constraints.Unsigned](op T) {
	j := c.TestJit

	if j == nil {
		panic("attemped to test jit with jit active (no test jit present)")
	}

	j.TestingCnt++

	fmt.Printf("starting test cnt %08d, op %08X\n", j.TestingCnt, op)

	asm, err := gojit.New(j.Config.NativePageSize)
	if err != nil {
		panic(err)
	}

	j.Assembler = asm

	j.MovAbs(uint64(uintptr(unsafe.Pointer(j))), JIT)
	j.MovAbs(uint64(j.C.Cpu), CPU)

	switch reflect.TypeOf(op).Kind() {
	case reflect.Uint16:
		j.EmitThumb(uint32(uint16(op)))
	case reflect.Uint32:
		j.EmitArm(uint32(op))
	}

	asm.Exit()

	if err := asm.Error(); err != nil {
		panic(err)
	}

	gojit.CallJit(uintptr(unsafe.Pointer(&asm.Buf[0])))

	asm.Release()
}

func (c *Cpu) RunJitTest[T constraints.Unsigned](op T) func() {
	start := c.Reg
	staStamp := c.Timestamp
	staReload := c.Reload

	//ewramPtr := j.cpu.Mem.ReadPtr(0x200_0000)
	//iwramPtr := j.cpu.Mem.ReadPtr(0x300_0000)
	//vramPtr := j.cpu.Mem.ReadPtr(0x600_0000)
	//ewram := *(*[0x40000]uint8)(ewramPtr)
	//iwram := *(*[0x8000]uint8)(iwramPtr)
	//vram := *(*[0x18001]uint8)(vramPtr)

	c.UseJit(op)

	//savedIwram := *(*[0x8000]uint8)(iwramPtr)

	sav := c.Reg
	savStamp := c.Timestamp
	savReload := c.Reload

	//*(*[0x40000]uint8)(ewramPtr) = ewram
	//*(*[0x8000]uint8)(iwramPtr) = iwram
	//*(*[0x18001]uint8)(vramPtr) = vram

	c.Reg = start
	c.Reload = staReload

	// returns exit test func, which should be deferred until end of interpreted func

	return func() {
		// do not (Reg) == (Reg), sta = cpu.Reg does not promise padding

		// dirty := false
		// for i := 0; i < len(savedIwram); i += 4 {
		//	jit := binary.LittleEndian.Uint32(savedIwram[i:])
		//	interpreter := binary.LittleEndian.Uint32((*[0x8000]uint8)(iwramPtr)[i:])

		//	if jit != interpreter {
		//		dirty = true
		//		fmt.Printf("ADDR 0x300...%04X: Jit %08X Interpreter %08X\n", i, jit, interpreter)
		//	}
		//}

		//if dirty {
		//	panic("invalid memory values")
		//}

		if match := (c.Reg.R == sav.R &&
			c.Reg.CPSR == sav.CPSR &&
			c.Reg.SPSR == sav.SPSR &&
			c.Reg.FIQ == sav.FIQ &&
			c.Reg.LR == sav.LR &&
			c.Reg.SP == sav.SP &&
			c.Reg.USR == sav.USR &&
			c.Timestamp-savStamp == savStamp-staStamp &&
			c.Reload == savReload &&
			true); match {
			return // match
		}

		s := ""
		s += fmt.Sprintf("OP %08X\n", uint32(op))
		s += fmt.Sprintf("STA REG %08X CPSR %08X\n", start.R, start.CPSR.Get())
		s += fmt.Sprintf("JIT REG %08X CPSR %08X\n", sav.R, sav.CPSR.Get())
		s += fmt.Sprintf("COR REG %08X CPSR %08X\n", c.Reg.R, c.Reg.CPSR.Get())

		s += fmt.Sprintf("Reload Prior %t Cor %t Jit %t\n", staReload, c.Reload, savReload)
		s += fmt.Sprintf("Time Diff Cor %08X Jit %08X\n", c.Timestamp-savStamp, savStamp-staStamp)

		s += fmt.Sprintf("STA USRREG %08X\n", start.USR)
		s += fmt.Sprintf("JIT USRREG %08X\n", sav.USR)
		s += fmt.Sprintf("COR USRREG %08X\n", c.Reg.USR)

		s += fmt.Sprintf("STA LR %08X\n", start.LR)
		s += fmt.Sprintf("JIT LR %08X\n", sav.LR)
		s += fmt.Sprintf("COR LR %08X\n", c.Reg.LR)

		s += fmt.Sprintf("STA SP %08X\n", start.SP)
		s += fmt.Sprintf("JIT SP %08X\n", sav.SP)
		s += fmt.Sprintf("COR SP %08X\n", c.Reg.SP)

		s += fmt.Sprintf("STA FIQ %08X\n", start.FIQ)
		s += fmt.Sprintf("JIT FIQ %08X\n", sav.FIQ)
		s += fmt.Sprintf("COR FIQ %08X\n", c.Reg.FIQ)

		fmt.Printf("%s", s)

		os.Exit(0)
	}
}
