package gpu

import (
	"fmt"
	"math"
	"sort"

	"github.com/aabalke/guac/emu/nds/gpu/rast"
)

const (
	WIDTH  = 256
	HEIGHT = 192

	DEF_REAR_POLY_ID = 0xFF
)

type Render struct {
	Gpu       *Gpu
	Context   *rast.Context
	Buffers   *Buffers
	RearPlane *RearPlane
	Palettes  []uint32
	Alphas    []uint32
}

func NewRender(g *Gpu, buffers *Buffers, rp *RearPlane) *Render {
	return &Render{
		Gpu:       g,
		Buffers:   buffers,
		Context:   rast.NewContext(WIDTH, HEIGHT),
		RearPlane: rp,
		Palettes:  make([]uint32, WIDTH*HEIGHT),
		Alphas:    make([]uint32, WIDTH*HEIGHT),
	}
}

func (r *Render) ResetRasterizer() {
	r.Context.ClearColor = rast.Transparent

	if r.RearPlane.Enabled == 0 {
		r.Context.EdgeClearId = DEF_REAR_POLY_ID
		r.Context.ClearDepth = uint32(rast.MAX_DEPTH)

		r.Context.ClearBuffers(
			rast.Transparent,
			rast.MAX_DEPTH,
			false,
			DEF_REAR_POLY_ID,
			false,
		)
		return
	}

	r.Context.EdgeClearId = r.RearPlane.Id

	if bitmap := r.Gpu.GeoEngine.Disp3dCnt.RearPlaneBitmapEnabled; bitmap {
		r.Context.ClearDepth = r.RearPlane.ClearDepth
		r.Context.ClearBuffers(
			rast.Transparent,
			rast.MAX_DEPTH,
			false,
			r.RearPlane.Id,
			false,
		)

		r.ClearBitmapPlane()
		return
	}

	r.Context.ClearDepth = r.RearPlane.ClearDepth
	r.Context.ClearBuffers(
		r.RearPlane.ClearColor,
		float32(r.RearPlane.ClearDepth),
		false,
		r.RearPlane.Id,
		r.RearPlane.FogEnabled,
	)
}

func (r *Render) ClearBitmapPlane() {
	// could dma copy to buffers if zero offset
	rp := &r.Gpu.RearPlane
	for i := range r.Context.Height * r.Context.Width {
		r.Context.ColorBuffer[i] = rp.Color[i]
		r.Context.FogEnabledBuffer[i] = rp.Fog[i]

		// depth is z normalized range 0...1, w is 4096 (W far, W near is 0)
		d := float32(rp.Depth[i])
		r.Context.DepthBuffer[i] = d / 0xFF_FFFF
		r.Context.DepthBufferW[i] = d / 0x1000
	}
}

func IsAlpha(p *Polygon) bool {
	// Check if the texture contains an alpha value (and we're using it)
	switch {
	case p.Texture.Format == TEX_A3I5 && (p.Mode == 0 || p.Mode == 2):
		return true
	case p.Texture.Format == TEX_A5I3 && (p.Mode == 0 || p.Mode == 2):
		return true
	default:
		return p.Alpha > 0 && p.Alpha < 1
	}
}

