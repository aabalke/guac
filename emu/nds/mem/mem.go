package mem

import (
	"os"

	"github.com/aabalke/guac/config"
	"github.com/aabalke/guac/emu/bios"
	"github.com/aabalke/guac/emu/gba/timer"
	"github.com/aabalke/guac/emu/nds/cart"
	"github.com/aabalke/guac/emu/nds/irq"
	"github.com/aabalke/guac/emu/nds/mem/dma"
	"github.com/aabalke/guac/emu/nds/mem/spi"
	"github.com/aabalke/guac/emu/nds/mem/wifi"
	"github.com/aabalke/guac/emu/nds/ppu"
	"github.com/aabalke/guac/emu/nds/snd"
	"github.com/aabalke/guac/emu/scheduler"
)

type Irq interface {
	SetIRQ(irq uint32)
}

type Mem struct {
	MainRam [0x40_0000]uint8
	Wram    WRAM
	Oam     [0x800]uint8

	Arm7Bios *[]uint8
	Arm9Bios *[]uint8

	// this size is temp
	IO [0x100_0000]uint8

	halted7 *bool
	// irq7, irq9 *irq.Irq
	dma7, dma9 *dma.Dma

	arm7Pc *uint32

	Ppu       *ppu.PPU
	Cartridge *cart.Cartridge
	Wifi      *wifi.Wifi
	Snd       *snd.Snd

	Vcount      uint32
	Dispstat7   Dispstat
	Dispstat9   Dispstat
	Key         *Key
	div         Div
	sqrt        Sqrt
	Ipc         *Ipc
	Spi         *spi.Spi
	Rtc         Rtc
	PostFlg     PostFlg
	PowCnt      *PowCnt
	BiosProt    BiosProt
	WifiWaitCnt WifiWaitCnt
	Timers7     [4]*timer.Timer
	Timers9     [4]*timer.Timer
	Bus7        Bus7
	Bus9        Bus9
}

type (
	BiosProt    uint16
	WifiWaitCnt struct {
		V       uint8
		Timings [2][2]uint8
	}
)

func (m *Mem) InitMemory(
	arm7Pc *uint32,
	halted7 *bool,
	dma7, dma9 *dma.Dma,
	irq7, irq9 *irq.Irq,
	jit7, jit9 Jit,
	c *cart.Cartridge,
	ppu *ppu.PPU,
	snd *snd.Snd,
	sch *scheduler.Scheduler,
) {
	m.halted7 = halted7
	m.dma7 = dma7
	m.dma9 = dma9
	m.Cartridge = c
	m.Ppu = ppu
	m.arm7Pc = arm7Pc
	m.Snd = snd

	// i believe this is default
	m.Wram.WriteCNT(3)

	m.BiosProt = 0x1204

	m.Key = NewKey(irq7, irq9)
	m.Ipc = NewIpc(irq7, irq9)
	m.PowCnt = NewPowCnt(ppu, &m.WifiWaitCnt)
	m.Spi = spi.NewSpi(&m.Key.Input2, sch, irq7)
	m.Wifi = wifi.NewWifi()

	m.LoadBios()

	m.Rtc.InitRtc()

	m.Bus7 = Bus7{M: m, Jit: jit7, irq: irq7}
	m.Bus9 = Bus9{M: m, Jit: jit9, irq: irq9}

	m.WifiWaitCnt.V = 0x30
	m.WifiWaitCnt.SetTimings(m.PowCnt.V2)
}

func (m *Mem) DirectBootMemory() {
	setBiosRam(m, m.Cartridge.ChipId)
}

func (m *Mem) LoadBios() {
	m.Arm7Bios = &bios.BiosNtrArm7
	m.Arm9Bios = &bios.BiosNtrArm9
	b := &config.Conf.Nds.Bios

	if b.Arm7Path != "" {
		if buf, err := os.ReadFile(b.Arm7Path); err == nil {
			m.Arm7Bios = &buf
		}
	}

	if b.Arm9Path != "" {
		if buf, err := os.ReadFile(b.Arm9Path); err == nil {
			m.Arm9Bios = &buf
		}
	}
}

func (w *WifiWaitCnt) SetTimings(powercnt uint8) {
	if wifiDisabled := powercnt&(1<<1) == 0; wifiDisabled {
		w.Timings[0][0] = 1
		w.Timings[0][1] = 1
		w.Timings[1][0] = 1
		w.Timings[1][1] = 1
		return
	}

	nCycles, sCycles := [4]uint8{10, 8, 6, 18}, [2]uint8{6, 4}
	w.Timings[0][0] = nCycles[(w.V>>0)&3]
	w.Timings[0][1] = sCycles[(w.V>>2)&1]
	w.Timings[1][0] = nCycles[(w.V>>3)&3]
	w.Timings[1][1] = sCycles[(w.V>>5)&1]
}
