package nds

import (
	"fmt"

	"github.com/aabalke/guac/common/debug"
	"github.com/aabalke/guac/emu/cpu/arm7"
)

type (
	TimingAttr [4]uint8 // 0 n16, 1 s16, 2 n32, 3 s32
	Timings    [0x100]TimingAttr
)

func NewTimings() *Timings {
	t := &Timings{}

	for i := range t {
		t.setMemTimings(i, 32, 1, 1)
	}

	// PSRAM
	for i := 0x02; i < 0x03; i++ {
		t.setMemTimings(i, 16, 8, 1)
	}

	// Palette, VRAM
	for i := 0x05; i < 0x07; i++ {
		t.setMemTimings(i, 16, 1, 1)
	}

	return t
}

func (t *Timings) setMemTimings(region int, busSize, n, s uint8) {
	t[region][0] = n
	t[region][1] = s

	// on 16 bit bus a 32 bit request requires multiple reads / writes
	if busSize == 16 {
		t[region][2] = n + s
		t[region][3] = s + s
	} else {
		t[region][2] = n
		t[region][3] = s
	}
}

func (nds *Nds) SetCyclesPerInst(addr uint32) {
	c := nds.arm9

	// since always at reload, always instruction, nonseq, width 4

	// >> 12 4KB pages, uint64 bitmask, 1bit per 4kb page
	idx := (addr >> 12) / 64
	bit := (addr >> 12) & 63

	if c.Cp15.ProtectionUnit.InstCache.Pages[idx]&(1<<bit) != 0 {
		c.CyclesPerInst = 1
		return
	}

	region := addr >> 24
	cycles := int64(nds.Timings9[region][2]) << 1

	if penalty := region != 0x2; penalty {
		cycles += 6
	}

	c.CyclesPerInst = cycles
}

func getDmaCycles(src, dst, w, seq uint32, cycles func(addr, w, seq uint32, inst bool) uint32, srcOffset, dstOffset int) int64 {
	srcRegion, dstRegion := src>>24, dst>>24

	switch {
	case srcRegion == 2:

		if dstRegion == 2 {
			if w == 4 {
				return 18 * 2
			}
			return 16 * 2
		}

		if notLookAhead := srcOffset <= 0; notLookAhead {
			return int64((7 * 2) + cycles(src, w, seq, false))
		}

		switch {
		case seq == 0 && w == 2:
			return 7 * 2
		case seq == 0:
			return 9 * 2
		case w == 2:
			return 2 * 2
		default:
			return 3 * 2
		}

	case dstRegion == 2:

		if notLookAhead := dstOffset <= 0; notLookAhead {
			return int64((7 * 2) + cycles(src, w, seq, false))
		}

		switch {
		case seq == 0 && w == 2:
			return 8 * 2
		case seq == 0:
			return 9 * 2
		case w == 2:
			return 2 * 2
		default:
			return 3 * 2
		}

	case srcRegion == dstRegion:
		return int64(cycles(src, w, arm7.NONSEQ, false) + cycles(dst, w, arm7.NONSEQ, false) + (1 * 2))
	default:
		return int64(cycles(src, w, seq, false) + cycles(dst, w, seq, false))
	}
}

/* ARM9 */

func (nds *Nds) Tick9(cycles int64) {
	// in 66mhz cycles
	nds.arm9.Timestamp += cycles

	a9Timestamp33 := nds.arm9.Timestamp >> 1

	nds.ppu.Gpu.GeoEngine.Step(a9Timestamp33)

	for nds.arm7.Timestamp < a9Timestamp33 {
		if nds.arm7.Halted {

			for nds.arm7.Timestamp < a9Timestamp33 && !nds.irq7.IrqAvailable {
				nds.Tick7(a9Timestamp33 - nds.arm7.Timestamp)
			}

			if nds.irq7.IrqAvailable {
				nds.Tick7(1)
				nds.arm7.Halted = false
			}

		} else {
			nds.arm7.Step()
		}
	}

	cycles += nds.arm7.Leftover
	nds.arm7.Leftover = cycles & 1
	nds.Scheduler.Add(cycles >> 1)
}

func (nds *Nds) Idle9(cycles int64) {
	if nds.dma9.IsRunning() {
		nds.dma9.CheckDmas()
	}

	// idle 9 is provided as 66mhz cycles
	nds.arm9.IdleCycles += int64(cycles)
}

func (nds *Nds) Cycles9(addr, width, seq uint32, inst bool) {
	if nds.dma9.IsRunning() {
		nds.dma9.CheckDmas()
	}

	if inst {
		if c := nds.arm9; c.Itcm.Readable(addr, width) {
			c.InstCycles++
		} else {
			c.InstCycles += c.CyclesPerInst
		}
		return
	}

	nds.arm9.DataCycles += int64(nds.Cycles9Count(addr, width, seq, inst))
}

func (nds *Nds) Cycles9Count(addr, width, seq uint32, inst bool) uint32 {
	// >> 12 4KB pages, uint64 bitmask, 1bit per 4kb page
	idx := (addr >> 12) / 64
	bit := (addr >> 12) & 63

	if nds.arm9.Cp15.ProtectionUnit.DataCache.Pages[idx]&(1<<bit) != 0 {
		if seq == arm7.SEQ {
			return 1
		} else {
			return 3
		}
	}

	region := addr >> 24
	cycles := uint32(nds.Timings9[region][((width>>2)<<1)|seq]) * 2

	if penalty := region != 2 && seq == arm7.NONSEQ; penalty {
		cycles += 6
	}

	return cycles
}

func (nds *Nds) CyclesDma9(src, dst, width, seq uint32, srcOffset, dstOffset int) {
	c := getDmaCycles(src, dst, width, seq, func(addr, w, seq uint32, inst bool) uint32 {
		return uint32(nds.Timings9[addr>>24][((w>>2)<<1)|seq]) * 2
	}, srcOffset, dstOffset)

	nds.Tick9(c)
}

/* ARM7 */

func (nds *Nds) Tick7(cycles int64) {
	// int 33mhz cycles
	nds.arm7.Timestamp += cycles
}

func (nds *Nds) Idle7(cycles int64) {
	if nds.dma7.IsRunning() {
		nds.dma7.CheckDmas()
	}

	nds.Tick7(cycles)
}

func (nds *Nds) Cycles7(addr, width, seq uint32, inst bool) {
	if nds.dma7.IsRunning() {
		nds.dma7.CheckDmas()
	}

	nds.Tick7(int64(nds.Cycles7Count(addr, width, seq, inst)))
}

func (nds *Nds) Cycles7Count(addr, width, seq uint32, inst bool) uint32 {
	var cycles uint32
	if wifi := addr&0xFFF_0000 == 0x480_0000; wifi {
		// ram 0x480_0000 - 0x480_8000 has separate timings from
		// io 0x480_8000 -  0x481_0000 has separate timings from
		cycles = uint32(nds.mem.WifiWaitCnt.Timings[(addr>>15)&1][seq])
	} else {

		region := addr >> 24
		cycles = uint32(nds.Timings7[region][((width>>2)<<1)|seq])
		if region == 0x2 && (seq == arm7.NONSEQ) && !inst {
			cycles++
		}
	}

	if debug.B[2] {
		fmt.Printf("ADDR %08X cycles %d\n", addr, cycles)
	}

	return cycles
}

func (nds *Nds) CyclesDma7(src, dst, width, seq uint32, srcOffset, dstOffset int) {
	nds.Tick7(getDmaCycles(src, dst, width, seq, nds.Cycles7Count, srcOffset, dstOffset))
}
