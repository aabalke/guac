package spi

import (
	"encoding/binary"
	"fmt"
)

const (
	CH_TEMP0   = 0
	CH_TOUCHY  = 1
	CH_BATTERY = 2
	CH_TOUCHZ1 = 3
	CH_TOUCHZ2 = 4
	CH_TOUCHX  = 5
	CH_AUX     = 6
	CH_TEMP1   = 7

	MODE_DIFF = 0
	MODE_SING = 1
)

type Tsc struct {
	Firmware *Firmware
	Input2   *uint8
	Control  uint8
	TouchX   uint16
	TouchY   uint16

	pos uint8
	res uint16
}

func NewTsc(input2 *uint8) *Tsc {
	return &Tsc{
		Input2: input2,
	}
}

func (t *Tsc) Transfer(v uint8) uint8 {
	out := uint8(0)

	switch t.pos {
	case 1:
		out = uint8(t.res >> 5)
	case 2:
		out = uint8(t.res << 3)
	}

	if v&0x80 != 0 {
		switch ch := (v >> 4) & 7; ch {
		case CH_TEMP0:
			t.res = 0x800
		case CH_TOUCHY:

			if pressed := *t.Input2&0x40 == 0; pressed {
				adcY1 := int(binary.LittleEndian.Uint16(t.Firmware.Data[0x3FE00+0x5A:]))
				scrY1 := int(t.Firmware.Data[0x3FE00+0x5D])
				adcY2 := int(binary.LittleEndian.Uint16(t.Firmware.Data[0x3FE00+0x60:]))
				scrY2 := int(t.Firmware.Data[0x3FE00+0x63])
				t.res = uint16((int(t.TouchY)-scrY1+1)*(adcY2-adcY1)/(scrY2-scrY1) + adcY1)
			} else {
				t.res = 0xFFF
			}

		case CH_TOUCHX:
			if pressed := *t.Input2&0x40 == 0; pressed {
				adcX1 := int(binary.LittleEndian.Uint16(t.Firmware.Data[0x3FE00+0x58:]))
				scrX1 := int(t.Firmware.Data[0x3FE00+0x5C])
				adcX2 := int(binary.LittleEndian.Uint16(t.Firmware.Data[0x3FE00+0x5E:]))
				scrX2 := int(t.Firmware.Data[0x3FE00+0x62])
				t.res = uint16((int(t.TouchX)-scrX1+1)*(adcX2-adcX1)/(scrX2-scrX1) + adcX1)
			} else {
				t.res = 0x0
			}

		case CH_TOUCHZ1, CH_TOUCHZ2, CH_AUX:
			t.res = 0x0

		default:
			fmt.Printf("UNSETUP TOUCH SPI CHANNEL %d\n", ch)
		}

		if conv8 := v&(1<<3) != 0; conv8 {
			t.res &= 0x0FF0
		}

	} else {
		t.pos++
	}

	return out
}

func (t *Tsc) Deselect() { t.res = 0 }