func (r *Render) UpdateRender() {
	r.ResetRasterizer()

	buf := r.Buffers.bufRen
	polys := buf.Polys[:buf.PolyCnt]

	r.Context.DepthW = buf.DepthBufferW

	// solid polygons sorted first, followed by translucent (unless manual sort alpha)

	sort.SliceStable(polys, func(i, j int) bool {
		isolid := !IsAlpha(&polys[i])
		jsolid := !IsAlpha(&polys[j])
		if isolid && !jsolid {
			return true
		} else if jsolid && !isolid {
			return false
		}
		// Polygons have the same translucent / solid status

		// Second: sort by "y" solid polygons (or all polygons if
		// alphaYSort is true)
		minY := func(poly *Polygon) float32 {
			m := float32(math.MaxFloat32)
			for i := range len(poly.Vertices) {
				m = min(poly.Vertices[i].Position.Y, m)
			}

			return m
		}

		if isolid || buf.ManualSort {

			iy := minY(&polys[i])
			jy := minY(&polys[j])
			switch {
			case iy < jy:
				return true
			case jy < iy:
				return false
			}
		}
		// Now polygons have the same y
		// FIXME: sort left-to-right? For now, ignore.

		// Polygons have the same sorting properties.
		// Return false so that stable sorting keeps them in the right order
		return false
	})

	for i := range len(polys) {
		// 1 dot check seems unneeded
		//if !p.valid1DotDepth(r.Rasterizer.Disp1Dot.V) {
		//    return
		//}

		r.RenderPolygon(&polys[i])
	}

	if r.Context.EdgeEnabled {
		r.ApplyEdge(buf.DepthBufferW)
	}

	if r.Gpu.GeoEngine.Fog.Enabled {
		r.ApplyFog(buf.DepthBufferW)
	}

	for i, c := range r.Context.ColorBuffer {
		r5 := uint32(min(0x1F, max(0, c.R*0x1F)))
		g5 := uint32(min(0x1F, max(0, c.G*0x1F))) << 5
		b5 := uint32(min(0x1F, max(0, c.B*0x1F))) << 10
		a5 := uint32(min(0x1F, max(0, c.A*0x1F)))
		r.Palettes[i] = r5 | g5 | b5
		r.Alphas[i] = a5
	}
}

func (r *Render) ApplyFog(depthW bool) {
	fog := &r.Gpu.GeoEngine.Fog

	for i := range r.Context.Height * r.Context.Width {

		if !r.Context.FogEnabledBuffer[i] {
			continue
		}

		var depth float32

		// depth is z normalized range 0...1, w is 4096 (W far, W near is 0)
		if depthW {
			depth = r.Context.DepthBufferW[i] * 8
		} else {
			depth = r.Context.DepthBuffer[i] * 0x7FFF
		}

		depth = max(0, min(depth, 0x7FFF))

		r.Context.ColorBuffer[i] = fog.ApplyFog(r.Context.ColorBuffer[i], float64(depth))
	}
}

func (r *Render) ApplyEdge(depthW bool) {
	depths := &r.Context.DepthBuffer
	if depthW {
		depths = &r.Context.DepthBufferW
	}

Outer:
	for i := range r.Context.Height * r.Context.Width {

		if !r.Context.EdgeBuffer[i] {
			continue
		}

		id := r.Context.PolyIdBuffer[i]
		neighbors := [4]int{
			i - 1,
			i + 1,
			i - r.Context.Width,
			i + r.Context.Width,
		}

		for j, n := range neighbors {
			if screenOut := (n < 0 ||
				n >= len(r.Context.PolyIdBuffer) ||
				(j == 0 && n%r.Context.Width == r.Context.Width-1) ||
				(j == 1 && n%r.Context.Width == 0)); screenOut {

				if nid := r.Context.EdgeClearId; nid == id {
					continue
				}

				if (*depths)[i] < float32(r.Context.ClearDepth)/rast.MAX_DEPTH {
					r.Context.ColorBuffer[i] = r.Gpu.GeoEngine.Edge.Color[id/8]
					continue Outer
				}

			} else {

				if nid := r.Context.PolyIdBuffer[n]; nid == id {
					continue
				}

				if (*depths)[i] < (*depths)[n] {
					r.Context.ColorBuffer[i] = r.Gpu.GeoEngine.Edge.Color[id/8]
					continue Outer
				}
			}
		}
	}
}

