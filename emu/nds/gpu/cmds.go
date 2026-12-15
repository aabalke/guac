package gpu

import (
	"math"

	"github.com/aabalke/guac/emu/nds/gpu/rast"
	"github.com/aabalke/guac/utils"
)

var commands = [0x100]func(g *GeoEngine, params []uint32){
	0x00: NOP,
	0x10: MTX_MODE,
	0x11: MTX_PUSH,
	0x12: MTX_POP,
	0x13: MTX_STORE,
	0x14: MTX_RESTORE,
	0x15: MTX_IDENTITY,
	0x16: MTX_LOAD_4x4,
	0x17: MTX_LOAD_4x3,
	0x18: MTX_MULT_4x4,
	0x19: MTX_MULT_4x3,
	0x1A: MTX_MULT_3x3,
	0x1B: MTX_SCALE,
	0x1C: MTX_TRANS,
	0x20: COLOR,
	0x21: NORMAL,
	0x22: TEXCOORD,
	0x23: VTX_16,
	0x24: VTX_10,
	0x25: VTX_XY,
	0x26: VTX_XZ,
	0x27: VTX_YZ,
	0x28: VTX_DIFF,
	0x29: POLYGON_ATTR,
	0x2A: TEXIMAGE_PARAM,
	0x2B: PLTT_BASE,
	0x30: DIF_AMB,
	0x31: SPE_EMI,
	0x32: LIGHT_VECTOR,
	0x33: LIGHT_COLOR,
	0x34: SHININESS,
	0x40: BEGIN_VTXS,
	0x41: END_VTXS,
	0x50: SWAP_BUFFERS,
	0x60: VIEWPORT,
	0x70: BOX_TEST,
	0x71: POS_TEST,
	0x72: VEC_TEST,
}

func NOP(g *GeoEngine, params []uint32) {}

func MTX_MODE(g *GeoEngine, params []uint32) {
	defer g.tick(1)
	g.Mode = params[0] & 3
}

func MTX_PUSH(g *GeoEngine, _ []uint32) {
	defer g.tick(17)
	switch g.Mode {
	case 0:
		if g.psp > 0 {
			g.StackOverflow = true
		}

		g.Stacks[0].Mtxs[0] = g.Stacks[0].Curr
		g.psp = (g.psp + 1) & 1

	case 1, 2:
		if g.csp > 30 {
			g.StackOverflow = true
		}

		g.Stacks[1].Mtxs[g.csp&31] = g.Stacks[1].Curr
		g.Stacks[2].Mtxs[g.csp&31] = g.Stacks[2].Curr
		g.csp = (g.csp + 1) & 63

	case 3:
		if g.tsp > 0 {
			g.StackOverflow = true
		}

		g.Stacks[3].Mtxs[0] = g.Stacks[3].Curr
		g.tsp = (g.tsp + 1) & 1
	}

	g.PushPopCnt--
}

func MTX_POP(g *GeoEngine, params []uint32) {
	defer g.tick(36)
	switch g.Mode {
	case 0:
		if g.psp == 0 {
			g.StackOverflow = true
		}
		g.Stacks[0].Curr = g.Stacks[0].Mtxs[0]
		g.psp = (g.psp - 1) & 1

	case 1, 2:

		g.csp = int(uint8(int8(g.csp)-(int8(params[0]<<2)>>2)) & 63)
		if g.csp > 30 { // TODO: is this proper behavior?
			g.StackOverflow = true
		}

		g.Stacks[1].Curr = g.Stacks[1].Mtxs[g.csp&31]
		g.Stacks[2].Curr = g.Stacks[2].Mtxs[g.csp&31]

	default:
		if g.tsp == 0 {
			g.StackOverflow = true
		}
		g.Stacks[3].Curr = g.Stacks[3].Mtxs[0]
		g.tsp = (g.tsp - 1) & 1
	}

	g.UpdateClipMtx = g.Mode != 3
	g.PushPopCnt--
}

