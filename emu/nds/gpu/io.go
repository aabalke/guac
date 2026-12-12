package gpu

import (
	"fmt"

	"github.com/aabalke/guac/emu/nds/gpu/rast"
	"github.com/aabalke/guac/utils"
)

func (g *Gpu) Read8(addr uint32) uint8 {
	switch addr {
	case 0x600, 0x601, 0x602, 0x603:
		return uint8(g.gxstat() >> ((addr & 3) * 8))
	}
	panic(fmt.Sprintf("Unknown GX Read8 ADDR %08X\n", 0x400_0000|addr))
}

func (g *Gpu) Read16(addr uint32) uint16 {
	switch addr {
	case 0x60:
		return uint16(g.GeoEngine.Disp3dCnt.v >> (((addr & 2) >> 1) * 16))
	case 0x320:
		return 46 // rd line count
	case 0x600, 0x602:
		return uint16(g.gxstat() >> (((addr & 2) >> 1) * 16))
	case 0x604:
		return uint16(g.GeoEngine.Buffers.bufGeo.PolyCnt)
	case 0x606:
		return uint16(g.GeoEngine.Buffers.bufGeo.VertCnt)
	case 0x630, 0x632, 0x634:
		addr -= 0x630
		return g.GeoEngine.VecTestData[addr/2]
	}
	panic(fmt.Sprintf("Unknown GX Read16 ADDR %08X\n", 0x400_0000|addr))
}

func (g *Gpu) Read32(addr uint32) uint32 {
	switch {
	case addr == 0x60:
	case addr == 0x600:
		return g.gxstat()

	case addr >= 0x620 && addr < 0x630:
		addr -= 0x620
		return g.GeoEngine.PosTestData[addr/4]

	case addr >= 0x640 && addr < 0x680:
		arr := rast.AsArray(&g.GeoEngine.ClipMatrix)
		return utils.FromFloat32(arr[(addr-0x640)/4], 12)

	case addr >= 0x680 && addr < 0x6A4:

		mtx := &g.GeoEngine.Stacks[2].Curr

		switch addr {
		case 0x680:
			return utils.FromFloat32(mtx.X00, 12)
		case 0x684:
			return utils.FromFloat32(mtx.X01, 12)
		case 0x688:
			return utils.FromFloat32(mtx.X02, 12)
		case 0x68C:
			return utils.FromFloat32(mtx.X10, 12)
		case 0x690:
			return utils.FromFloat32(mtx.X11, 12)
		case 0x694:
			return utils.FromFloat32(mtx.X12, 12)
		case 0x698:
			return utils.FromFloat32(mtx.X20, 12)
		case 0x69C:
			return utils.FromFloat32(mtx.X21, 12)
		case 0x6A0:
			return utils.FromFloat32(mtx.X22, 12)
		}
	}
	panic(fmt.Sprintf("Unknown GX Read32 ADDR %08X\n", 0x400_0000|addr))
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

		r := &g.RearPlane

		if bitIdx := uint8(1 << (addr - 0x350)); v != 0 {
			r.Enabled = r.Enabled | bitIdx
		} else {
			r.Enabled = (r.Enabled &^ bitIdx)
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
			r.Id = uint32(v & 0x3F)
		case 0x354:
			r.ClearDepth = (r.ClearDepth &^ 0x00FF) | uint32(v)
		case 0x355:
			r.ClearDepth = (r.ClearDepth &^ 0xFF00) | (uint32(v&0x7F) << 8)
		case 0x356:
			r.OffsetX = uint32(v)
		case 0x357:
			r.OffsetY = uint32(v)
		}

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

	case addr == 0x601:
		if errAck := v&0x80 != 0; errAck {
			g.GeoEngine.StackOverflow = false
			g.GeoEngine.psp = 0
			g.GeoEngine.tsp = 0
		}
	case addr == 0x603:
		g.GeoEngine.FifoIrq = v >> 6
		g.GeoEngine.doIrq()
	case addr == 0x610:
		g.Disp1Dot.param = (g.Disp1Dot.param & 0xFF00) | uint16(v)
		g.Disp1Dot.V = float64(g.Disp1Dot.param) / 8

	case addr == 0x611:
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
		d.RearPlaneBitmapEnabled = v&(1<<14) != 0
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
