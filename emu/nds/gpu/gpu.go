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
	v                      uint16
	TextureMapping         bool
	HighlightShading       bool
	AlphaTesting           bool
	AntiAliasing           bool
	ColorRdlinesOverflow   bool
	PolygonRamOverflow     bool
	RearPlaneBitmapEnabled bool
}