func MTX_STORE(g *GeoEngine, params []uint32) {
	defer g.tick(17)
	switch g.Mode {
	case 0:
		g.Stacks[0].Mtxs[0] = g.Stacks[0].Curr
	case 1, 2:

		idx := params[0] & 0x1F
		if idx > 30 {
			g.StackOverflow = true
		}
		g.Stacks[1].Mtxs[idx] = g.Stacks[1].Curr
		g.Stacks[2].Mtxs[idx] = g.Stacks[2].Curr

	case 3:
		g.Stacks[3].Mtxs[0] = g.Stacks[3].Curr
	}
}

func MTX_RESTORE(g *GeoEngine, params []uint32) {
	defer g.tick(36)
	switch g.Mode {
	case 0:
		g.Stacks[0].Curr = g.Stacks[0].Mtxs[0]

	case 1, 2:

		idx := params[0] & 0x1F
		if idx > 30 {
			g.StackOverflow = true
		}
		g.Stacks[1].Curr = g.Stacks[1].Mtxs[idx]
		g.Stacks[2].Curr = g.Stacks[2].Mtxs[idx]

	case 3:
		g.Stacks[3].Curr = g.Stacks[3].Mtxs[0]
	}

	g.UpdateClipMtx = g.Mode != 3
}

func MTX_IDENTITY(g *GeoEngine, _ []uint32) {
	defer g.tick(19)
	mode := g.Mode

	g.Stacks[mode].Curr = rast.Identity()
	if mode == 2 {
		g.Stacks[1].Curr = rast.Identity()
	}

	g.UpdateClipMtx = mode != 3
}

func MTX_LOAD_4x4(g *GeoEngine, params []uint32) {
	defer g.tick(34)
	mode := g.Mode
	m := rast.Matrix{}
	arr := rast.AsArray(&m)

	for i := range 16 {
		arr[i] = utils.ToFloat32(params[i], 32, 12)
	}

	g.Stacks[mode].Curr = m
	if mode == 2 {
		g.Stacks[1].Curr = m
	}

	g.UpdateClipMtx = mode != 3
}

func MTX_LOAD_4x3(g *GeoEngine, params []uint32) {
	defer g.tick(30)
	mode := g.Mode
	m := rast.Matrix{X33: 1}
	arr := rast.AsArray(&m)

	j := 0
	for i := range 16 {
		if notLastCol := i&3 != 3; notLastCol {
			arr[i] = utils.ToFloat32(params[j], 32, 12)
			j++
		}
	}

	g.Stacks[mode].Curr = m
	if mode == 2 {
		g.Stacks[1].Curr = m
	}

	g.UpdateClipMtx = mode != 3
}

func MTX_MULT_4x4(g *GeoEngine, params []uint32) {
	defer g.tick(35)
	mode := g.Mode
	m := rast.Matrix{}
	arr := rast.AsArray(&m)

	for i := range 16 {
		arr[i] = utils.ToFloat32(params[i], 32, 12)
	}

	g.Stacks[mode].Curr = m.Mul(g.Stacks[mode].Curr)
	if mode == 2 {
		g.Stacks[1].Curr = m.Mul(g.Stacks[1].Curr)
		defer g.tick(30)
	}

	g.UpdateClipMtx = mode != 3
}

func MTX_MULT_4x3(g *GeoEngine, params []uint32) {
	defer g.tick(31)
	mode := g.Mode
	m := rast.Matrix{X33: 1}
	arr := rast.AsArray(&m)

	j := 0
	for i := range 16 {
		if notLastCol := i&3 != 3; notLastCol {
			arr[i] = utils.ToFloat32(params[j], 32, 12)
			j++
		}
	}

	g.Stacks[mode].Curr = m.Mul(g.Stacks[mode].Curr)
	if mode == 2 {
		g.Stacks[1].Curr = m.Mul(g.Stacks[1].Curr)
		defer g.tick(30)
	}

	g.UpdateClipMtx = mode != 3
}

