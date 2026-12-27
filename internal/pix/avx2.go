//go:build goexperiment.simd && amd64

package pix

import (
	"encoding/binary"
	"image/color"
	"simd/archsimd"
)

var fast = archsimd.X86.AVX2() && archsimd.X86.FMA()

// A row is taken as 16-bit numbers. The even bytes of it, red and blue, are the lower halves of them, and the odd
// ones, green and alpha, the upper halves. So nothing has to be unpacked.

func swapFast(dst, src []uint8) int {
	order := archsimd.LoadInt8x32([]int8{2, 1, 0, 3, 6, 5, 4, 7, 10, 9, 8, 11, 14, 13, 12, 15,
		2, 1, 0, 3, 6, 5, 4, 7, 10, 9, 8, 11, 14, 13, 12, 15})
	i := 0
	for ; i+32 <= len(src); i += 32 {
		archsimd.LoadUint8x32(src[i:]).PermuteOrZeroGrouped(order).Store(dst[i:])
	}
	return i
}

func fillFast(row []uint8, add *[4]uint32, keep uint32) int {
	addE := archsimd.BroadcastUint32x8(add[0] | add[2]<<16).AsUint16x16()
	addO := archsimd.BroadcastUint32x8(add[1] | add[3]<<16).AsUint16x16()
	k := archsimd.BroadcastUint16x16(uint16(keep))
	low, div := archsimd.BroadcastUint16x16(255), archsimd.BroadcastUint16x16(0x8081)
	i := 0
	for ; i+32 <= len(row); i += 32 {
		d := archsimd.LoadUint8x32(row[i:]).AsUint16x16()
		e := d.And(low).Mul(k).Add(addE).MulHigh(div).ShiftAllRight(7) // divides by 255
		o := d.ShiftAllRight(8).Mul(k).Add(addO).MulHigh(div).ShiftAllRight(7)
		e.Or(o.ShiftAllLeft(8)).AsUint8x32().Store(row[i:])
	}
	return i
}

// image/draw computes with 16 bits for a colour: floor(k*257/255) is the light that stays, where k is a colour
// times 255 minus the alpha. That is k + floor(2*k/255), which part gives without going over 16 bits.
func part(k, low, div archsimd.Uint16x16) archsimd.Uint16x16 {
	q := k.MulHigh(div).ShiftAllRight(7)
	rest := k.Sub(q.Mul(low))
	up := rest.Add(archsimd.BroadcastUint16x16(128)).ShiftAllRight(8)
	return k.Add(q).Add(q).Add(up)
}

func overFast(dst, src []uint8) int {
	low, div := archsimd.BroadcastUint16x16(255), archsimd.BroadcastUint16x16(0x8081)
	high := archsimd.BroadcastUint16x16(0xff00)
	i := 0
	for ; i+32 <= len(src); i += 32 {
		s := archsimd.LoadUint8x32(src[i:]).AsUint16x16()
		if s.IsZero() {
			continue
		}
		d := archsimd.LoadUint8x32(dst[i:]).AsUint16x16()
		a := s.AsUint32x8().ShiftAllRight(24)
		keep := low.Sub(a.Or(a.ShiftAllLeft(16)).AsUint16x16())
		se, so := s.And(low), s.ShiftAllRight(8)
		e := part(d.And(low).Mul(keep), low, div).Add(se.Or(se.ShiftAllLeft(8)))
		o := part(d.ShiftAllRight(8).Mul(keep), low, div).Add(so.Or(so.ShiftAllLeft(8)))
		e.ShiftAllRight(8).Or(o.And(high)).AsUint8x32().Store(dst[i:])
	}
	return i
}

func inkFast(dst, mask []uint8, c color.NRGBA) int {
	low, div := archsimd.BroadcastUint16x16(255), archsimd.BroadcastUint16x16(0x8081)
	high := archsimd.BroadcastUint16x16(0xff00)
	ce := archsimd.BroadcastUint32x8(uint32(c.R) | uint32(c.B)<<16).AsUint16x16()
	co := archsimd.BroadcastUint32x8(uint32(c.G) | 255<<16).AsUint16x16()
	i := 0
	for ; i+8 <= len(mask); i += 8 {
		eight := binary.LittleEndian.Uint64(mask[i:])
		if eight == 0 {
			continue
		}
		v := archsimd.BroadcastUint64x2(eight).AsUint8x16().ExtendLo8ToUint32()
		ma := v.Or(v.ShiftAllLeft(16)).AsUint16x16()
		keep := low.Sub(ma)
		d := archsimd.LoadUint8x32(dst[4*i:]).AsUint16x16()
		e := part(d.And(low).Mul(keep).Add(ce.Mul(ma)), low, div)
		o := part(d.ShiftAllRight(8).Mul(keep).Add(co.Mul(ma)), low, div)
		e.ShiftAllRight(8).Or(o.And(high)).AsUint8x32().Store(dst[4*i:])
	}
	return 4 * i
}

func halfFast(dst, a, b []uint8) int {
	low, two := archsimd.BroadcastUint16x16(255), archsimd.BroadcastUint16x16(2)
	first := archsimd.LoadUint32x8([]uint32{0, 2, 4, 6, 0, 2, 4, 6})
	i := 0
	for ; i+16 <= len(dst); i += 16 {
		s, t := archsimd.LoadUint8x32(a[2*i:]).AsUint16x16(), archsimd.LoadUint8x32(b[2*i:]).AsUint16x16()
		e := s.And(low).Add(t.And(low))
		o := s.ShiftAllRight(8).Add(t.ShiftAllRight(8))
		e = e.Add(e.AsUint64x4().ShiftAllRight(32).AsUint16x16()).Add(two).ShiftAllRight(2)
		o = o.Add(o.AsUint64x4().ShiftAllRight(32).AsUint16x16()).Add(two).ShiftAllRight(2)
		e.Or(o.ShiftAllLeft(8)).AsUint32x8().Permute(first).GetLo().AsUint8x16().Store(dst[i:])
	}
	return i
}
