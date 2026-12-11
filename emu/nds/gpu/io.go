package gpu

import (
	"fmt"

	"github.com/aabalke/guac/emu/nds/gpu/rast"
	"github.com/aabalke/guac/utils"
)

func (g *Gpu) Read(addr uint32) uint8 {
	//fmt.Printf("ADDR %04X\n", addr)

	switch {
	case addr >= 0x330 && addr < 0x340:
		return uint8(g.GeoEngine.Edge.V[(addr-0x330)/2] >> (addr & 1))
	case addr >= 0x358 && addr < 0x380:
		f := &g.GeoEngine.Fog

		if addr >= 0x360 && addr < 0x380 {
			return f.Density[addr-0x360]
		}

		switch addr {
		case 0x35A:
			return uint8(f.Color.A * 0x1F)

		case 0x35C, 0x35D:
			return uint8(f.Offset >> ((addr & 1) * 8))
		}

		return 0

	case addr >= 0x620 && addr < 0x630:
		addr -= 0x620

		return uint8(g.GeoEngine.PosTestData[addr/4] >> ((addr & 3) * 8))
	case addr >= 0x630 && addr < 0x640:
		addr -= 0x630
		return uint8(g.GeoEngine.VecTestData[addr/2] >> ((addr & 1) * 8))
	case addr >= 0x640 && addr < 0x680:
		arr := rast.AsArray(&g.GeoEngine.ClipMatrix)
		return uint8(utils.FromFloat32(arr[(addr-0x640)/4], 12) >> (addr & 3))
	case addr >= 0x680 && addr < 0x6A4:
		mtx := &g.GeoEngine.Stacks[2].Curr
		switch addr &^ 3 {
		case 0x680:
			return uint8(utils.FromFloat32(mtx.X00, 12) >> (addr & 3))
		case 0x684:
			return uint8(utils.FromFloat32(mtx.X01, 12) >> (addr & 3))
		case 0x688:
			return uint8(utils.FromFloat32(mtx.X02, 12) >> (addr & 3))
		case 0x68C:
			return uint8(utils.FromFloat32(mtx.X10, 12) >> (addr & 3))
		case 0x690:
			return uint8(utils.FromFloat32(mtx.X11, 12) >> (addr & 3))
		case 0x694:
			return uint8(utils.FromFloat32(mtx.X12, 12) >> (addr & 3))
		case 0x698:
			return uint8(utils.FromFloat32(mtx.X20, 12) >> (addr & 3))
		case 0x69C:
			return uint8(utils.FromFloat32(mtx.X21, 12) >> (addr & 3))
		case 0x6A0:
			return uint8(utils.FromFloat32(mtx.X22, 12) >> (addr & 3))
		default:
			panic(fmt.Sprintf("VEC MTX READ FROM NON VEC MTX ADDR %08X", addr))
		}
	}

	switch addr {
	case 0x60, 0x61:
		v := uint8(g.GeoEngine.Disp3dCnt.v >> ((addr & 1) * 8))

		//if addr == 0x60 {
		//	fmt.Printf("%04X\n", g.GeoEngine.Disp3dCnt.v)
		//}

		return v
	case 0x62, 0x63:
		return 0

	case 0x320:
		return 46 // rd lines count

	case 0x600, 0x601, 0x602, 0x603:
		return uint8(g.gxstat() >> ((addr & 3) * 8))

	case 0x604, 0x605:
		return uint8(g.GeoEngine.Buffers.bufGeo.PolyCnt >> ((addr & 1) * 8))

	case 0x606, 0x607:
		return uint8(g.GeoEngine.Buffers.bufGeo.VertCnt >> ((addr & 1) * 8))
	}

	return 0
}