func MTX_MULT_3x3(g *GeoEngine, params []uint32) {
	defer g.tick(28)
	mode := g.Mode
	m := rast.Matrix{X33: 1}
	arr := rast.AsArray(&m)

	j := 0
	for i := range 12 {
		if notLastCol := i&3 != 3; notLastCol {
			arr[i] = utils.ToFloat32(params[j], 32, 12)
			j++
		}
	}

	g.Stacks[mode].Curr = m.Mul(g.Stacks[mode].Curr)
	if mode == 2 {
		g.Stacks[1].Curr = m.Mul(g.Stacks[1].Curr)
		defer g.tick(30)
	}

	g.UpdateClipMtx = mode != 3
}

func MTX_SCALE(g *GeoEngine, params []uint32) {
	defer g.tick(22)
	mode := g.Mode
	v := rast.Vector{
		X: utils.ToFloat32(params[0], 32, 12),
		Y: utils.ToFloat32(params[1], 32, 12),
		Z: utils.ToFloat32(params[2], 32, 12),
	}

	// no effect on vector matrix - keeps light vector length intact
	if mode == 2 {
		g.Stacks[1].Curr = g.Stacks[1].Curr.Scale(v)
	} else {
		g.Stacks[mode].Curr = g.Stacks[mode].Curr.Scale(v)
	}
	g.UpdateClipMtx = mode != 3
}

func MTX_TRANS(g *GeoEngine, params []uint32) {
	defer g.tick(22)
	mode := g.Mode
	v := rast.Vector{
		X: utils.ToFloat32(params[0], 32, 12),
		Y: utils.ToFloat32(params[1], 32, 12),
		Z: utils.ToFloat32(params[2], 32, 12),
	}

	g.Stacks[mode].Curr = g.Stacks[mode].Curr.Translate(v)
	if mode == 2 {
		g.Stacks[1].Curr = g.Stacks[1].Curr.Translate(v)
		defer g.tick(30)
	}

	g.UpdateClipMtx = mode != 3
}

func COLOR(g *GeoEngine, params []uint32) {
	defer g.tick(1)
	g.Color = Write15BitColor(params[0])
}

func NORMAL(g *GeoEngine, params []uint32) {
	defer g.tick(9)
	x := utils.ToFloat32(params[0], 10, 9)
	y := utils.ToFloat32(params[0]>>10, 10, 9)
	z := utils.ToFloat32(params[0]>>20, 10, 9)

	if tex := &g.Texture; tex.TransformationMode == 2 {

		// divide 16 fixes fixed point scaling (normal .9, mtx .12)

		vtx := rast.VectorW{
			X: x / 16,
			Y: y / 16,
			Z: z / 16,
		}

		tex.S = tex.Sv + vtx.Dot3(g.Stacks[3].Curr.Col(0))
		tex.T = tex.Tv + vtx.Dot3(g.Stacks[3].Curr.Col(1))
	}

	normal := g.Stacks[2].Curr.VecMul3x3(rast.Vector{
		X: x,
		Y: y,
		Z: z,
	})

	c := g.Emission

	for i, light := range g.Lights {

		if g.ActivePoly.Lights&(1<<i) == 0 {
			continue
		}

		defer g.tick(1)

		halfVector := rast.Vector{
			X: light.Vector.X / 2,
			Y: light.Vector.Y / 2,
			Z: (light.Vector.Z - 1) / 2,
		}

		diffuseLevel := max(0, -light.Vector.Dot(normal))
		diffuseLevelHalf := max(0, -halfVector.Dot(normal))
		specularLevel := float32(math.Pow(float64(diffuseLevelHalf), 2))

		if g.UseSpecularTbl {
			specularLevel = g.SpecularTbl[uint32(specularLevel)]
		}

		c.R += g.Specular.R * light.Color.R * specularLevel
		c.R += g.Diffuse.R * light.Color.R * diffuseLevel
		c.R += g.Ambient.R * light.Color.R

		c.G += g.Specular.G * light.Color.G * specularLevel
		c.G += g.Diffuse.G * light.Color.G * diffuseLevel
		c.G += g.Ambient.G * light.Color.G

		c.B += g.Specular.B * light.Color.B * specularLevel
		c.B += g.Diffuse.B * light.Color.B * diffuseLevel
		c.B += g.Ambient.B * light.Color.B
	}

	c.R = min(1, c.R)
	c.G = min(1, c.G)
	c.B = min(1, c.B)
	c.A = min(1, c.B)
	g.Color = c
}

