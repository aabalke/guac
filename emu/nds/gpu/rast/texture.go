package rast

import (
	"math"

	"github.com/aabalke/guac/utils"
)

type Texture struct {
	CachedTexture    *[]Color
	ToonTbl          *[32]Color
	Width, Height    int
	Mode             uint8
	RepeatS, RepeatT bool
	FlipS, FlipT     bool
	IsHighlight      bool
}

func (t *Texture) Sample(u, v float32) Color {
	if idx := t.getTextureIdx(u, v); idx < len(*t.CachedTexture) {
		return (*t.CachedTexture)[idx]
	}

	return Transparent
}

func (t *Texture) getTextureIdx(u, v float32) int {
	x := int(u * float32(t.Width))
	y := int(v * float32(t.Height))

	if t.RepeatT {

		flip := t.FlipT && int64(math.Floor(float64(v)))&1 != 0
		v -= float32(math.Floor(float64(v)))
		if v < 0 {
			v += 1.0 // clamp negative residual from float imprecision - necessary arm64
		}
		tmp := int(v * float32(t.Height))

		// does tmp need - 1 not just flip??

		if flip {
			y = t.Height - tmp - 1
		} else {
			y = tmp
		}

	} else {
		y = min(t.Height-1, y)
		y = max(y, 0)
	}

	if t.RepeatS {
		flip := t.FlipS && int64(math.Floor(float64(u)))&1 != 0
		u -= float32(math.Floor(float64(u)))
		if u < 0 {
			u += 1.0 // clamp negative residual from float imprecision - necessary arm64
		}
		tmp := int(u * float32(t.Width))

		// does tmp need - 1 not just flip??

		if flip {
			x = t.Width - tmp - 1
		} else {
			x = tmp
		}

	} else {
		x = min(t.Width-1, x)
		x = max(x, 0)
	}

	return (x + y*t.Width)
}

func (t *Texture) BlendTexture(v *Vertex) {
	tColor := White
	if t.CachedTexture != nil {
		tColor = t.Sample(v.Texture.X, v.Texture.Y)
	}

	switch t.Mode {
	case 0:
		v.Color = Modulate(v.Color, tColor)
	case 1:
		v.Color = Decal(v.Color, tColor)
	case 2:
		v.Color = ToonHighlight(t, v.Color, tColor)
	case 3:
		v.Color = Shadow()
	}

	v.Color.A = utils.FloatRound(v.Color.A, 0.05)
}

func Modulate(v, t Color) Color {
	return Color{
		R: min(1, (v.R * t.R)),
		G: min(1, (v.G * t.G)),
		B: min(1, (v.B * t.B)),
		A: min(1, (v.A * t.A)),
	}
}

func Decal(v, t Color) Color {
	return Color{
		R: min(1, (v.R*(1-t.A))+(t.R*t.A)),
		G: min(1, (v.G*(1-t.A))+(t.G*t.A)),
		B: min(1, (v.B*(1-t.A))+(t.B*t.A)),
		A: v.A,
	}
}

func ToonHighlight(tex *Texture, v, t Color) Color {
	const FACTOR = 32.0
	const F = 1 / (FACTOR * FACTOR)
	toon := tex.ToonTbl[uint32(v.R*FACTOR)&0x1F]

	a := Color{
		R: t.R*toon.R - F,
		G: t.G*toon.G - F,
		B: t.B*toon.B - F,
		A: t.A*v.A - F,
	}

	if tex.IsHighlight {
		a.R += toon.R
		a.G += toon.G
		a.B += toon.B
	}

	a.R = max(0, min(1, a.R))
	a.G = max(0, min(1, a.G))
	a.B = max(0, min(1, a.B))
	a.A = max(0, min(1, a.A))
	return a
}

func Shadow() Color {
	return Transparent
}