func (g *Gpu) Write(addr uint32, v uint8) {
	switch {
	case addr >= 0x330 && addr < 0x340:

		e := &g.GeoEngine.Edge

		addr -= 0x330

		i := addr / 2

		e.Color[i] = Convert15BitByte(e.Color[i], v, uint8(addr&1))

		if hi := addr&1 != 0; hi {
			e.V[i] = (e.V[i] & 0x00FF) | (uint16(v) << 8)
		} else {
			e.V[i] = (e.V[i] & 0xFF00) | uint16(v)
		}

		return
	case addr >= 0x350 && addr < 0x358:
		g.RearPlane.Write(addr, v)
		return
	case addr >= 0x358 && addr < 0x380:
		f := &g.GeoEngine.Fog

		if addr >= 0x360 && addr < 0x380 {
			f.Density[addr-0x360] = v & 0x7F
			return
		}

		switch addr {
		case 0x358, 0x359:
			f.Color = Convert15BitByte(f.Color, v, uint8(addr&1))
		case 0x35A:
			f.Color.A = float32(v&0x1F) / 0x1F

		case 0x35C:
			f.Offset &^= 0xFF
			f.Offset |= uint16(v)
			f.UpdateBoundaries()

		case 0x35D:
			v &= 0x7F
			f.Offset &^= 0xFF << 8
			f.Offset |= uint16(v) << 8
			f.UpdateBoundaries()
		}
		return
	case addr >= 0x380 && addr < 0x3C0:
		t := &g.GeoEngine.ToonTbl
		addr -= 0x380
		idx := addr / 2
		t[idx] = Convert15BitByte(t[idx], v, uint8(addr&1))
	}

	switch addr {
	case 0x60, 0x61:
		panic("write to disp3dcnt should be done in write16/32")

	case 0x62, 0x63:
		return

	case 0x601:
		if errAck := v&0x80 != 0; errAck {
			g.GeoEngine.StackOverflow = false
		}
	case 0x603:
		g.GeoEngine.FifoIrq = v >> 6
		g.GeoEngine.doIrq()

	case 0x610:
		g.Disp1Dot.param = (g.Disp1Dot.param & 0xFF00) | uint16(v)
		g.Disp1Dot.V = float64(g.Disp1Dot.param) / 8

	case 0x611:
		g.Disp1Dot.param = (g.Disp1Dot.param & 0xFF) | (uint16(v&0x7F) << 8)
		g.Disp1Dot.V = float64(g.Disp1Dot.param) / 8
	}
}

func (g *Gpu) Write16(addr uint32, v uint16) {
	if addr == 0x60 {
		d := &g.GeoEngine.Disp3dCnt
		d.v = (d.v & 0x3000) | (v & 0x4FFF)

		d.TextureMapping = v&(1<<0) != 0
		d.HighlightShading = v&(1<<1) != 0
		d.AlphaTesting = v&(1<<2) != 0
		g.Render.Context.AlphaBlending = v&(1<<3) != 0
		d.AntiAliasing = v&(1<<4) != 0
		g.Render.Context.EdgeEnabled = v&(1<<5) != 0

		g.GeoEngine.Fog.AlphaOnly = v&(1<<6) != 0
		g.GeoEngine.Fog.Enabled = v&(1<<7) != 0
		g.GeoEngine.Fog.Step = 0x400 >> ((v >> 8) & 0xF)
		g.GeoEngine.Fog.UpdateBoundaries()

		if v&(1<<12) != 0 {
			d.ColorRdlinesOverflow = false
			d.v &^= 1 << 12
		}

		if v&(1<<13) != 0 {
			d.v &^= 1 << 13
		}

		prevRear := d.RearPlaneBitmapEnabled
		d.RearPlaneBitmapEnabled = (v>>6)&1 != 0
		if d.RearPlaneBitmapEnabled && !prevRear {
			g.RearPlane.Cache()
		}

		return
	}
}

func (g *Gpu) gxstat() uint32 {
	v := uint32(0)

	if g.GeoEngine.TestCnt > 0 {
		v |= 1 << 0
	}

	if g.GeoEngine.TestInView {
		v |= 1 << 1
	}

	v |= uint32(g.GeoEngine.csp&0x1F) << 8
	v |= uint32(g.GeoEngine.psp&1) << 13

	if g.GeoEngine.PushPopCnt > 0 {
		v |= 1 << 14
	}

	if g.GeoEngine.StackOverflow {
		v |= 1 << 15
	}

	fifoLen := g.GeoEngine.Fifo.Length() & 0x1FF

	v |= uint32(fifoLen) << 16

	if underHalf := fifoLen < SIZE_FIFO/2; underHalf {
		v |= 1 << 25
	}

	if empty := fifoLen == 0; empty {
		v |= 1 << 26
	}

	if g.GeoEngine.Busy {
		v |= 1 << 27
	}

	v |= uint32(g.GeoEngine.FifoIrq) << 30

	//fmt.Printf("GXSTAT %08X\n", v)
	return v
}
