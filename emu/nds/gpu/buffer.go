package gpu

import "github.com/aabalke/guac/emu/nds/gpu/rast"

const (
	MAX_VERT = 6144 //* 3
	MAX_POLY = 2048 //* 3
)

type Buffers struct {
	bufGeo      *Buffer
	bufRen      *Buffer
	PendingSwap bool
}

type Buffer struct {
	Polys        [MAX_POLY]Polygon
	Verts        [MAX_VERT]rast.Vertex
	PolyCnt      int
	VertCnt      int
	DepthBufferW bool
	ManualSort   bool
}

func NewBuffers() *Buffers {
	return &Buffers{
		bufGeo: &Buffer{},
		bufRen: &Buffer{},
	}
}

func (b *Buffers) Swap() {
	tmp := b.bufGeo
	b.bufGeo = b.bufRen
	b.bufRen = tmp
	b.bufGeo.PolyCnt = 0
	b.bufGeo.VertCnt = 0
	b.PendingSwap = false
}