func TEXCOORD(g *GeoEngine, params []uint32) {
	defer g.tick(1)
	tex := &g.Texture
	v := params[0]

	tex.Sv = utils.ToFloat32(v, 16, 4)
	tex.Tv = utils.ToFloat32(v>>16, 16, 4)

	if tex.TransformationMode != 1 {
		tex.S = tex.Sv
		tex.T = tex.Tv
		return
	}

	vtx := rast.VectorW{
		X: tex.Sv,
		Y: tex.Tv,
		Z: 1.0 / 16,
		W: 1.0 / 16,
	}
	tex.S = vtx.Dot(g.Stacks[3].Curr.Col(0))
	tex.T = vtx.Dot(g.Stacks[3].Curr.Col(1))
}

func VTX_16(g *GeoEngine, params []uint32) {
	defer g.tick(9)
	x := utils.ToFloat32(params[0], 16, 12)
	y := utils.ToFloat32(params[0]>>16, 16, 12)
	z := utils.ToFloat32(params[1], 16, 12)
	buildVertex(g, x, y, z)
}

func VTX_10(g *GeoEngine, params []uint32) {
	defer g.tick(8)
	x := utils.ToFloat32(params[0], 10, 6)
	y := utils.ToFloat32(params[0]>>10, 10, 6)
	z := utils.ToFloat32(params[0]>>20, 10, 6)
	buildVertex(g, x, y, z)
}

func VTX_XY(g *GeoEngine, params []uint32) {
	defer g.tick(8)
	x := utils.ToFloat32(params[0], 16, 12)
	y := utils.ToFloat32(params[0]>>16, 16, 12)
	z := g.lastVertexPosition.Z
	buildVertex(g, x, y, z)
}

func VTX_XZ(g *GeoEngine, params []uint32) {
	defer g.tick(8)
	x := utils.ToFloat32(params[0], 16, 12)
	y := g.lastVertexPosition.Y
	z := utils.ToFloat32(params[0]>>16, 16, 12)
	buildVertex(g, x, y, z)
}

func VTX_YZ(g *GeoEngine, params []uint32) {
	defer g.tick(8)
	x := g.lastVertexPosition.X
	y := utils.ToFloat32(params[0], 16, 12)
	z := utils.ToFloat32(params[0]>>16, 16, 12)
	buildVertex(g, x, y, z)
}

func VTX_DIFF(g *GeoEngine, params []uint32) {
	defer g.tick(8)
	x := (utils.ToFloat32(params[0], 10, 9) / 8) + g.lastVertexPosition.X
	y := (utils.ToFloat32(params[0]>>10, 10, 9) / 8) + g.lastVertexPosition.Y
	z := (utils.ToFloat32(params[0]>>20, 10, 9) / 8) + g.lastVertexPosition.Z
	buildVertex(g, x, y, z)
}

func POLYGON_ATTR(g *GeoEngine, params []uint32) {
	defer g.tick(1)
	g.pendingPolyAttr = params[0]
}

func TEXIMAGE_PARAM(g *GeoEngine, params []uint32) {
	defer g.tick(1)
	v := params[0]
	g.Texture.VramOffset = (v & 0xFFFF) * 8
	g.Texture.RepeatS = (v>>16)&1 != 0
	g.Texture.RepeatT = (v>>17)&1 != 0
	g.Texture.FlipS = (v>>18)&1 != 0
	g.Texture.FlipT = (v>>19)&1 != 0
	g.Texture.PitchShift = ((v >> 20) & 7) + 3
	g.Texture.SizeS = 8 << ((v >> 20) & 7)
	g.Texture.SizeT = 8 << ((v >> 23) & 7)
	g.Texture.Format = (v >> 26) & 7
	g.Texture.TransparentZero = (v>>29)&1 != 0
	g.Texture.TransformationMode = (v >> 30) & 3
}

