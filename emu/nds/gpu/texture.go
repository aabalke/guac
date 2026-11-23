package gpu

import (
	"github.com/aabalke/guac/emu/nds/gpu/gl"
)

const (
	TEX_FMT_NONE = iota
	TEX_FMT_A3I5
	TEX_FMT_4_PAL
	TEX_FMT_16_PAL
	TEX_FMT_256_PAL
	TEX_FMT_4X4
	TEX_FMT_A5I3
	TEX_FMT_DIRECT
)

type TextureCache map[key]*[]gl.Color

type key struct{ base, offset uint32 }

func (t *TextureCache) Reset() {
	clear(*t)
}

func (t *TextureCache) Add(vram *Vram, tex *Texture, key key) *[]gl.Color {
	switch tex.Format {
	case TEX_FMT_4_PAL:
		return t.getPaletted(vram, tex, 2, 2)
	case TEX_FMT_16_PAL:
		return t.getPaletted(vram, tex, 4, 1)
	case TEX_FMT_256_PAL:
		return t.getPaletted(vram, tex, 8, 0)
	case TEX_FMT_A3I5:
		return t.getTranslucent(vram, tex, 5)
	case TEX_FMT_A5I3:
		return t.getTranslucent(vram, tex, 3)
	case TEX_FMT_4X4:
		return t.getCompressed(vram, tex)
	case TEX_FMT_DIRECT:
		return t.getDirect(vram, tex)
	default:
		return nil
	}
}

func (t *TextureCache) Get(vram *Vram, tex *Texture) *[]gl.Color {
	key := key{tex.PaletteBaseAddr, tex.VramOffset}
	if v, ok := (*t)[key]; ok {
		return v
	}
	(*t)[key] = t.Add(vram, tex, key)
	return (*t)[key]
}

func (t *TextureCache) getDirect(vram *Vram, tex *Texture) *[]gl.Color {
	out := make([]gl.Color, tex.SizeS*tex.SizeT)

	for y := range tex.SizeT {
		for x := range tex.SizeS {
			i := x + (y * tex.SizeS)
			addr := tex.VramOffset + (i * 2)
			data := vram.ReadTexture16(addr)

			if transparent := data&0x8000 == 0; transparent {
				out[i] = gl.Transparent
				continue
			}

			out[i] = Write15BitColor(uint32(data))
		}
	}

	return &out
}

func (t *TextureCache) getPaletted(vram *Vram, tex *Texture, bitsPerTexel, bitsPerTexelShift uint32) *[]gl.Color {
	out := make([]gl.Color, tex.SizeS*tex.SizeT)

	palBase := tex.PaletteBaseAddr

	if bitsPerTexel == 2 {
		palBase *= 0x8
	} else {
		palBase *= 0x10
	}

	for i := range tex.SizeS * tex.SizeT {

		palIdx := uint32(vram.ReadTexture(tex.VramOffset + (i >> bitsPerTexelShift)))
		palIdx = (palIdx >> ((i & ((8 / bitsPerTexel) - 1)) * bitsPerTexel)) & ((1 << bitsPerTexel) - 1)

		if palIdx == 0 && tex.TransparentZero {
			out[i] = gl.Transparent
			continue
		}

		// palettes take up 2 bytes each
		data := vram.ReadPalTexture(palBase + palIdx*2)
		out[i] = Write15BitColor(uint32(data))
	}

	return &out
}

func (t *TextureCache) getTranslucent(vram *Vram, tex *Texture, colorBits uint8) *[]gl.Color {
	out := make([]gl.Color, tex.SizeS*tex.SizeT)

	tex.PaletteBaseAddr *= 0x10

	for i := range tex.SizeS * tex.SizeT {

		var (
			palIdx   = uint32(vram.ReadTexture(tex.VramOffset + i))
			colorIdx = (palIdx & ((1 << colorBits) - 1)) * 2
			data     = vram.ReadPalTexture(tex.PaletteBaseAddr + colorIdx)
		)

		out[i] = Write15BitColor(uint32(data))

		switch colorBits {
		case 3:
			out[i].A = float32(palIdx>>3) / 31
		case 5:
			out[i].A = float32(palIdx>>5) / 7
		}
	}

	return &out
}

// rasky/ndsemu
func (t *TextureCache) getCompressed(vram *Vram, tex *Texture) *[]gl.Color {
	off := tex.VramOffset
	out := make([]gl.Color, tex.SizeS*tex.SizeT)

	const SLOT_SIZE = 128 * 1024

	var xtraoff uint32
	switch slot := off / SLOT_SIZE; slot {
	case 0:
		xtraoff = SLOT_SIZE + off/2
	case 2:
		xtraoff = SLOT_SIZE + (off-2*SLOT_SIZE)/2 + 0x10000
	default:
		panic("Invalid Slot 4x4 Compressed Texture")
	}

	for y := uint32(0); y < tex.SizeT; y += 4 {
		for x := uint32(0); x < tex.SizeS; x += 4 {

			var (
				palInfo = uint32(vram.ReadTexture16(xtraoff))
				mode    = palInfo >> 14
				paloff  = (palInfo & 0x3FFF) * 4
				palAddr = (tex.PaletteBaseAddr * 0x10) + paloff

				colors = [4]uint16{
					vram.ReadPalTexture(palAddr + 0),
					vram.ReadPalTexture(palAddr + 2),
				}
			)

			xtraoff += 2

			switch mode {
			case 0:
				colors[2] = vram.ReadPalTexture(palAddr + 4)
			case 1:
				r0, g0, b0 := colors[0]&0x1F, (colors[0]>>5)&0x1F, (colors[0]>>10)&0x1F
				r1, g1, b1 := colors[1]&0x1F, (colors[1]>>5)&0x1F, (colors[1]>>10)&0x1F
				colors[2] = ((r0 + r1) / 2) | (((g0 + g1) / 2) << 5) | (((b0 + b1) / 2) << 10)
			case 2:
				colors[2] = vram.ReadPalTexture(palAddr + 4)
				colors[3] = vram.ReadPalTexture(palAddr + 6)
			case 3:
				r0, g0, b0 := colors[0]&0x1F, (colors[0]>>5)&0x1F, (colors[0]>>10)&0x1F
				r1, g1, b1 := colors[1]&0x1F, (colors[1]>>5)&0x1F, (colors[1]>>10)&0x1F
				colors[2] = ((r0*5 + r1*3) / 8) | (((g0*5 + g1*3) / 8) << 5) | (((b0*5 + b1*3) / 8) << 10)
				colors[3] = ((r1*5 + r0*3) / 8) | (((g1*5 + g0*3) / 8) << 5) | (((b1*5 + b0*3) / 8) << 10)
			}

			for j := range uint32(4) {
				pack := vram.ReadTexture(off)
				off++
				for i := range uint32(4) {
					k := ((y+j)<<tex.PitchShift + (x + i))
					tex := (pack >> uint(i*2)) & 3

					if tex == 3 && mode <= 1 {
						out[k] = gl.Transparent
						continue
					}

					out[k] = Write15BitColor(uint32(colors[tex]))
				}
			}
		}
	}

	return &out
}
