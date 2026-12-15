package gpu

import (
	"fmt"

	"github.com/aabalke/guac/common/debug"
	"github.com/aabalke/guac/emu/nds/gpu/rast"
)

const (
	SIZE_FIFO  = 256
	SIZE_PIPE  = 4
	SIZE_FLOOD = 64
)

var PARAM_LENGTH = [256]int{
	/* 0x00 */ 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0,
	/* 0x10 */ 1, 0, 1, 1, 1, 0, 16, 12, 16, 12, 9, 3, 3, 0, 0, 0,
	/* 0x20 */ 1, 1, 1, 2, 1, 1, 1, 1, 1, 1, 1, 1, 0, 0, 0, 0,
	/* 0x30 */ 1, 1, 1, 1, 32, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0,
	/* 0x40 */ 1, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0,
	/* 0x50 */ 1, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0,
	/* 0x60 */ 1, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0,
	/* 0x70 */ 3, 2, 1,
}

type GeoEngine struct {
	doDmas            func()
	gxIrq             func(bool)
	Buffers           *Buffers
	Fifo, Pipe, Flood *Queue
	Viewport          struct{ X1, Y1, X2, Y2 uint8 }
	Disp3dCnt         uint16

	Lights [4]struct {
		Vector rast.Vector
		Color  rast.Color
	}
	Color          rast.Color
	Diffuse        rast.Color
	Ambient        rast.Color
	Specular       rast.Color
	Emission       rast.Color
	SpecularTbl    [32 * 8]float32
	UseSpecularTbl bool
	ActivePoly     Polygon
	Texture        Texture

	pendingPolyAttr    uint32
	lastVertexPosition rast.VectorW

	pendingCmdsCnt  int
	pendingParamCnt int
	packedCmds      uint32

	params   [32]uint32
	paramCnt int

	UpdateClipMtx bool
	ClipMatrix    rast.Matrix
	WorldMatrix   rast.Matrix // for export

	PosTestData [4]uint32
	VecTestData [3]uint16
	ToonTbl     [32]rast.Color
	Fog         Fog
	Edge        struct {
		V     [8]uint16
		Color [8]rast.Color
	}

	TextureCache TextureCache
	Vram         *Vram

	// GxStat
	PushPopCnt    int
	TestCnt       int
	StackOverflow bool
	TestInView    bool
	FifoIrq       uint8

	// mtx stacks
	Stacks        [4]MtxStack
	Mode          uint32
	psp, csp, tsp int // ptrs

	Stalled bool
	Busy    bool

	Timestamp int64
	After     int64
}

type Texture struct {
	Sv, Tv             float32
	S, T               float32
	VramOffset         uint32
	SizeS, SizeT       uint32
	Format             uint32
	TransformationMode uint32
	PaletteBaseAddr    uint32
	PitchShift         uint32
	RepeatS, RepeatT   bool
	FlipS, FlipT       bool
	TransparentZero    bool
}

type MtxStack struct {
	Curr rast.Matrix
	Mtxs []rast.Matrix
}

type FifoEntry struct {
	Cmd, Param uint32
}

func NewGeoEngine(buffers *Buffers, vram *Vram, gxIrq func(bool), doDmas func()) *GeoEngine {
	g := &GeoEngine{
		Vram:         vram,
		gxIrq:        gxIrq,
		doDmas:       doDmas,
		Buffers:      buffers,
		TextureCache: make(map[key]*[]rast.Color, 0),
		Fifo:         NewQueue(SIZE_FIFO),
		Pipe:         NewQueue(SIZE_PIPE),
		Flood:        NewQueue(SIZE_FLOOD),
	}

	g.Stacks[0].Mtxs = make([]rast.Matrix, 1)
	g.Stacks[1].Mtxs = make([]rast.Matrix, 32)
	g.Stacks[2].Mtxs = make([]rast.Matrix, 32)
	g.Stacks[3].Mtxs = make([]rast.Matrix, 1)

	for i := range len(g.Edge.Color) {
		g.Edge.Color[i] = rast.Color{A: 1}
	}

	return g
}

func (g *GeoEngine) Step(target int64) {
	cycles := target - g.Timestamp
	g.Timestamp = target

	if g.Buffers.PendingSwap {
		return
	}

	if !g.Busy && g.Pipe.IsEmpty() {
		return
	}

	g.After -= cycles
	if g.After <= 0 {
		for g.After <= 0 && !g.Pipe.IsEmpty() {
			g.PushPopCnt = max(g.PushPopCnt, 0)
			g.TestCnt = max(g.TestCnt, 0)
			g.RunCommand()
		}
	}

	g.PushPopCnt = max(g.PushPopCnt, 0)
	g.TestCnt = max(g.TestCnt, 0)

	if g.After <= 0 && g.Pipe.IsEmpty() {
		g.Busy = false
		g.After = 0
	}
}

func (g *GeoEngine) WriteGX(v FifoEntry) {
	//fmt.Printf("Write Gx Cmd %02X %08X\n", v.Cmd, v.Param)

	if g.Fifo.IsEmpty() && !g.Pipe.IsFull() {
		g.Pipe.Enqueue(v)
	} else {
		if g.Fifo.IsFull() {
			panic("stalled")
			g.Stalled = true
			g.Flood.Enqueue(v)
			return
		}
		g.Fifo.Enqueue(v)
	}

	//fmt.Printf("%08X W %02X %d %d\n", g.Timestamp, v.Cmd, g.Pipe.Length(), g.Fifo.Length())

	g.Busy = true

	switch v.Cmd {
	case 0x11, 0x12:
		g.PushPopCnt++
	case 0x70, 0x71, 0x72:
		g.TestCnt++
	}
}

