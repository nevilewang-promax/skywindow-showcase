package render

import (
	"image"
)

// Pure-Go ISO/IEC 18004 QR Code encoder (Byte mode, ECC Level M, Versions 1-4).

type qrSpec struct {
	version, size       int
	blocks, dataPerBlk  int
	ecPerBlk, alignPos  int
}

var qrSpecs = []qrSpec{
	{1, 21, 1, 16, 10, 0},
	{2, 25, 1, 28, 16, 18},
	{3, 29, 1, 44, 26, 22},
	{4, 33, 2, 32, 18, 26},
}

func gfMul(a, b byte) byte {
	var r byte
	for b > 0 {
		if b&1 != 0 {
			r ^= a
		}
		hi := a & 0x80
		a <<= 1
		if hi != 0 {
			a ^= 0x1d
		}
		b >>= 1
	}
	return r
}

func rsRemainder(data []byte, ecLen int) []byte {
	gen := make([]byte, ecLen+1)
	gen[0] = 1
	var root byte = 1
	for i := 0; i < ecLen; i++ {
		for j := i + 1; j > 0; j-- {
			gen[j] = gen[j-1] ^ gfMul(gen[j], root)
		}
		gen[0] = gfMul(gen[0], root)
		root = gfMul(root, 2)
	}
	rem := make([]byte, ecLen)
	for _, d := range data {
		factor := d ^ rem[0]
		copy(rem, rem[1:])
		rem[ecLen-1] = 0
		for i := 0; i < ecLen; i++ {
			rem[i] ^= gfMul(gen[ecLen-1-i], factor)
		}
	}
	return rem
}

type qrGrid struct {
	size int
	dark []bool
	res  []bool
}

func (g *qrGrid) at(x, y int) bool   { return g.dark[y*g.size+x] }
func (g *qrGrid) set(x, y int, v bool) { g.dark[y*g.size+x] = v }
func (g *qrGrid) mark(x, y int, v bool) {
	if x >= 0 && y >= 0 && x < g.size && y < g.size {
		g.dark[y*g.size+x] = v
		g.res[y*g.size+x] = true
	}
}

func (g *qrGrid) finder(ox, oy int) {
	for dy := -1; dy <= 7; dy++ {
		for dx := -1; dx <= 7; dx++ {
			dark := dx >= 0 && dx <= 6 && dy >= 0 && dy <= 6 &&
				(dx == 0 || dx == 6 || dy == 0 || dy == 6 || (dx >= 2 && dx <= 4 && dy >= 2 && dy <= 4))
			g.mark(ox+dx, oy+dy, dark)
		}
	}
}

func (g *qrGrid) alignment(cx, cy int) {
	for dy := -2; dy <= 2; dy++ {
		for dx := -2; dx <= 2; dx++ {
			dark := dx == -2 || dx == 2 || dy == -2 || dy == 2 || (dx == 0 && dy == 0)
			g.mark(cx+dx, cy+dy, dark)
		}
	}
}

func formatBits(mask int) int {
	// ECC Level M = 00
	data := mask & 7
	rem := data << 10
	for i := 14; i >= 10; i-- {
		if (rem>>i)&1 != 0 {
			rem ^= 0x537 << (i - 10)
		}
	}
	return ((data << 10) | rem) ^ 0x5412
}

func (g *qrGrid) drawFormat(mask int) {
	bits := formatBits(mask)
	bit := func(i int) bool { return (bits>>i)&1 != 0 }
	s := g.size
	for i := 0; i <= 5; i++ {
		g.mark(i, 8, bit(14-i))
	}
	g.mark(7, 8, bit(8))
	g.mark(8, 8, bit(7))
	g.mark(8, 7, bit(6))
	for i := 0; i <= 5; i++ {
		g.mark(8, 5-i, bit(5-i))
	}
	for i := 0; i <= 6; i++ {
		g.mark(8, s-1-i, bit(14-i))
	}
	for i := 0; i <= 7; i++ {
		g.mark(s-8+i, 8, bit(7-i))
	}
}

func qrMask(mask, x, y int) bool {
	switch mask {
	case 0:
		return (y+x)%2 == 0
	case 1:
		return y%2 == 0
	case 2:
		return x%3 == 0
	case 3:
		return (y+x)%3 == 0
	case 4:
		return (y/2+x/3)%2 == 0
	case 5:
		return (y*x)%2+(y*x)%3 == 0
	case 6:
		return ((y*x)%2+(y*x)%3)%2 == 0
	default:
		return ((y+x)%2+(y*x)%3)%2 == 0
	}
}

func (g *qrGrid) penalty() int {
	s, score, dark := g.size, 0, 0
	// Rule 1: adjacent modules in row/col with same color
	for y := 0; y < s; y++ {
		run, prev := 1, g.at(0, y)
		for x := 1; x < s; x++ {
			if g.at(x, y) == prev {
				run++
			} else {
				if run >= 5 {
					score += run - 2
				}
				run, prev = 1, g.at(x, y)
			}
		}
		if run >= 5 {
			score += run - 2
		}
	}
	for x := 0; x < s; x++ {
		run, prev := 1, g.at(x, 0)
		for y := 1; y < s; y++ {
			if g.at(x, y) == prev {
				run++
			} else {
				if run >= 5 {
					score += run - 2
				}
				run, prev = 1, g.at(x, y)
			}
		}
		if run >= 5 {
			score += run - 2
		}
	}
	// Rule 2: 2x2 blocks of same color
	for y := 0; y < s-1; y++ {
		for x := 0; x < s-1; x++ {
			v := g.at(x, y)
			if g.at(x+1, y) == v && g.at(x, y+1) == v && g.at(x+1, y+1) == v {
				score += 3
			}
		}
	}
	// Rule 4: dark ratio balance
	for _, v := range g.dark {
		if v {
			dark++
		}
	}
	diff := dark*200/(s*s) - 100
	if diff < 0 {
		diff = -diff
	}
	score += (diff / 10) * 10
	return score
}