func PLTT_BASE(g *GeoEngine, params []uint32) {
	defer g.tick(1)
	g.Texture.PaletteBaseAddr = (params[0] & 0x1FFF)
}

func DIF_AMB(g *GeoEngine, params []uint32) {
	defer g.tick(4)
	g.Diffuse = Write15BitColor(params[0])
	g.Ambient = Write15BitColor(params[0] >> 16)

	if setVertex := params[0]&0x8000 != 0; setVertex {
		g.Color = g.Diffuse
	}
}

func SPE_EMI(g *GeoEngine, params []uint32) {
	defer g.tick(4)
	g.Specular = Write15BitColor(params[0])
	g.Emission = Write15BitColor(params[0] >> 16)
	g.UseSpecularTbl = params[0]&0x8000 != 0
}

func LIGHT_VECTOR(g *GeoEngine, params []uint32) {
	defer g.tick(6)
	g.Lights[params[0]>>30].Vector = g.Stacks[2].Curr.VecMul3x3(rast.Vector{
		X: utils.ToFloat32(params[0], 10, 9),
		Y: utils.ToFloat32(params[0]>>10, 10, 9),
		Z: utils.ToFloat32(params[0]>>20, 10, 9),
	})
}

func LIGHT_COLOR(g *GeoEngine, params []uint32) {
	defer g.tick(1)
	g.Lights[params[0]>>30].Color = Write15BitColor(params[0])
}

func SHININESS(g *GeoEngine, params []uint32) {
	defer g.tick(32)
	var i uint32
	for _, v := range params {
		g.SpecularTbl[i+0] = float32(v&0xFF) / 0xFF
		g.SpecularTbl[i+1] = float32((v>>8)&0xFF) / 0xFF
		g.SpecularTbl[i+2] = float32((v>>16)&0xFF) / 0xFF
		g.SpecularTbl[i+3] = float32((v>>24)&0xFF) / 0xFF
		i += 4
	}
}

func BEGIN_VTXS(g *GeoEngine, params []uint32) {
	defer g.tick(1)
	if endPoly := len(g.ActivePoly.Vertices) != 0; endPoly {
		addPolygon(g)
	}

	v := g.pendingPolyAttr

	g.ActivePoly.v = v
	g.ActivePoly.Lights = uint8(v & 0xF)
	g.ActivePoly.Mode = uint8(v>>4) & 3
	g.ActivePoly.Cull = renderMethod[(v>>6)&3]
	g.ActivePoly.SetNewTranslucentDepth = (v>>11)&1 != 0
	g.ActivePoly.RenderFarPlanePolygons = (v>>12)&1 != 0
	g.ActivePoly.RenderBehind1Dot = (v>>13)&1 != 0
	g.ActivePoly.DrawEqualDepthPixels = (v>>14)&1 != 0
	g.ActivePoly.FogEnabled = (v>>15)&1 != 0
	g.ActivePoly.Alpha = float32((v>>16)&0x1F) / 0x1F // 0 is wireframe
	g.ActivePoly.AlphaV = (v >> 16) & 0x1F
	g.ActivePoly.Id = (v >> 24) & 0x3F
	g.ActivePoly.PrimitiveType = uint8(params[0] & 3)
}

func END_VTXS(g *GeoEngine, params []uint32) {
	defer g.tick(1)
	addPolygon(g)
}

func addPolygon(g *GeoEngine) {
	g.ActivePoly.Texture = g.Texture

	if g.ActivePoly.Cull != 0 {
		buf := g.Buffers.bufGeo
		buf.Polys[buf.PolyCnt] = g.ActivePoly
		buf.PolyCnt++

		if buf.PolyCnt >= MAX_POLY {
			buf.PolyCnt = 0
			g.Disp3dCnt |= 1 << 13
		}

	}
	g.ActivePoly.Vertices = []*rast.Vertex{}
}

