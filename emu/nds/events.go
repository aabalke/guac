package nds

import (
	"github.com/aabalke/guac/config"
	"github.com/aabalke/guac/emu/nds/gpu"
	"github.com/aabalke/guac/emu/nds/mem/dma"
	"github.com/aabalke/guac/emu/scheduler"
)

type RegisteredEvents struct {
	Hblank      scheduler.EventIdx
	ScanlineEnd scheduler.EventIdx
	AudioSample scheduler.EventIdx
}

func (nds *Nds) registerEvents() {
	nds.RegisteredEvents = RegisteredEvents{
		Hblank:      nds.Scheduler.Register(nds.HblankEvent, 1),
		ScanlineEnd: nds.Scheduler.Register(nds.ScanlineEndEvent, 1),
		AudioSample: nds.Scheduler.Register(nds.AudioSampleEvent, 1),
	}
}

func (nds *Nds) AudioSampleEvent(late int64, arg any) {
	nds.mem.Snd.SoundClock()
	nds.Scheduler.Schedule(nds.RegisteredEvents.AudioSample, nds.CyclesPerSndGen-late, nil)
}

func (nds *Nds) HblankEvent(late int64, arg any) {
	d7 := &nds.mem.Dispstat7
	d9 := &nds.mem.Dispstat9

	d7.H = true
	d9.H = true
	if d7.HIrq {
		nds.irq7.SetIRQ(1)
	}
	if d9.HIrq {
		nds.irq9.SetIRQ(1)
	}

	if vcount := nds.mem.Vcount; vcount < SCREEN_HEIGHT {
		nds.ppu.Graphics(vcount)
		nds.dma9.Raise(dma.ARM9_DMA_MODE_HBL, late)
	}
}

func (nds *Nds) ScanlineEndEvent(late int64, arg any) {
	d7 := &nds.mem.Dispstat7
	d9 := &nds.mem.Dispstat9
	vcount := &nds.mem.Vcount

	if *vcount >= 2 && *vcount < 194 {
		nds.dma9.Raise(dma.ARM9_DMA_MODE_HDR, late)
	}

	d7.H = false
	d9.H = false

	*vcount++
	if *vcount >= 263 {
		*vcount = 0
	}

	switch *vcount {
	case 0:

		if capture := &nds.ppu.Capture; capture.Enabled {
			capture.StartCapture()
		}
		nds.ppu.EngineA.Backgrounds[2].BgAffineReset()
		nds.ppu.EngineA.Backgrounds[3].BgAffineReset()
		nds.ppu.EngineB.Backgrounds[2].BgAffineReset()
		nds.ppu.EngineB.Backgrounds[3].BgAffineReset()

		if nds.ppu.Gpu.GeoEngine.Disp3dCnt&gpu.DISP_REARBITMAP != 0 {
			nds.ppu.Gpu.RearPlane.Cache()
		}
	case SCREEN_HEIGHT:
		// do irqs occur SCREEN_HEIGHT or SCREEN_HEIGHT + 1???
		if d7.VIrq {
			nds.irq7.SetIRQ(0)
		}
		if d9.VIrq {
			nds.irq9.SetIRQ(0)
		}
		if capture := &nds.ppu.Capture; capture.ActiveCapture {
			capture.EndCapture()
		}

		d7.V = true
		d9.V = true
		nds.dma7.Raise(dma.DMA_MODE_VBL, late)
		nds.dma9.Raise(dma.DMA_MODE_VBL, late)

		if nds.ppu.Gpu.Buffers.PendingSwap {
			// do not place this pending check inside Is3D check
			// spirit tracks will not boot otherwise
			nds.ppu.Gpu.Buffers.Swap()
		}
		if nds.ppu.EngineA.Dispcnt.Is3D {
			nds.ppu.Gpu.Render.UpdateRender()
		}

		if !config.Conf.General.Headless {
			t, b := nds.GetScreens()
			nds.Screen.Mu.Lock()
			if nds.Screen.ghostOpts != nil && nds.Stats.Frame()&1 != 0 {
				nds.Screen.TopGhost.WritePixels(*t)
				nds.Screen.BottomGhost.WritePixels(*b)
			} else {
				nds.Screen.Top.WritePixels(*t)
				nds.Screen.Bottom.WritePixels(*b)
			}
			nds.Screen.Mu.Unlock()
		}

	case NUM_SCANLINES:
		d7.V = false
		d9.V = false
	}

	match := d7.LYC == *vcount
	d7.VC = match
	if d7.VCIrq && match {
		nds.irq7.SetIRQ(2)
	}

	match = d9.LYC == *vcount
	d9.VC = match
	if d9.VCIrq && match {
		nds.irq9.SetIRQ(2)
	}

	nds.Scheduler.Schedule(nds.RegisteredEvents.ScanlineEnd, CYCLES_SCANLINE-late, nil)
	nds.Scheduler.Schedule(nds.RegisteredEvents.Hblank, CYCLES_HDRAW-late, nil)
}
