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

func (r *RearPlane) Write(addr uint32, v uint8) {
	if bitIdx := uint8(1 << (addr - 0x350)); v != 0 {
		r.Enabled = r.Enabled | bitIdx
	} else {
		r.Enabled = (r.Enabled &^ bitIdx)
	}

	switch addr {
	case 0x350:
		r.ClearColor = Convert15BitByte(r.ClearColor, v, 0)
	case 0x351:
		r.ClearColor = Convert15BitByte(r.ClearColor, v, 1)
		r.FogEnabled = v&0x80 != 0
	case 0x352:
		r.ClearColor.A = float32(v&0x1F) / 0x1F
	case 0x353:
		r.Id = uint32(v & 0x3F)
	case 0x354:
		r.ClearDepth = (r.ClearDepth &^ 0x00FF) | uint32(v)
	case 0x355:
		r.ClearDepth = (r.ClearDepth &^ 0xFF00) | (uint32(v&0x7F) << 8)
	case 0x356:
		r.OffsetX = uint32(v)
	case 0x357:
		r.OffsetY = uint32(v)
	}
}

func (r *RearPlane) Cache() {
	const (
		SLOT2_BASE = 0x40000
		SLOT3_BASE = 0x60000
	)

	for i := range uint32(REAR_SIZE) {

		colorData := r.Vram.ReadTexture16(SLOT2_BASE + i*2)
		if transparent := colorData&0x8000 == 0; transparent {
			r.Color[i] = rast.Transparent
		} else {
			r.Color[i] = Write15BitColor(uint32(colorData))
		}

		depthData := r.Vram.ReadTexture16(SLOT3_BASE + i*2)

		depth := uint32(depthData &^ 0x8000)
		//depth = (depth * 0x200) + ((depth + 1)/ 0x8000) * 0x1FF //gbatek wrong
		depth = (depth * 0x200) + 0x1FF // desmume / ndsemu say this correct

		r.Depth[i] = float64(depth)
		r.Fog[i] = depthData&0x8000 != 0
	}
}