func (r *Render) RenderPolygon(p *Polygon) {
	if len(p.Vertices) == 0 {
		return
	}

	if p.Cull == 0 {
		return
	}

	r.Context.Cull = p.Cull
	r.Context.PolygonFogEnabled = p.FogEnabled
	r.Context.DepthEqual = p.DrawEqualDepthPixels
	r.Context.NewTranslucentDepth = p.SetNewTranslucentDepth
	r.Context.PolygonId = p.Id
	r.Context.PolygonOpaque = p.AlphaV == 0x1F || p.AlphaV == 0
	//r.Context.Wireframe = p.AlphaV == 0

	switch p.PrimitiveType {
	case PRIM_SEP_TRI:

		if invalidCnt := len(p.Vertices)%3 != 0; invalidCnt {
			fmt.Printf("Separate Tri Polygon has invalid vert count.\n")
			p.Vertices = p.Vertices[:(len(p.Vertices)/3)*3]
		}

		for i := 0; i < len(p.Vertices); i += 3 {
			r.Context.Texture = p.Vertices[i].NdsTexture
			if p.Vertices[i].NdsTexture != nil {
				tW := p.Vertices[i].NdsTexture.Width
				tH := p.Vertices[i].NdsTexture.Height

				p.Vertices[i+2].CalcTextureVector(tW, tH)
				p.Vertices[i+1].CalcTextureVector(tW, tH)
				p.Vertices[i+0].CalcTextureVector(tW, tH)
			}

			tri := rast.NewTriangle(
				*p.Vertices[i+2],
				*p.Vertices[i+1],
				*p.Vertices[i+0],
			)

			r.Context.DrawTriangle(tri)
		}

	case PRIM_SEP_QUAD:

		if invalidCnt := len(p.Vertices)%4 != 0; invalidCnt {
			fmt.Printf("Separate Quad Polygon has invalid vert count.\n")
			p.Vertices = p.Vertices[:len(p.Vertices)&^3]
		}

		for i := 0; i < len(p.Vertices); i += 4 {

			r.Context.Texture = p.Vertices[i].NdsTexture
			if p.Vertices[i].NdsTexture != nil {
				tW := p.Vertices[i].NdsTexture.Width
				tH := p.Vertices[i].NdsTexture.Height

				p.Vertices[i+3].CalcTextureVector(tW, tH)
				p.Vertices[i+2].CalcTextureVector(tW, tH)
				p.Vertices[i+1].CalcTextureVector(tW, tH)
				p.Vertices[i+0].CalcTextureVector(tW, tH)
			}

			quad := rast.NewQuad(
				*p.Vertices[i+3],
				*p.Vertices[i+2],
				*p.Vertices[i+1],
				*p.Vertices[i+0],
			)

			r.Context.DrawQuad(quad)
		}

	case PRIM_TRI_STRIP:

		for i := 2; i < len(p.Vertices); i++ {

			r.Context.Texture = p.Vertices[i].NdsTexture
			if p.Vertices[i].NdsTexture != nil {
				tW := p.Vertices[i].NdsTexture.Width
				tH := p.Vertices[i].NdsTexture.Height

				p.Vertices[i-2].CalcTextureVector(tW, tH)
				p.Vertices[i-1].CalcTextureVector(tW, tH)
				p.Vertices[i-0].CalcTextureVector(tW, tH)
			}

			if clockwise := i&1 == 1; clockwise {
				tri := rast.NewTriangle(
					*p.Vertices[i-2],
					*p.Vertices[i-1],
					*p.Vertices[i-0],
				)

				r.Context.DrawTriangle(tri)
				continue
			}

			tri := rast.NewTriangle(
				*p.Vertices[i-0],
				*p.Vertices[i-1],
				*p.Vertices[i-2],
			)

			r.Context.DrawTriangle(tri)
		}

	case PRIM_QUAD_STRIP:

		for i := 2; i+1 < len(p.Vertices); i += 2 {

			r.Context.Texture = p.Vertices[i].NdsTexture
			if p.Vertices[i].NdsTexture != nil {
				tW := p.Vertices[i].NdsTexture.Width
				tH := p.Vertices[i].NdsTexture.Height

				p.Vertices[i-2].CalcTextureVector(tW, tH)
				p.Vertices[i-1].CalcTextureVector(tW, tH)
				p.Vertices[i+1].CalcTextureVector(tW, tH)
				p.Vertices[i+0].CalcTextureVector(tW, tH)
			}

			quad := rast.NewQuad(
				*p.Vertices[i+0],
				*p.Vertices[i+1],
				*p.Vertices[i-1],
				*p.Vertices[i-2],
			)

			r.Context.DrawQuad(quad)
		}
	}
}
