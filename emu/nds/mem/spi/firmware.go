package spi

import (
	_ "embed"
	"fmt"
	"log"
	"os"

	"github.com/aabalke/guac/config"
)

const (
	INST_NONE = 0x00

	INST_RDID = 0x9F
	INST_READ = 0x03
	INST_RDSR = 0x05

	INST_WREN = 0x06
	INST_WRDI = 0x04
	INST_PW   = 0x0A
)

// JEDEC used ID 20h,40h,11h - ST 45PE10V6 - 128 Kbytes (Nintendo DSi) (nocash)
var JEDEC = []uint8{0x20, 0x40, 0x11}

type Firmware struct {
	Data         []uint8
	writeEnabled bool

	Addr uint32
	cmd  uint8
	pos  int
}

func NewFirmware() *Firmware {
	return &Firmware{}
}

func (f *Firmware) Load() {
	path := config.Conf.Nds.Firmware.FilePath

	// user settings come from config and should override firmware file
	// defer FirmwareSetUserSettings(&f.Data)

	if path == "" {
		f.Data = make([]uint8, 0x4_0000)
		FirmwareSetHeader(&f.Data)
		FirmwareSetAccessPoints(&f.Data)
		return
	}

	b, err := os.ReadFile(path)
	if err != nil {
		f.Data = make([]uint8, 0x4_0000)
		FirmwareSetHeader(&f.Data)
		FirmwareSetAccessPoints(&f.Data)
		return
	}

	f.Data = b
}

func (f *Firmware) Transfer(v uint8) uint8 {
	defer func() { f.pos++ }()

	switch f.cmd {
	case INST_NONE:

		switch v {
		case INST_WREN:
			f.writeEnabled = true
			return 0
		case INST_WRDI:
			f.writeEnabled = false
			return 0
		}

		f.cmd = v
		f.Addr = 0
		f.pos = 0

		return 0xFF

	case INST_RDID:
		// 9Fh  RDID Read JEDEC Identification (Read 1..3 ID Bytes)
		// (Manufacturer, Device Type, Capacity)

		if f.pos >= 1 && f.pos < 4 {
			return JEDEC[f.pos-1]
		}

		return 0xFF

	case INST_RDSR:

		// 05h  RDSR Read Status Register (Read Status Register, endless repeated)
		// Bit7-2  Not used (zero)
		// Bit1    WEL Write Enable Latch             (0=No, 1=Enable)
		// Bit0    WIP Write/Program/Erase in Progess (0=No, 1=Busy)

		v := uint8(0)
		if f.writeEnabled {
			v |= 1 << 1
		}

		return v

	case INST_READ:

		if f.pos < 4 {
			f.Addr = (f.Addr << 8) | uint32(v)
			return 0
		}

		data := f.Data[f.Addr&uint32(len(f.Data)-1)]
		f.Addr++
		return data

	case INST_PW:
		if f.pos < 4 {
			f.Addr = (f.Addr << 8) | uint32(v)
			return 0
		}

		if f.writeEnabled {
			f.Data[f.Addr&uint32(len(f.Data)-1)] = v
		}

		f.Addr++

		return 0

	default:
		panic(fmt.Sprintf("UNKNOWN OR UN SETUP FIRMWARE INST CODE %02X", f.cmd))
	}
}

func (f *Firmware) Deselect() {
	switch f.cmd {
	case INST_PW: // TODO: there are other write inst this happens to
		f.writeEnabled = false
	}

	f.cmd = INST_NONE
}

func (f *Firmware) Write() {
	log.Printf("Firmware Write, will need to be stored at some point Addr %08X\n", f.Addr)
}
