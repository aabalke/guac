package gpu

import "github.com/aabalke/guac/emu/nds/gpu/rast"

type RearPlane struct {
	paramActive      [8]bool
	Enabled          bool
	ClearColor       rast.Color
	FogEnabled       bool
	Id               uint32
	ClearDepth       uint32
	OffsetX, OffsetY uint32
	VRAM             *Vram

	Color [256 * 256]rast.Color
	Depth [256 * 256]float64
	Fog   [256 * 256]bool
}

func (r *RearPlane) Write(addr uint32, v uint8) {
	// disable rearplane if all zero
	r.paramActive[addr-0x350] = v != 0
	r.Enabled = false
	for _, v := range r.paramActive {
		if v {
			r.Enabled = true
		}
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
		r.Id = uint32(v & 0b11_1111)
	case 0x354:
		r.ClearDepth &^= 0xFF
		r.ClearDepth |= uint32(v)
	case 0x355:
		r.ClearDepth &^= 0xFF << 8
		r.ClearDepth |= uint32(v&^0x80) << 8
	case 0x356:
		r.OffsetX = uint32(v)
	case 0x357:
		r.OffsetY = uint32(v)
	}
}

func (r *RearPlane) Cache() {
	vram := r.VRAM

	const (
		SLOT2_BASE = 0x40000
		SLOT3_BASE = 0x60000
		REAR_SIZE  = uint32(256 * 256)
	)

	for i := range REAR_SIZE {

		colorData := vram.ReadTexture16(SLOT2_BASE + i*2)
		if transparent := colorData&0x8000 == 0; transparent {
			r.Color[i] = rast.Transparent
		} else {
			r.Color[i] = Write15BitColor(uint32(colorData))
		}

		depthData := vram.ReadTexture16(SLOT3_BASE + i*2)

		depth := uint32(depthData &^ 0x8000)
		//depth = (depth * 0x200) + ((depth + 1)/ 0x8000) * 0x1FF //gbatek wrong
		depth = (depth * 0x200) + 0x1FF // desmume / ndsemu say this correct

		r.Depth[i] = float64(depth)
		r.Fog[i] = depthData&0x8000 != 0
	}
}
