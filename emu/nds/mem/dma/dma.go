package dma

import (
	"fmt"
	"unsafe"

	"github.com/aabalke/guac/emu/cpu/arm7"
	"github.com/aabalke/guac/emu/scheduler"
)

const (
	DMA_MODE_IMM = 0
	DMA_MODE_VBL = 1

	ARM9_DMA_MODE_HBL = 2
	ARM9_DMA_MODE_HDR = 3
	ARM9_DMA_MODE_DSC = 5
	ARM9_DMA_MODE_MAI = 4
	ARM9_DMA_MODE_GBA = 6
	ARM9_DMA_MODE_GEO = 7

	ARM7_DMA_MODE_DSC = 2
	ARM7_DMA_MODE_WIF = 3
	ARM7_DMA_MODE_GBA = 3

	DMA_ADJ_INC = 0
	DMA_ADJ_DEC = 1
	DMA_ADJ_NON = 2
	DMA_ADJ_REL = 3

	IRQ_DMA_0 = 8
	IRQ_DMA_1 = 9
	IRQ_DMA_2 = 10
	IRQ_DMA_3 = 11
)

type Dma struct {
	Mem           Mem
	Scheduler     Scheduler
	Irq           Irq
	Tick          func(cycles int64)
	Cycles        func(addr, width, seq uint32)
	Chs           [4]Channel
	ActiveDma     int
	Runnable      uint8
	ShouldReEnter bool

	IsArm9 bool

	IsGXFIFORequesting func() bool

	// hades/dma-latch.gba / https://mgba.io/2020/01/25/infinite-loop-holy-grail/
	LatchValue uint32

	// ParallelDmaCycles uint32
}

type Scheduler interface {
	Now() int64
	Register(f func(int64, any), priority int) scheduler.EventIdx
	Schedule(idx scheduler.EventIdx, cyclesUntil int64, args any)
	Cancel(idx scheduler.EventIdx)
}

type Mem interface {
	Read8(addr uint32) uint32
	Read16(addr uint32) uint32
	Read32(addr uint32) uint32
	Write8(addr uint32, v uint8)
	Write16(addr uint32, v uint16)
	Write32(addr uint32, v uint32)
	ReadPtr(addr uint32) unsafe.Pointer
	WritePtr(addr uint32) unsafe.Pointer
}

type Irq interface {
	SetIRQ(irq uint32)
}

type Channel struct {
	dma     *Dma
	Idx     int
	Src     uint32
	Dst     uint32
	Value   uint32
	Control uint32
	Cnt     uint32
	DstAdj  uint32
	SrcAdj  uint32
	Mode    uint8
	Repeat  bool
	isWord  bool
	IRQ     bool
	Enabled bool

	latched struct {
		srcPtr unsafe.Pointer
		dstPtr unsafe.Pointer
		src    uint32
		dst    uint32
		cnt    int

		remaining int
	}

	StartEvent scheduler.EventIdx
}

func NewDma(mem Mem, sch Scheduler, irq Irq, tick func(int64), cycles func(addr, w, seq uint32), IsGXFIFORequesting func() bool) *Dma {
	d := &Dma{
		Mem:                mem,
		Scheduler:          sch,
		Irq:                irq,
		Tick:               tick,
		Cycles:             cycles,
		IsGXFIFORequesting: IsGXFIFORequesting,
	}

	for i := range 4 {
		d.Chs[i].Idx = i
		d.Chs[i].dma = d
		d.Chs[i].StartEvent = sch.Register(d.Chs[i].Start, 0)
	}

	return d
}

func (ch *Channel) Read(addr uint32) uint8 {
	switch addr {
	case 10:
		return uint8(ch.Control)
	case 11:
		return uint8(ch.Control >> 8)
	default:
		return 0
	}
}

