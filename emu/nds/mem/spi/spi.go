package spi

import (
	"github.com/aabalke/guac/emu/nds/irq"
	"github.com/aabalke/guac/emu/scheduler"
)

type SpiDevice interface {
	Transfer(uint8) uint8
	Deselect()
}

const (
	DEV_POWER = iota
	DEV_FIRMW
	DEV_TOUCH
)

type Spi struct {
	Firmware *Firmware
	Tsc      *Tsc

	devices [4]SpiDevice

	Cnt      uint16
	Value    uint8
	Baudrate int64

	Scheduler             *scheduler.Scheduler
	irq                   *irq.Irq
	transferCompleteEvent scheduler.EventIdx
}

func NewSpi(input2 *uint8, sch *scheduler.Scheduler, irq *irq.Irq) *Spi {
	pmd := NewPmd()
	firm := NewFirmware()
	tsc := NewTsc(input2)
	s := &Spi{
		devices:   [4]SpiDevice{pmd, firm, tsc, nil},
		Scheduler: sch,
		Firmware:  firm,
		Tsc:       tsc,
	}

	s.transferCompleteEvent = s.Scheduler.Register(s.transferCompleted, 10)
	s.Baudrate = 8 * 8

	return s
}

func (s *Spi) Write(addr uint32, v uint8) {
	switch addr & 3 {
	case 0:
		s.Cnt = (s.Cnt &^ 0xFF) | uint16(v&0x3)
		s.Baudrate = (8 << (s.Cnt & 3)) * 8
	case 1:

		wasEnabled := s.Cnt&0x8000 != 0

		s.Cnt = (s.Cnt & 0xFF) | (uint16(v&0xCF) << 8)

		if turnedOff := wasEnabled && s.Cnt&0x8000 == 0; turnedOff {
			device := (s.Cnt >> 8) & 3
			s.devices[device].Deselect()
		}

	case 2:
		s.writeData(v)
	}
}

func (s *Spi) Read(addr uint32) uint8 {
	switch addr & 3 {
	case 0:
		return uint8(s.Cnt)
	case 1:
		return uint8(s.Cnt >> 8)
	case 2:
		return s.Value
	}

	return 0
}

func (s *Spi) writeData(v uint8) {
	if s.Cnt&0x8080 != 0x8000 {
		return
	}

	device := (s.Cnt >> 8) & 3

	s.Cnt |= 0x80

	s.Value = s.devices[device].Transfer(v)

	if deselectChipset := s.Cnt&(1<<11) == 0; deselectChipset {
		s.devices[device].Deselect()
	}

	s.Scheduler.Schedule(s.transferCompleteEvent, s.Baudrate, nil)
}

func (s *Spi) transferCompleted(_ int64, _ any) {
	s.Cnt &^= 0x80

	if irq := s.Cnt&(1<<14) != 0; irq {
		s.irq.SetIRQ(23)
	}
}
