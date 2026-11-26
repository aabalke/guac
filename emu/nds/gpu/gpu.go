package gpu

import (
	"github.com/aabalke/guac/config"
)

type Gpu struct {
	GeoEngine *GeoEngine
	Buffers   *Buffers
	Render    *Render
	Export    *Export
	RearPlane RearPlane
	Vram      Vram

	Disp1Dot struct {
		param uint16
		V     float64
	}
}

type Irq interface {
	SetIRQ(irq uint32)
}

func NewGpu(irq Irq, doDmas func()) *Gpu {
	g := &Gpu{}
	g.Buffers = NewBuffers()
	g.GeoEngine = NewGeoEngine(g.Buffers, irq, &g.Vram, doDmas)
	g.Render = NewRender(g, g.Buffers, &g.RearPlane)
	g.RearPlane.Vram = &g.Vram

	g.Export = NewExport(
		config.Conf.Nds.Export.Directory,
		config.Conf.Nds.Export.ShadowPolys,
		g,
	)

	return g
}

type Disp3dCnt struct {
	Fog                    *Fog
	TextureMapping         bool
	HighlightShading       bool
	AlphaTesting           bool
	AlphaBlending          bool
	AntiAliasing           bool
	EdgeMarking            bool
	ColorRdlinesOverflow   bool
	PolygonRamOverflow     bool
	RearPlaneBitmapEnabled bool
	v                      uint16
}

func (d *Disp3dCnt) Read(b uint8) uint8 {
	return uint8(d.v >> (b * 8))
}

func (d *Disp3dCnt) Write(v, b uint8) {
	if b == 0 {
		d.TextureMapping = v&(1<<0) != 0
		d.HighlightShading = v&(1<<1) != 0
		d.AlphaTesting = v&(1<<2) != 0
		d.AlphaBlending = v&(1<<3) != 0
		d.AntiAliasing = v&(1<<4) != 0
		d.EdgeMarking = v&(1<<5) != 0
		d.Fog.AlphaOnly = v&(1<<6) != 0
		d.Fog.Enabled = v&(1<<7) != 0
		d.v = (d.v &^ 0xFF) | uint16(v)
		return
	}

	d.v = (d.v &^ (0x4F << 8)) | (uint16(v&0x4F) << 8)

	d.Fog.Step = 0x400 >> (v & 0xF)
	d.Fog.UpdateBoundaries()

	if v&(1<<4) != 0 {
		d.ColorRdlinesOverflow = false
		d.v &^= 1 << 12
	}

	if v&(1<<5) != 0 {
		d.PolygonRamOverflow = false
		d.v &^= 1 << 13
	}

	d.RearPlaneBitmapEnabled = (v>>6)&1 != 0
}