func SWAP_BUFFERS(g *GeoEngine, params []uint32) {
	//defer g.tick(392)
	g.Buffers.bufGeo.ManualSort = params[0]&1 != 0
	g.Buffers.bufGeo.DepthBufferW = params[0]&(1<<1) != 0
	g.Buffers.PendingSwap = true
	g.After = 325
}

func VIEWPORT(g *GeoEngine, params []uint32) {
	defer g.tick(1)
	g.Viewport.X1 = uint8(params[0])
	g.Viewport.Y1 = uint8(params[0] >> 8)
	g.Viewport.X2 = uint8(params[0] >> 16)
	g.Viewport.Y2 = uint8(params[0] >> 24)
}

func BOX_TEST(g *GeoEngine, params []uint32) {
	defer g.tick(103)
	// returns true if any face is within view volume
	// cur do not have "return false if whole volume is located in box" may need
	var (
		x     = utils.ToFloat32(params[0], 16, 12)
		y     = utils.ToFloat32(params[0]>>16, 16, 12)
		z     = utils.ToFloat32(params[1], 16, 12)
		w     = x + utils.ToFloat32(params[1]>>16, 16, 12)
		h     = y + utils.ToFloat32(params[2], 16, 12)
		d     = z + utils.ToFloat32(params[2]>>16, 16, 12)
		verts = []rast.VectorW{
			g.ClipMatrix.MulVectorW(rast.VectorW{X: x, Y: y, Z: z, W: 1}),
			g.ClipMatrix.MulVectorW(rast.VectorW{X: x, Y: h, Z: z, W: 1}),
			g.ClipMatrix.MulVectorW(rast.VectorW{X: w, Y: y, Z: z, W: 1}),
			g.ClipMatrix.MulVectorW(rast.VectorW{X: w, Y: h, Z: z, W: 1}),
			g.ClipMatrix.MulVectorW(rast.VectorW{X: x, Y: y, Z: d, W: 1}),
			g.ClipMatrix.MulVectorW(rast.VectorW{X: x, Y: h, Z: d, W: 1}),
			g.ClipMatrix.MulVectorW(rast.VectorW{X: w, Y: y, Z: d, W: 1}),
			g.ClipMatrix.MulVectorW(rast.VectorW{X: w, Y: h, Z: d, W: 1}),
		}
	)

	g.TestInView = frustumPlaneTest(verts)
	g.TestCnt -= 3
}

func POS_TEST(g *GeoEngine, params []uint32) {
	defer g.tick(9)
	vw := g.ClipMatrix.MulVectorW(rast.VectorW{
		X: utils.ToFloat32(params[0], 16, 12),
		Y: utils.ToFloat32(params[0]>>16, 16, 12),
		Z: utils.ToFloat32(params[1], 16, 12),
		W: 1.0,
	})

	g.PosTestData = [4]uint32{
		utils.FromFloat32(vw.X, 12),
		utils.FromFloat32(vw.Y, 12),
		utils.FromFloat32(vw.Z, 12),
		utils.FromFloat32(vw.W, 12),
	}
	g.TestCnt -= 2
}

func VEC_TEST(g *GeoEngine, params []uint32) {
	defer g.tick(5)
	v := g.Stacks[2].Curr.VecMul3x3(rast.Vector{
		X: utils.ToFloat32(params[0], 10, 9),
		Y: utils.ToFloat32(params[0]>>10, 10, 9),
		Z: utils.ToFloat32(params[0]>>20, 10, 9),
	})
	g.VecTestData = [3]uint16{
		utils.FromFloat32To4_12(v.X),
		utils.FromFloat32To4_12(v.Y),
		utils.FromFloat32To4_12(v.Z),
	}
	g.TestCnt -= 1
}