func (g *GeoEngine) ReadGX() FifoEntry {
	v := g.Pipe.Dequeue()

	if g.Pipe.Length() <= (SIZE_PIPE / 2) {

		for range SIZE_PIPE / 2 {
			if !g.Fifo.IsEmpty() {
				g.Pipe.Enqueue(g.Fifo.Dequeue())
			}
		}

		if !g.Flood.IsEmpty() {

			//panic("reading flood")

			for !g.Flood.IsEmpty() {

				if g.Fifo.IsFull() {
					break
				}

				g.Fifo.Enqueue(g.Flood.Dequeue())
			}

			if g.Flood.IsEmpty() {
				g.Stalled = false
			}
		}

		if g.Fifo.Length() < (SIZE_FIFO / 2) {
			g.doDmas()
		}

		g.doIrq()
	}

	//fmt.Printf("%08X R %02X %d %d\n", g.Timestamp, v.Cmd, g.Pipe.Length(), g.Fifo.Length())

	return v
}

func (g *GeoEngine) WriteFifo(v uint32) {
	if packedParams := g.pendingCmdsCnt != 0; packedParams {
		cmd := g.packedCmds & 0xFF

		g.WriteGX(FifoEntry{cmd, v})

		g.pendingParamCnt--
		if doNextPackedCmd := g.pendingParamCnt == 0; doNextPackedCmd {
			g.packedCmds >>= 8
			g.pendingCmdsCnt--

			if nop := g.packedCmds == 0; nop {
				g.pendingCmdsCnt = 0
			}

			g.unpack()
		}

		return
	}

	// new set of packed commands
	g.pendingCmdsCnt = 4
	g.packedCmds = v
	g.pendingParamCnt = 0

	g.unpack()
}

func (g *GeoEngine) unpack() {
	for g.pendingCmdsCnt > 0 {
		cmd := g.packedCmds & 0xFF
		g.pendingParamCnt = PARAM_LENGTH[cmd]

		if g.pendingParamCnt > 0 {
			return
		}

		g.WriteGX(FifoEntry{Cmd: cmd})
		g.packedCmds >>= 8
		g.pendingCmdsCnt--
		if g.packedCmds == 0 {
			g.pendingCmdsCnt = 0
		}
	}
}

func (g *GeoEngine) RunCommand() {
	g.Execute(g.ReadGX())
}

func (g *GeoEngine) Execute(v FifoEntry) {
	g.params[g.paramCnt] = v.Param
	g.paramCnt++

	if g.paramCnt < PARAM_LENGTH[v.Cmd] {
		g.tick(1)
		return
	}

	//fmt.Printf("Executing %02X PIPE %08X FIFO %08X\n\n", v.Cmd, g.Pipe.buf[:g.Pipe.Length()], g.Fifo.buf[:g.Fifo.Length()])

	if commands[v.Cmd] == nil {
		panic(fmt.Sprintf("UNKNOWN CMD GX %02X Sch %16X\n", v.Cmd, debug.Vi64[0]))
	}

	commands[v.Cmd](g, g.params[:g.paramCnt])

	g.paramCnt = 0

	if g.UpdateClipMtx {
		// position is world space transform
		// perspective is perspecitve space transform

		pos := g.Stacks[1].Curr
		per := g.Stacks[0].Curr

		g.ClipMatrix = pos.Mul(per)
		g.WorldMatrix = pos
		g.UpdateClipMtx = false
	}
}

func (g *GeoEngine) tick(cycles int64) {
	g.After += cycles
}

func (g *GeoEngine) doIrq() {
	switch g.FifoIrq {
	case 1:
		g.gxIrq(g.Fifo.Length() < (SIZE_FIFO / 2))
	case 2:
		g.gxIrq(g.Fifo.IsEmpty())
	default:
		g.gxIrq(false)
	}
}

//go:inline
func frustumPlaneTest(verts []rast.VectorW) bool {
	for plane := range 6 {
		allOutside := true

		for _, v := range verts {
			if insidePlane(v, plane) {
				allOutside = false
				break
			}
		}

		if allOutside {
			return false
		}
	}

	return true
}

//go:inline
func insidePlane(v rast.VectorW, plane int) bool {
	switch plane {
	case 0:
		return v.X >= -v.W // left
	case 1:
		return v.X <= v.W // right
	case 2:
		return v.Y >= -v.W // bottom
	case 3:
		return v.Y <= v.W // top
	case 4:
		return v.Z >= -v.W // near
	case 5:
		return v.Z <= v.W // far
	default:
		return false
	}
}

//go:inline
func Write15BitColor(v uint32) rast.Color {
	return rast.Color{
		R: float32(v&0x1F) / 0x1F,
		G: float32((v>>5)&0x1F) / 0x1F,
		B: float32((v>>10)&0x1F) / 0x1F,
		A: 1,
	}
}

//go:inline
func Convert15BitByte(c rast.Color, v, byte uint8) rast.Color {
	// 1111_1111|1111_1111
	// abbb bbgg|gggr rrrr

	if byte != 0 {
		g := float32((uint8(c.G*0x1F)&7)|(v&3)<<3) / 0x1F
		b := float32((v>>2)&0x1F) / 0x1F
		return rast.Color{R: c.R, G: g, B: b, A: c.A}
	} else {
		r := float32(v&0x1F) / 0x1F
		g := float32((uint8(c.G*0x1F)&^7)|(v>>5)) / 0x1F
		return rast.Color{R: r, G: g, B: c.B, A: c.A}
	}
}