func (ch *Channel) Write(addr uint32, v uint8) {
	switch addr {
	case 0, 1, 2:
		ch.Src = (ch.Src &^ (0xFF << (addr * 8))) | (uint32(v) << (addr * 8))

	case 3:

		v &= 0xF
		if ch.Idx == 0 {
			v &= 0x7
		}

		ch.Src = (ch.Src &^ (0xFF << 24)) | (uint32(v) << 24)

	case 4, 5, 6:

		addr -= 4

		ch.Dst = (ch.Dst &^ (0xFF << (addr * 8))) | (uint32(v) << (addr * 8))

	case 7:

		v &= 0xF
		if ch.Idx != 3 {
			v &= 0x7
		}

		ch.Dst = (ch.Dst &^ (0xFF << 24)) | (uint32(v) << 24)

	case 8:
		ch.Cnt = (ch.Cnt &^ 0xFF) | uint32(v)

	case 9:

		if !ch.dma.IsArm9 && ch.Idx != 3 {
			v &= 0x3F
		}

		ch.Cnt = (ch.Cnt &^ 0xFF00) | (uint32(v) << 8)

	case 10:

		if ch.dma.IsArm9 {
			ch.Cnt = (ch.Cnt & 0xFFFF) | (uint32(v&0x1F) << 16)
		} else {
			v &= 0xE0
		}

		ch.Control = (ch.Control &^ 0xFF) | uint32(v)
		ch.DstAdj = uint32(v>>5) & 3
		ch.SrcAdj = (ch.SrcAdj &^ 1) | (uint32(v) >> 7)

	case 11:

		if !ch.dma.IsArm9 {
			v &= 0xF7
		}

		prev := ch.Enabled

		ch.Repeat = (v>>1)&1 != 0
		ch.isWord = (v>>2)&1 != 0

		if ch.dma.IsArm9 {
			ch.Mode = (v >> 3) & 7
		} else {
			ch.Mode = (v >> 4) & 3
		}
		ch.IRQ = (v>>6)&1 != 0
		ch.Enabled = (v>>7)&1 != 0
		ch.Control = (ch.Control & 0xFF) | (uint32(v) << 8)
		ch.SrcAdj = (ch.SrcAdj & 1) | (uint32(v)&1)<<1

		if !prev && ch.Enabled {

			ch.latched.src = ch.Src
			ch.latched.dst = ch.Dst

			var (
				src = ch.Src
				dst = ch.Dst
				cnt = int(ch.Cnt)
			)

			if ch.isWord {
				dst &^= 3
				src &^= 3
			} else {
				dst &^= 1
				src &^= 1
			}

			if cnt == 0 {
				switch {
				case ch.dma.IsArm9:
					cnt = 0x200000
				case ch.Idx == 3:
					cnt = 0x10000
				default:
					cnt = 0x4000
				}
			}

			ch.latched.remaining = cnt

			if ch.dma.IsArm9 && ch.Mode == ARM9_DMA_MODE_GEO && cnt > 112 {
				cnt = 112
			}

			ch.latched.src = src
			ch.latched.dst = dst
			ch.latched.cnt = cnt
			ch.latched.srcPtr = ch.dma.Mem.ReadPtr(src)
			ch.latched.dstPtr = ch.dma.Mem.WritePtr(dst)

			//ch.dma.EepromDma(ch.latched.cnt, dst)

			if ch.Mode == DMA_MODE_IMM {
				ch.dma.Scheduler.Schedule(ch.StartEvent, 2, nil)
			}

			//if ch.dma.IsArm9 && ch.Mode == ARM9_DMA_MODE_GEO {
			//	fmt.Printf("Init Requesting Cnt %04X Remaining %04X\n", ch.latched.cnt, ch.latched.remaining)
			//}

			if ch.dma.IsArm9 && ch.Mode == ARM9_DMA_MODE_GEO && ch.dma.IsGXFIFORequesting() {
				ch.dma.Scheduler.Schedule(ch.StartEvent, 2, nil)
			}

			return
		}

		if prev && !ch.Enabled {
			ch.disable()
			ch.dma.Scheduler.Cancel(ch.StartEvent)
			return
		}
	}
}

func (ch *Channel) Start(late int64, _ any) {
	switch {
	case ch.dma.Runnable == 0:
		ch.dma.ActiveDma = ch.Idx
	case ch.Idx < ch.dma.ActiveDma:
		ch.dma.ActiveDma = ch.Idx
		ch.dma.ShouldReEnter = true
	}

	ch.dma.Runnable |= 1 << ch.Idx
}

