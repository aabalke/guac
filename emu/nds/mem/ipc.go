package mem

import (
	"github.com/aabalke/guac/emu/nds/irq"
)

type Ipc struct {
	Fifo7 Fifo
	Fifo9 Fifo
	Sync  Sync
}

func NewIpc(irq7, irq9 *irq.Irq) *Ipc {
	ipc := &Ipc{}
	ipc.Fifo7.Irq = irq7
	ipc.Fifo9.Irq = irq9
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
	IrqSendEmpty       bool
	IrqRecvNotEmpty    bool
	wasIrqSendEmpty    bool
	wasIrqRecvNotEmpty bool
	Enabled            bool

	Cnt uint16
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

func (i *Ipc) WriteCnt(v8, b uint8, arm9 bool) {
	v := uint16(v8) << (b * 8)

	sender := &i.Fifo9
	if !arm9 {
		sender = &i.Fifo7
	}

	defer i.updateIRQs()

	if b == 0 {

		sender.IrqSendEmpty = v&(1<<2) != 0

		if flush := v&(1<<3) != 0; flush {
			sender.Value = 0
			sender.Buffer = [0x10]uint32{}
			sender.Length = 0
			sender.Head = 0
			sender.Tail = 0
		}
		return
	}

	sender.IrqRecvNotEmpty = v&(1<<10) != 0

	if ackErr := v&(1<<14) != 0; ackErr {
		sender.Error = false
	}

	sender.Enabled = v&(1<<15) != 0
}

func (i *Ipc) ReadCntFull(arm9 bool) uint16 {
	sender, recver := &i.Fifo9, &i.Fifo7
	if !arm9 {
		sender, recver = &i.Fifo7, &i.Fifo9
	}

	v := uint16(0)
	if sender.Empty() {
		v |= 1 << 0
	}
	if sender.Full() {
		v |= 1 << 1
	}
	if sender.IrqSendEmpty {
		v |= 1 << 2
	}
	if recver.Empty() {
		v |= 1 << 8
	}
	if recver.Full() {
		v |= 1 << 9
	}
	if sender.IrqRecvNotEmpty {
		v |= 1 << 10
	}
	if sender.Error {
		v |= 1 << 14
	}
	if sender.Enabled {
		v |= 1 << 15
	}

	return v
}

func (i *Ipc) ReadCnt(b uint8, arm9 bool) uint8 {
	v := i.ReadCntFull(arm9)
	return uint8(v >> (b * 8))
}

func (i *Ipc) FifoSend(v uint32, arm9 bool) {
	sender := &i.Fifo9
	if !arm9 {
		sender = &i.Fifo7
	}

	if !sender.Enabled {
		return
	}

	defer i.updateIRQs()

	if ok := sender.Write(v); !ok {
		sender.Error = true
	}
}

func (i *Ipc) FifoRecv(arm9 bool) uint32 {
	sender, recver := &i.Fifo9, &i.Fifo7
	if !arm9 {
		sender, recver = &i.Fifo7, &i.Fifo9
	}

	if !sender.Enabled {
		return recver.Value
	}

	defer i.updateIRQs()

	v, ok := recver.Read()
	if !ok {
		sender.Error = true
		return recver.Value
	}

	return v
}

func (i *Ipc) updateIRQs() {
	for j := range 2 {

		sender, recver := &i.Fifo9, &i.Fifo7
		if j > 0 {
			sender, recver = &i.Fifo7, &i.Fifo9
		}

		isEmptyIrq := sender.Empty() && sender.IrqSendEmpty
		isNotEmptyIrq := !recver.Empty() && sender.IrqRecvNotEmpty

		if !sender.wasIrqSendEmpty && isEmptyIrq {
			sender.Irq.SetIRQ(irq.IRQ_IPC_SEND_FIFO)
		}

		if !sender.wasIrqRecvNotEmpty && isNotEmptyIrq {
			sender.Irq.SetIRQ(irq.IRQ_IPC_RECV_FIFO)
		}

		sender.wasIrqSendEmpty = isEmptyIrq
		sender.wasIrqRecvNotEmpty = isNotEmptyIrq
	}
}
