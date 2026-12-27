//go:build goexperiment.simd && amd64

package light

import (
	"encoding/binary"
	"simd/archsimd"
)

var fast = archsimd.X86.AVX2() && archsimd.X86.FMA()

// These do the same as the plain functions with nearly the same names. One pixel is four numbers.

func (l *Ring) spanFast(line []cell, pos, step, dist, grow, depth int) {
	each := 1 / float32(depth)
	for x := range line {
		if i := int(float32(dist) * each * l.reach[pos]); i < len(l.fade) {
			f := archsimd.BroadcastFloat32x4(l.fade[i])
			archsimd.LoadFloat32x4Array(&l.row[pos]).MulAdd(f, archsimd.LoadFloat32x4Array(&line[x])).StoreArray(&line[x])
		}
		pos, dist = pos+step, dist+grow
	}
}

func (l *Ring) raysFast(line []cell, pos, dist []float32, depth float32) {
	each := float32(len(l.fade)-1) / (depth * even)
	pos, dist = pos[:len(line)], dist[:len(line)]
	body, edge := l.body, l.edge[:len(l.body)]
	for x := range line {
		if dist[x] >= depth {
			continue
		}
		fade, rim := l.lit(dist[x], each)
		i := min(max(0, int(pos[x])), len(body)-2)
		next := archsimd.BroadcastFloat32x4(pos[x] - float32(i))
		sum := archsimd.LoadFloat32x4Array(&line[x])
		if fade > 0 {
			a := archsimd.LoadFloat32x4Array(&body[i])
			sum = archsimd.LoadFloat32x4Array(&body[i+1]).Sub(a).MulAdd(next, a).MulAdd(archsimd.BroadcastFloat32x4(fade), sum)
		}
		if rim > 0 {
			a := archsimd.LoadFloat32x4Array(&edge[i])
			sum = archsimd.LoadFloat32x4Array(&edge[i+1]).Sub(a).MulAdd(next, a).MulAdd(archsimd.BroadcastFloat32x4(rim), sum)
		}
		sum.StoreArray(&line[x])
	}
}

var count = [8]float32{0, 1, 2, 3, 4, 5, 6, 7}

// pointsFast writes eight values at once, so also some after the last one. All plain numbers are made before the first
// wide register is used: to mix the two in the loop would take longer than all the rest.
func (a *aim) pointsFast(pos, dist []float32, x0, x1 int) {
	first, below, beside, left := float32(x0)+.5-a.hw, 4*a.hw+2*a.hh, 2*a.hw+a.hh, 4*a.hw+3*a.hh
	kx, ky := a.rx/a.hw, a.ry/a.hh
	all := archsimd.BroadcastFloat32x8
	hw, rx, ry, dy, oy, scale := all(a.hw), all(a.rx), all(a.ry), all(a.dy), all(a.oy), all(a.scale)
	one, none, eight := all(1), all(0), all(8)
	flatX, flatY, belowAll, besideAll, leftAll := all(kx), all(ky), all(below), all(beside), all(left)
	dx := all(first).Add(archsimd.LoadFloat32x8Array(&count))
	down := dy.Greater(none)
	for i := 0; i < x1-x0; i += 8 {
		ox := dx.Abs().Sub(hw).Div(rx)
		t := ox.Max(oy).Max(none)
		// above or below
		ex := dx.Div(t.Mul(flatX).Add(one))
		alongX := hw.Add(ex)
		alongX = belowAll.Sub(alongX).IfElse(down, alongX)
		// beside
		ey := dy.Div(t.Mul(flatY).Add(one))
		alongY := besideAll.Add(ey).IfElse(dx.Greater(none), leftAll.Sub(ey))

		above := oy.GreaterEqual(ox)
		lean, side := ex.Mul(flatX).IfElse(above, ey.Mul(flatY)), ry.IfElse(above, rx)
		alongX.IfElse(above, alongY).Mul(scale).Store(pos[i:])
		t.Mul(lean.Mul(lean).Add(side.Mul(side)).Sqrt()).Store(dist[i:])
		dx = dx.Add(eight)
	}
	archsimd.ClearAVXUpperBits()
}

var bytes = [16]int8{0, 4, 8, 12, -1, -1, -1, -1, -1, -1, -1, -1, -1, -1, -1, -1}

// shineFast writes a pixel from two lights, each times its part, and no brighter than its alpha.
func shineFast(o []uint8, a, b *cell, partA, partB, alpha float32) {
	v := archsimd.LoadFloat32x4Array(a).Mul(archsimd.BroadcastFloat32x4(partA)).
		Add(archsimd.LoadFloat32x4Array(b).Mul(archsimd.BroadcastFloat32x4(partB))).Min(archsimd.BroadcastFloat32x4(alpha))
	binary.LittleEndian.PutUint32(o, v.ConvertToInt32().AsUint8x16().PermuteOrZero(archsimd.LoadInt8x16Array(&bytes)).AsUint32x4().GetElem(0))
}