func (ch *Channel) disable() {
	ch.Enabled = false
	ch.Control &^= 0x8000
	ch.dma.Runnable &^= 1 << ch.Idx
}

func (ch *Channel) transfer() {
	var (
		mem       = ch.dma.Mem
		accessRom = false
		srcOffset = 2
		dstOffset = 2
	)

	if ch.isWord {
		dstOffset = 4
		srcOffset = 4
	}

	if rom := ch.latched.src >= 0x800_0000 && ch.latched.src < 0xE00_0000; !rom {
		switch ch.SrcAdj {
		case DMA_ADJ_NON:
			srcOffset = 0
		case DMA_ADJ_DEC:
			srcOffset = -srcOffset
		case DMA_ADJ_REL:
			panic(fmt.Sprintf("invalid dma src method. idx=%d src=%08X dst=%08X", ch.Idx, ch.Src, ch.Dst))
		}
	}

	if rom := ch.latched.dst >= 0x800_0000 && ch.latched.dst < 0xE00_0000; !rom {
		switch ch.DstAdj {
		case DMA_ADJ_NON:
			dstOffset = 0
		case DMA_ADJ_DEC:
			dstOffset = -dstOffset
		}
	}

	//if ch.dma.IsArm9 && ch.Mode == ARM9_DMA_MODE_GEO {
	//	fmt.Printf("Starting Dma Cnt %04d, Dst %08X, Src %08X. Remaining %08d\n", ch.latched.cnt, ch.latched.dst, ch.latched.src, ch.latched.remaining)
	//}

	for ch.latched.cnt > 0 {
		if ch.dma.ShouldReEnter {
			ch.dma.ShouldReEnter = false
			return
		}
		var (
			src    = ch.latched.src
			dst    = ch.latched.dst
			srcSeq = uint32(arm7.SEQ)
			dstSeq = uint32(arm7.SEQ)
		)

		if !accessRom {
			if src >= 0x800_0000 && src < 0xE00_0000 {
				srcSeq = arm7.NONSEQ
				accessRom = true
			} else if dst >= 0x800_0000 && dst < 0xE00_0000 {
				dstSeq = arm7.NONSEQ
				accessRom = true
			}
		}

		if src>>24 == 0x2 && dst>>24 == 0x2 {
			srcSeq = arm7.NONSEQ
			dstSeq = arm7.NONSEQ
		}

		if ch.isWord {

			if src < 0x200_0000 {
				ch.dma.Tick(1)
			} else {

				ch.dma.Cycles(src, 4, srcSeq)
				if ch.latched.srcPtr == nil {
					ch.Value = mem.Read32(src)
				} else {
					ch.Value = *(*uint32)(ch.latched.srcPtr)
				}
				//ch.dma.Gba.Cpu.LastWasDma = true
				ch.dma.LatchValue = ch.Value
			}

			ch.dma.Cycles(dst, 4, dstSeq)
			if ch.latched.dstPtr == nil {
				//if ch.dma.IsArm9 && ch.Mode == ARM9_DMA_MODE_GEO {
				//	fmt.Printf("Dma v=%08X cnt=%04d rem=%04d, src=%08X sch=%08X\n", ch.Value, ch.latched.cnt, ch.latched.remaining, src, debug.Vi64[0])
				//}
				mem.Write32(dst, ch.Value)
			} else {
				*(*uint32)(ch.latched.dstPtr) = ch.Value
			}
			//ch.dma.Gba.Cpu.LastWasDma = true

		} else {

			v := uint32(0)

			if src < 0x200_0000 {

				// required for ngba-suite/latch.gba
				if dst&2 != 0 {
					v = ch.Value >> 16
				} else {
					v = ch.Value & 0xFFFF
				}

				ch.dma.Tick(1)

			} else {

				ch.dma.Cycles(src, 2, srcSeq)
				if ch.latched.srcPtr == nil {
					v = mem.Read16(src)
				} else {
					v = *(*uint32)(ch.latched.srcPtr) & 0xFFFF
				}
				//ch.dma.Gba.Cpu.LastWasDma = true

				ch.Value = v | (v << 16)
				ch.dma.LatchValue = ch.Value
			}

			ch.dma.Cycles(dst, 2, dstSeq)
			if ch.latched.dstPtr == nil {
				mem.Write16(dst, uint16(v))
			} else {
				*(*uint16)(ch.latched.dstPtr) = uint16(v)
			}
			//ch.dma.Gba.Cpu.LastWasDma = true
		}

		ch.latched.src = uint32(int(ch.latched.src) + srcOffset)
		ch.latched.dst = uint32(int(ch.latched.dst) + dstOffset)
		if ch.latched.srcPtr != nil {
			ch.latched.srcPtr = unsafe.Add(ch.latched.srcPtr, srcOffset)
		}
		if ch.latched.dstPtr != nil {
			ch.latched.dstPtr = unsafe.Add(ch.latched.dstPtr, dstOffset)
		}

		ch.latched.cnt--
		ch.latched.remaining--
	}

	ch.dma.Runnable &^= 1 << ch.Idx

	if ch.IRQ {
		ch.dma.Irq.SetIRQ(8 + uint32(ch.Idx))
	}

	switch {
	case ch.dma.IsArm9 && ch.Mode == ARM9_DMA_MODE_GEO:
		ch.latched.cnt = min(ch.latched.remaining, 112)

		if ch.latched.cnt <= 0 {
			ch.latched.cnt = 0
			ch.disable()
			//if ch.dma.IsArm9 && ch.Mode == ARM9_DMA_MODE_GEO {
			//	fmt.Printf("Complete Dma Cnt %04d, Dst %08X, Src %08X. Remaining %08d\n", ch.latched.cnt, ch.latched.dst, ch.latched.src, ch.latched.remaining)
			//}
		} else {
			//if ch.dma.IsArm9 && ch.Mode == ARM9_DMA_MODE_GEO {
			//	fmt.Printf("Ending   Dma Cnt %04d, Dst %08X, Src %08X. Remaining %08d\n", ch.latched.cnt, ch.latched.dst, ch.latched.src, ch.latched.remaining)
			//}
			if ch.dma.IsGXFIFORequesting() {
				ch.dma.Scheduler.Schedule(ch.StartEvent, 2, nil)
			}
		}

		// TODO: is there any other aspects like irq etc that need to be handled separately?

	case ch.Repeat && ch.Mode != DMA_MODE_IMM:

		cnt := int(ch.Cnt)

		if cnt == 0 {
			switch {
			case ch.dma.IsArm9:
				cnt = 0x200000
			case ch.Idx == 3:
				cnt = 0x10000
			default:
				cnt = 0x4000
			}
		}

		if ch.dma.IsArm9 && ch.Mode == ARM9_DMA_MODE_GEO && cnt > 112 {
			cnt = 112
		}

		ch.latched.cnt = cnt

		if ch.DstAdj == DMA_ADJ_REL {
			dst := ch.Dst
			if ch.isWord {
				dst &^= 3
			} else {
				dst &^= 1
			}
			ch.latched.dst = dst
			ch.latched.dstPtr = ch.dma.Mem.WritePtr(dst)
		}

	default:
		ch.disable()
	}

	ch.dma.SelectNextChannel(ch.Idx)
}

func (d *Dma) SelectNextChannel(curr int) {
	for i := range 4 {
		if d.Runnable&(1<<i) != 0 {
			d.ActiveDma = i
			return
		}
	}

	d.ActiveDma = -1
}

//go:inline
func (d *Dma) IsRunning() bool {
	return d.Runnable != 0
}

func (d *Dma) Raise(mode uint8, late int64) {
	for _, ch := range d.Chs {
		if ch.Enabled && ch.Mode == mode {
			d.Scheduler.Schedule(ch.StartEvent, 2-late, nil)
		}
	}
}

func (d *Dma) CheckDmas() uint32 {
	start := d.Scheduler.Now()

	d.Tick(1)

	for d.IsRunning() {
		d.Chs[d.ActiveDma].transfer()
	}

	d.Tick(1)

	return uint32(d.Scheduler.Now() - start)
}