func encodeQR(text string) *qrGrid {
	payload := []byte(text)
	var spec qrSpec
	for _, s := range qrSpecs {
		if len(payload)+2 <= s.blocks*s.dataPerBlk {
			spec = s
			break
		}
	}
	if spec.size == 0 {
		return nil
	}
	totalData := spec.blocks * spec.dataPerBlk
	var bits []byte
	push := func(val, n int) {
		for i := n - 1; i >= 0; i-- {
			bits = append(bits, byte((val>>i)&1))
		}
	}
	push(0b0100, 4)
	push(len(payload), 8)
	for _, b := range payload {
		push(int(b), 8)
	}
	for i := 0; i < 4 && len(bits) < totalData*8; i++ {
		bits = append(bits, 0)
	}
	for len(bits)%8 != 0 {
		bits = append(bits, 0)
	}
	data := make([]byte, len(bits)/8)
	for i := range data {
		var b byte
		for j := 0; j < 8; j++ {
			b = (b << 1) | bits[i*8+j]
		}
		data[i] = b
	}
	for i := 0; len(data) < totalData; i++ {
		if i%2 == 0 {
			data = append(data, 0xec)
		} else {
			data = append(data, 0x11)
		}
	}
	dataBlocks := make([][]byte, spec.blocks)
	ecBlocks := make([][]byte, spec.blocks)
	for b := 0; b < spec.blocks; b++ {
		blk := data[b*spec.dataPerBlk : (b+1)*spec.dataPerBlk]
		dataBlocks[b] = blk
		ecBlocks[b] = rsRemainder(blk, spec.ecPerBlk)
	}
	codewords := make([]byte, 0, totalData+spec.blocks*spec.ecPerBlk)
	for i := 0; i < spec.dataPerBlk; i++ {
		for b := 0; b < spec.blocks; b++ {
			codewords = append(codewords, dataBlocks[b][i])
		}
	}
	for i := 0; i < spec.ecPerBlk; i++ {
		for b := 0; b < spec.blocks; b++ {
			codewords = append(codewords, ecBlocks[b][i])
		}
	}

	base := &qrGrid{
		size: spec.size,
		dark: make([]bool, spec.size*spec.size),
		res:  make([]bool, spec.size*spec.size),
	}
	base.finder(0, 0)
	base.finder(spec.size-7, 0)
	base.finder(0, spec.size-7)
	if spec.alignPos > 0 {
		base.alignment(spec.alignPos, spec.alignPos)
	}
	for i := 8; i < spec.size-8; i++ {
		base.mark(i, 6, i%2 == 0)
		base.mark(6, i, i%2 == 0)
	}
	base.mark(8, spec.size-8, true)
	base.drawFormat(0) // reserve format cells

	bitIdx := 0
	up := true
	for x := spec.size - 1; x > 0; x -= 2 {
		if x == 6 {
			x--
		}
		for step := 0; step < spec.size; step++ {
			y := step
			if up {
				y = spec.size - 1 - step
			}
			for dx := 0; dx < 2; dx++ {
				cx := x - dx
				if base.res[y*spec.size+cx] {
					continue
				}
				var v bool
				if bitIdx < len(codewords)*8 {
					v = (codewords[bitIdx/8]>>(7-bitIdx%8))&1 != 0
					bitIdx++
				}
				base.set(cx, y, v)
			}
		}
		up = !up
	}

	var best *qrGrid
	bestScore := 1 << 30
	for m := 0; m < 8; m++ {
		cand := &qrGrid{
			size: base.size,
			dark: append([]bool(nil), base.dark...),
			res:  base.res,
		}
		for y := 0; y < cand.size; y++ {
			for x := 0; x < cand.size; x++ {
				if !cand.res[y*cand.size+x] && qrMask(m, x, y) {
					cand.set(x, y, !cand.at(x, y))
				}
			}
		}
		cand.drawFormat(m)
		if sc := cand.penalty(); sc < bestScore {
			bestScore = sc
			best = cand
		}
	}
	return best
}

func isQRFinder(x, y, s int) bool {
	return (x < 7 && y < 7) || (x >= s-7 && y < 7) || (x < 7 && y >= s-7)
}

func (p page) qrFinder(ox, oy, sc int) {
	p.round(ox, oy, 7*sc, 7*sc, sc*2, image.Black)
	p.round(ox+sc, oy+sc, 5*sc, 5*sc, sc*13/10, image.White)
	p.round(ox+2*sc, oy+2*sc, 3*sc, 3*sc, sc, image.Black)
}

func (p page) qr(cx, top, maxSize int, text string) int {
	g := encodeQR(text)
	if g == nil {
		return 0
	}
	scale := maxSize / g.size
	if scale < 1 {
		scale = 1
	}
	dim := g.size * scale
	ox := cx - dim/2
	if scale < 3 {
		for y := 0; y < g.size; y++ {
			for x := 0; x < g.size; x++ {
				if g.at(x, y) {
					p.rect(ox+x*scale, top+y*scale, scale, scale, image.Black)
				}
			}
		}
		return dim
	}
	p.qrFinder(ox, top, scale)
	p.qrFinder(ox+(g.size-7)*scale, top, scale)
	p.qrFinder(ox, top+(g.size-7)*scale, scale)
	r := scale / 2
	for y := 0; y < g.size; y++ {
		for x := 0; x < g.size; x++ {
			if !isQRFinder(x, y, g.size) && g.at(x, y) {
				p.round(ox+x*scale, top+y*scale, scale, scale, r, image.Black)
			}
		}
	}
	return dim
}
