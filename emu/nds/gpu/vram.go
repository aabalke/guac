package gpu

import "encoding/binary"

type Vram struct {
	TextureSlots *[4]*[0x20000]uint8
	TexPalSlots  *[6]*[0x4000]uint8
}

func (vm *Vram) ReadTexture(addr uint32) uint8 {
	region := addr >> 17

	if region >= 4 || vm.TextureSlots[region] == nil {
		return 0
	}

	return vm.TextureSlots[region][addr&0x1FFFF]
}

func (vm *Vram) ReadTexture16(addr uint32) uint16 {
	region := addr >> 17

	if region >= 4 || vm.TextureSlots[region] == nil {
		return 0
	}

	return binary.LittleEndian.Uint16(vm.TextureSlots[region][addr&0x1FFFF:])
}

func (vm *Vram) ReadPalTexture(addr uint32) uint16 {
	region := addr >> 14

	if region >= 6 || vm.TexPalSlots[region] == nil {
		return 0
	}

	return binary.LittleEndian.Uint16(vm.TexPalSlots[region][addr&0x3FFF:])
}
