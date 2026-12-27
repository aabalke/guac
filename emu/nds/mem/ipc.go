package mem

import (
	"github.com/aabalke/guac/emu/nds/irq"
)

type Ipc struct {
	Fifo7to9 Fifo
	Fifo9to7 Fifo
	Sync     Sync
}

func NewIpc(irq7, irq9 *irq.Irq) *Ipc {
	ipc := &Ipc{}
	ipc.Fifo7to9.Irq = irq7
	ipc.Fifo9to7.Irq = irq9
	ipc.Sync.irq7 = irq7
	ipc.Sync.irq9 = irq9
	return ipc
}

type Sync struct {
	irq7, irq9   *irq.Irq
	Sync7, Sync9 uint16
}

func (s *Sync) Read7(b uint8) uint8 { return uint8(s.Sync7 >> (b * 8)) }
func (s *Sync) Read9(b uint8) uint8 { return uint8(s.Sync9 >> (b * 8)) }
func (s *Sync) Write7Lo(v uint8)    { s.Sync7 = (s.Sync7 & 0xFF0F) | uint16(v&0xF0) }
func (s *Sync) Write9Lo(v uint8)    { s.Sync9 = (s.Sync9 & 0xFF0F) | uint16(v&0xF0) }

func (s *Sync) Write7Hi(v8 uint8) {
	v := uint16(v8) << 8
	s.Sync7 = (s.Sync7 &^ 0x4F00) | (v & 0x4F00)
	s.Sync9 = (s.Sync9 &^ 0x000F) | ((v >> 8) & 0x000F)
	if doIrq := v&(1<<13) != 0 && s.Sync9&(1<<14) != 0; doIrq {
		s.irq9.SetIRQ(irq.IRQ_IPC_SYNC)
	}
}

func (s *Sync) Write9Hi(v8 uint8) {
	v := uint16(v8) << 8
	s.Sync9 = (s.Sync9 &^ 0x4F00) | (v & 0x4F00)
	s.Sync7 = (s.Sync7 &^ 0x000F) | ((v >> 8) & 0x000F)
	if doIrq := v&(1<<13) != 0 && s.Sync7&(1<<14) != 0; doIrq {
		s.irq7.SetIRQ(irq.IRQ_IPC_SYNC)
	}
}

type Fifo struct {
	Irq                *irq.Irq
	Buffer             [0x10]uint32
	Value              uint32
	Length, Head, Tail uint8
	Error              bool
	IrqEmpty           bool
	IrqNotEmpty        bool
	wasEmptyIrq        bool
	wasNotEmptyIrq     bool
	Enabled            bool
}

func (f *Fifo) Empty() bool { return f.Length == 0 }
func (f *Fifo) Full() bool  { return f.Length == 0x10 }

func (f *Fifo) Write(v uint32) (ok bool) {
	if f.Full() {
		return false
	}

	f.Buffer[f.Tail] = v
	f.Tail = (f.Tail + 1) & 0xF
	f.Length++
	return true
}

func (f *Fifo) Read() (v uint32, ok bool) {
	if f.Empty() {
		return f.Value, false
	}

	f.Value = f.Buffer[f.Head]
	f.Head = (f.Head + 1) & 0xF
	f.Length--
	return f.Value, true
}

func (i *Ipc) WriteCnt(v, b uint8, arm9 bool) {
	src, dst := &i.Fifo9to7, &i.Fifo7to9
	if !arm9 {
		src, dst = &i.Fifo7to9, &i.Fifo9to7
	}

	switch b {
	case 0:

		src.IrqEmpty = (v>>2)&1 != 0
		if flush := (v>>3)&1 != 0; flush {
			src.Value = 0
			src.Buffer = [0x10]uint32{}
			src.Length = 0
			src.Head = 0
			src.Tail = 0
		}
	case 1:
		dst.IrqNotEmpty = (v>>2)&1 != 0

		if ackErr := (v>>6)&1 != 0; ackErr {
			src.Error = false
		}

		src.Enabled = v&0x80 != 0
	}
	i.updateIRQs()
}

func (i *Ipc) ReadCnt(b uint8, arm9 bool) uint8 {
	src, dst := &i.Fifo9to7, &i.Fifo7to9
	if !arm9 {
		src, dst = &i.Fifo7to9, &i.Fifo9to7
	}

	v := uint8(0)

	if b == 0 {

		if src.Empty() {
			v |= 1 << 0
		}
		if src.Full() {
			v |= 1 << 1
		}
		if dst.IrqEmpty {
			v |= 1 << 2
		}
		return v
	}

	if dst.Empty() {
		v |= 1 << 0
	}
	if dst.Full() {
		v |= 1 << 1
	}
	if dst.IrqNotEmpty {
		v |= 1 << 2
	}
	if src.Error {
		v |= 1 << 6
	}
	if src.Enabled {
		v |= 1 << 7
	}

	return v
}

func (i *Ipc) WriteFifo(v uint32, arm9 bool) {
	src := &i.Fifo9to7
	if !arm9 {
		src = &i.Fifo7to9
	}

	defer i.updateIRQs()

	if !src.Enabled {
		return
	}

	if ok := src.Write(v); !ok {
		src.Error = true
	}
}

func (i *Ipc) ReadFifo(arm9 bool) uint32 {
	src, dst := &i.Fifo9to7, &i.Fifo7to9
	if !arm9 {
		src, dst = &i.Fifo7to9, &i.Fifo9to7
	}

	if !src.Enabled {
		return dst.Value
	}

	v, ok := dst.Read()
	if !ok {
		src.Error = true
		return dst.Value
	}

	i.updateIRQs()

	return v
}

func (i *Ipc) updateIRQs() {
	for j := range 2 {
		src, dst := &i.Fifo9to7, &i.Fifo7to9
		if j > 0 {
			src, dst = &i.Fifo7to9, &i.Fifo9to7
		}

		isEmptyIrq := src.Empty() && src.IrqEmpty
		isNotEmptyIrq := !dst.Empty() && dst.IrqNotEmpty

		if !src.wasEmptyIrq && isEmptyIrq {
			src.Irq.SetIRQ(irq.IRQ_IPC_SEND_FIFO)
		}

		if !src.wasNotEmptyIrq && isNotEmptyIrq {
			src.Irq.SetIRQ(irq.IRQ_IPC_RECV_FIFO)
		}

		src.wasEmptyIrq = isEmptyIrq
		src.wasNotEmptyIrq = isNotEmptyIrq
	}
}
