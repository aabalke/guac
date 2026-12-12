package gpu

import "github.com/aabalke/guac/emu/nds/gpu/rast"

const REAR_SIZE = 256 * 256

type RearPlane struct {
	Color            [REAR_SIZE]rast.Color
	Depth            [REAR_SIZE]float64
	Fog              [REAR_SIZE]bool
	Vram             *Vram
	ClearColor       rast.Color
	Id               uint32
	ClearDepth       uint32
	OffsetX, OffsetY uint32
	Enabled          uint8
	FogEnabled       bool
}

func (r *RearPlane) Cache() {
	const (
		SLOT2 = 0x40000
		SLOT3 = 0x60000
	)

	for i := range uint32(REAR_SIZE) {
		color := uint32(r.Vram.ReadTexture16(SLOT2 + i*2))
		if transparent := color&0x8000 == 0; transparent {
			r.Color[i] = rast.Transparent
			continue
		}

		r.Color[i] = Write15BitColor(color)
	}

	for i := range uint32(REAR_SIZE) {
		depth := uint32(r.Vram.ReadTexture16(SLOT3 + i*2))
		r.Fog[i] = depth&0x8000 != 0
		depth = ((depth & 0x7FFF) * 0x200) + 0x1FF // desmume / ndsemu say this correct
		r.Depth[i] = float64(depth)
	}
}
