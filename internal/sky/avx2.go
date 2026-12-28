//go:build goexperiment.simd && amd64

package sky

import (
	"math"
	"simd/archsimd"
)

var fast = archsimd.X86.AVX2() && archsimd.X86.FMA()

type eight = archsimd.Float32x8

func all(v float64) eight { return archsimd.BroadcastFloat32x8(float32(v)) }

var (
	// The eight directions of the noise.
	toX = [8]float32{1, 1, -1, -1, 1.414, -1.414, 0, 0}
	toY = [8]float32{1, -1, 1, -1, 0, 0, 1.414, -1.414}
	// For each step: its number, and how much light is left there, for both kinds of light.
	number, leftWide, leftBand = func() (n, w, b [steps]float32) {
		for i := range n {
			f := float64(i) / steps
			n[i], w[i], b[i] = float32(i), float32(math.Exp(-1.5*f)), float32(math.Exp(-2.7*f))
		}
		return
	}()
)

func easeFast(t eight) eight {
	return t.Mul(t).Mul(t).Mul(t.MulAdd(t.MulAdd(all(6), all(-15)), all(10)))
}

// room is where atFast keeps numbers for a moment. It is made only once, since to clear it each time takes long.
type room struct {
	at    [8]int32
	found [8]uint32
}

// atFast is at for eight points.
func (n *noise) atFast(x, y eight, room *room) eight {
	fx, fy := x.Floor(), y.Floor()
	low := archsimd.BroadcastInt32x8(255)
	fy.ConvertToInt32().And(low).ShiftAllLeft(8).Or(fx.ConvertToInt32().And(low)).StoreArray(&room.at)
	for i, at := range &room.at {
		room.found[i] = uint32(n.squares[uint16(at)])
	}
	squares := archsimd.LoadUint32x8Array(&room.found)
	x, y = x.Sub(fx), y.Sub(fy)
	one := all(1)
	gx, gy := archsimd.LoadFloat32x8Array(&toX), archsimd.LoadFloat32x8Array(&toY)
	x1, y1 := x.Sub(one), y.Sub(one)
	// Permute looks only at the lowest three bits.
	a := gx.Permute(squares).MulAdd(x, gy.Permute(squares).Mul(y))
	squares = squares.ShiftAllRight(3)
	b := gx.Permute(squares).MulAdd(x1, gy.Permute(squares).Mul(y))
	squares = squares.ShiftAllRight(3)
	c := gx.Permute(squares).MulAdd(x, gy.Permute(squares).Mul(y1))
	squares = squares.ShiftAllRight(3)
	d := gx.Permute(squares).MulAdd(x1, gy.Permute(squares).Mul(y1))
	u, v := easeFast(x), easeFast(y)
	a = b.Sub(a).MulAdd(u, a)
	c = d.Sub(c).MulAdd(u, c)
	return c.Sub(a).MulAdd(v, a)
}

func smoothFast(from, to float64, v eight) eight {
	t := v.Sub(all(from)).Mul(all(1 / (to - from))).Max(eight{}).Min(all(1))
	return t.Mul(t).Mul(all(3).Sub(t.Add(t)))
}

func sum(v eight) float64 {
	h := v.GetLo().Add(v.GetHi())
	h = h.ConcatAddPairs(h)
	h = h.ConcatAddPairs(h)
	return float64(h.GetElem(0))
}

// followFast is follow with float32, eight steps at once.
func (p *path) followFast(n *noise) (shares [3]float64, wide float64) {
	var room room
	wideHere, bandHere := math.Exp(-1.5*p.shift/steps), math.Exp(-2.7*p.shift/steps)
	var first, second, third, soft eight
	one, none := all(1), eight{}
	sin, cos, ox, oz := all(p.sin), all(p.cos), all(p.ox), all(p.oz)
	shift, near, slant := all(p.shift), all(p.near), all(p.u)
	leftWideHere, leftBandHere := all(wideHere), all(bandHere)
	for i := 0; i < steps; i += 8 {
		f := archsimd.LoadFloat32x8(number[i:]).Add(shift).Mul(all(1. / steps))
		z := f.MulAdd(all(1.15), one).Mul(near)
		x := z.Mul(slant)
		x, z = x.Mul(cos).Sub(z.Mul(sin)).Add(ox), x.Mul(sin).Add(z.Mul(cos)).Add(oz)
		cx, cz := x.Mul(all(.42)), z.Mul(all(.42))
		w := n.atFast(cx, cz, &room).Mul(all(.6))
		w = n.atFast(cx.MulAdd(all(2.03), all(17.1)), cz.MulAdd(all(2.03), all(9.7)), &room).MulAdd(all(.3), w)
		band := n.atFast(x.Mul(all(.5)).Add(w.Mul(all(1.4))), z.Mul(all(.8)).Add(w.Mul(all(1.1))), &room).Mul(all(2.2)).Abs()
		edge := one.Sub(band.Mul(all(.75))).Max(none)
		soft = edge.Mul(edge).MulAdd(archsimd.LoadFloat32x8(leftWide[i:]), soft)
		edge = one.Sub(band).Max(none)
		k := edge.Mul(edge).Mul(edge)
		k = k.Mul(k)
		seen := k.GreaterEqual(all(.002))
		if seen.ToBits() == 0 {
			continue
		}
		k = k.Masked(seen)
		rays := n.atFast(x.Mul(all(3.2)), z.Mul(all(3.2)), &room).MulAdd(all(.55), all(.62))
		rays = n.atFast(x.Mul(all(11)), z.Mul(all(11)), &room).MulAdd(all(.4), rays).Max(none)
		slow := smoothFast(-.4, .4, n.atFast(x.MulAdd(all(.35), all(7)), z.Mul(all(.35)), &room)).MulAdd(all(.75), all(.45))
		k = k.Mul(rays).Mul(archsimd.LoadFloat32x8(leftBand[i:])).Mul(smoothFast(0, .09, f)).Mul(slow)
		a, b := smoothFast(.02, .4, f), smoothFast(.3, .95, f)
		third = k.MulAdd(b, third)
		k = k.Mul(one.Sub(b))
		second = k.MulAdd(a, second)
		first = k.MulAdd(one.Sub(a), first)
	}
	first, second, third = first.Mul(leftBandHere), second.Mul(leftBandHere), third.Mul(leftBandHere)
	shares, wide = [3]float64{sum(first), sum(second), sum(third)}, sum(soft.Mul(leftWideHere))/steps
	archsimd.ClearAVXUpperBits()
	return shares, wide
}
