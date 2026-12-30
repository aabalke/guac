package spi

const (
	REG_POWERMG = 0
	REG_BATTERY = 1
	REG_MICCTRL = 2
	REG_MICGAIN = 3
	REG_BACKLIT = 4
)

type Pmd struct {
	R    [8]uint8
	pos  int
	cmd  uint8
	data uint8
}

func NewPmd() *Pmd {
	return &Pmd{
		R: [8]uint8{
			REG_POWERMG: 0xD,
			REG_MICGAIN: 0x1,
		},
	}
}

func (p *Pmd) Transfer(v uint8) uint8 {
	defer func() { p.pos++ }()

	if p.pos == 0 {
		p.cmd = v
		return 0
	}

	if p.cmd&0x7F >= uint8(len(p.R)) {
		return p.data
	}

	if write := p.cmd&0x80 == 0; write {
		switch p.cmd & 0x7F {
		case REG_POWERMG:
			p.R[REG_POWERMG] = v
		case REG_MICCTRL:
			p.R[REG_MICCTRL] = v & 1
		case REG_MICGAIN:
			p.R[REG_MICGAIN] = v & 3
		case REG_BACKLIT:
			p.R[REG_BACKLIT] = 0x40 | (v & 0xF)
		}

		return p.data
	}

	p.data = p.R[p.cmd&0x7F]
	return p.data
}

func (p *Pmd) Deselect() {
	p.data, p.pos = 0, 0
}
