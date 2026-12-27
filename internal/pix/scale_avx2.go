//go:build goexperiment.simd && amd64

package pix

import (
	"encoding/binary"
	"image"
	"math"
	"simd/archsimd"

	"golang.org/x/image/draw"
)

// These do what golang.org/x/image/draw does, but with float32. A byte of the result differs by 1 at most.
// A row is a list of numbers up to 0xffff, four for each pixel.

// pack writes a row as bytes.
func pack(out []uint8, row []float32) {
	half := archsimd.BroadcastFloat32x8(.5)
	order := archsimd.LoadUint32x8([]uint32{0, 4, 1, 5, 2, 6, 3, 7})
	high := archsimd.BroadcastUint16x16(0xff00)
	even := archsimd.LoadInt8x32([]int8{0, 2, 4, 6, 8, 10, 12, 14, 1, 3, 5, 7, 9, 11, 13, 15,
		0, 2, 4, 6, 8, 10, 12, 14, 1, 3, 5, 7, 9, 11, 13, 15})
	four := func(row []float32) archsimd.Uint8x32 {
		a := archsimd.LoadFloat32x8(row).Add(half).ConvertToInt32()
		b := archsimd.LoadFloat32x8(row[8:]).Add(half).ConvertToInt32()
		c := archsimd.LoadFloat32x8(row[16:]).Add(half).ConvertToInt32()
		d := archsimd.LoadFloat32x8(row[24:]).Add(half).ConvertToInt32()
		p := a.SaturateToUint16ConcatGrouped(b).ShiftAllRight(8)
		q := c.SaturateToUint16ConcatGrouped(d).And(high)
		return p.Or(q).AsUint8x32().PermuteOrZeroGrouped(even).AsUint32x8().Permute(order).AsUint8x32()
	}
	i := 0
	for ; i+32 <= len(out); i += 32 {
		four(row[i : i+32]).Store(out[i:])
	}
	if i < len(out) {
		var rest [32]float32
		var bytes [32]uint8
		copy(rest[:], row[i:len(out)])
		four(rest[:]).Store(bytes[:])
		copy(out[i:], bytes[:])
	}
}

// show puts a finished row into the picture. With behind, what is there stays visible through it.
func show(dst []uint8, row []float32, bytes []uint8, behind bool) {
	if !behind {
		pack(dst, row)
		return
	}
	pack(bytes, row)
	over(dst, bytes)
}

// add adds a part of one row to another.
func add(sum, row []float32, share float32) {
	row = row[:len(sum)]
	s := archsimd.BroadcastFloat32x8(share)
	i := 0
	for ; i+8 <= len(sum); i += 8 {
		archsimd.LoadFloat32x8(row[i:]).MulAdd(s, archsimd.LoadFloat32x8(sum[i:])).Store(sum[i:])
	}
	for ; i < len(sum); i++ {
		sum[i] += row[i] * share
	}
}

// between is where a pixel of the result lies: after the source pixel i, with this share of the next one.
type between struct {
	i     int
	share float32
}

func places(from, to, size, n int) []between {
	list := make([]between, to-from)
	scale := float64(n) / float64(size)
	for k := range list {
		s := max(0, min(float64(n-1), (float64(from+k)+.5)*scale-.5))
		i := min(int(s), n-2)
		list[k] = between{i, float32(s - float64(i))}
	}
	return list
}

func stretch(dst *image.RGBA, at image.Rectangle, src *image.RGBA, behind bool) {
	r := at.Intersect(dst.Rect)
	xs := places(r.Min.X-at.Min.X, r.Max.X-at.Min.X, at.Dx(), src.Rect.Dx())
	ys := places(r.Min.Y-at.Min.Y, r.Max.Y-at.Min.Y, at.Dy(), src.Rect.Dy())
	n := 4 * len(xs)
	// The last two source rows stay, already with their new width: a larger picture needs them again.
	rows, have := [2][]float32{make([]float32, n), make([]float32, n)}, [2]int{-1, -1}
	sum, bytes := make([]float32, n), make([]uint8, n)
	for k, b := range ys {
		for y := b.i; y < b.i+2; y++ { // even rows go to the first place, odd ones to the second
			if have[y&1] != y {
				have[y&1] = y
				widen(rows[y&1], src.Pix[y*src.Stride:][:4*src.Rect.Dx()], xs)
			}
		}
		clear(sum)
		add(sum, rows[b.i&1], 1-b.share)
		add(sum, rows[(b.i+1)&1], b.share)
		show(dst.Pix[dst.PixOffset(r.Min.X, r.Min.Y+k):][:n], sum, bytes, behind)
	}
}

func widen(out []float32, pix []uint8, xs []between) {
	one := archsimd.BroadcastFloat32x4(1)
	for k := range xs {
		b := &xs[k]
		v := archsimd.BroadcastUint64x2(binary.LittleEndian.Uint64(pix[4*b.i:])).AsUint8x16().ExtendLo8ToUint32()
		f := v.Or(v.ShiftAllLeft(8)).AsInt32x8().ConvertToFloat32()
		s := archsimd.BroadcastFloat32x4(b.share)
		f.GetHi().MulAdd(s, f.GetLo().Mul(one.Sub(s))).Store(out[4*k:])
	}
}

// reach are the source pixels that make one pixel of the result.
type reach struct {
	from, n int
	shares  []float32
}

// reaches lists them. Each share is there as many times as told, and there is an even number of pixels.
func reaches(from, to, size, n, times int) []reach {
	q := draw.CatmullRom
	scale := float64(n) / float64(size)
	half, turn := q.Support, 1.
	if scale > 1 {
		half *= scale
		turn = 1 / scale
	}
	list := make([]reach, to-from)
	for k := range list {
		middle := (float64(from+k)+.5)*scale - .5
		r, sum := reach{from: max(0, int(math.Floor(middle-half)))}, 0.
		var shares []float64
		for i := r.from; i < min(n, int(math.Ceil(middle+half))); i++ {
			share := 0.
			if t := math.Abs((middle - float64(i)) * turn); t < q.Support {
				share = q.At(t)
			}
			shares = append(shares, share)
			sum += share
		}
		if len(shares)%2 != 0 {
			shares = append(shares, 0)
		}
		r.n = len(shares)
		for _, s := range shares {
			for range times {
				r.shares = append(r.shares, float32(s/sum))
			}
		}
		list[k] = r
	}
	return list
}

func smooth(dst *image.RGBA, at image.Rectangle, src image.Image, sr image.Rectangle, behind bool) {
	r := at.Intersect(dst.Rect)
	xs := reaches(r.Min.X-at.Min.X, r.Max.X-at.Min.X, at.Dx(), sr.Dx(), 4)
	ys := reaches(r.Min.Y-at.Min.Y, r.Max.Y-at.Min.Y, at.Dy(), sr.Dy(), 1)
	most, n := 0, 4*len(xs)
	for _, r := range ys {
		most = max(most, r.n)
	}
	// Only the source rows that are needed at once stay, already with their new width.
	kept := make([][]float32, most)
	for i := range kept {
		kept[i] = make([]float32, n)
	}
	line := make([]float32, 4*sr.Dx()+32) // reading may go over the end
	sum, bytes := make([]float32, n), make([]uint8, n)
	next := 0
	for k := range ys {
		y := &ys[k]
		for next = max(next, y.from); next < min(sr.Dy(), y.from+y.n); next++ {
			load(line[:4*sr.Dx()], src, sr.Min.X, sr.Min.Y+next)
			shrink(kept[next%most], line, xs)
		}
		clear(sum)
		for i, share := range y.shares {
			if share != 0 {
				add(sum, kept[(y.from+i)%most], share)
			}
		}
		limit(sum)
		show(dst.Pix[dst.PixOffset(r.Min.X, r.Min.Y+k):][:n], sum, bytes, behind)
	}
}

// limit keeps the colours below their alpha.
func limit(row []float32) {
	i := 0
	for ; i+8 <= len(row); i += 8 {
		v := archsimd.LoadFloat32x8(row[i:])
		v.Min(v.ConcatPermuteScalarsGrouped(3, 3, 3, 3, v)).Store(row[i:])
	}
	for ; i+4 <= len(row); i += 4 {
		for k := range 3 {
			row[i+k] = min(row[i+k], row[i+3])
		}
	}
}

func shrink(out, line []float32, xs []reach) {
	for k := range xs {
		x := &xs[k]
		in, shares := line[4*x.from:][:len(x.shares)], x.shares
		var sum archsimd.Float32x8
		for i := 0; i+8 <= len(in) && i+8 <= len(shares); i += 8 {
			sum = archsimd.LoadFloat32x8(in[i:]).MulAdd(archsimd.LoadFloat32x8(shares[i:]), sum)
		}
		sum.GetLo().Add(sum.GetHi()).Store(out[4*k:])
	}
}

// load reads a row of a picture.
func load(line []float32, src image.Image, x, y int) {
	switch src := src.(type) {
	case *image.RGBA:
		pix := src.Pix[src.PixOffset(x, y):][:len(line)]
		i := 0
		for ; i+16 <= len(pix); i += 8 {
			v := archsimd.LoadUint8x16(pix[i:]).ExtendLo8ToUint32()
			v.Or(v.ShiftAllLeft(8)).AsInt32x8().ConvertToFloat32().Store(line[i:])
		}
		for ; i < len(pix); i++ {
			line[i] = float32(pix[i]) * 0x101
		}
	case *image.NRGBA:
		for i := 0; i+4 <= len(line); i += 4 {
			r, g, b, a := src.NRGBAAt(x+i/4, y).RGBA()
			line[i], line[i+1], line[i+2], line[i+3] = float32(r), float32(g), float32(b), float32(a)
		}
	case *image.YCbCr:
		n := len(line) / 4
		for i := 0; i < n; {
			if (x+i)%2 == 0 {
				if done := photo(line[4*i:], src, x+i, y, n-i); done > 0 {
					i += done
					continue
				}
			}
			r, g, b, _ := src.YCbCrAt(x+i, y).RGBA()
			p := line[4*i:][:4]
			p[0], p[1], p[2], p[3] = float32(r), float32(g), float32(b), 0xffff
			i++
		}
	}
}

// photo reads up to n pixels, eight at once, with the numbers of color.YCbCr.RGBA. It tells how many it has read.
func photo(line []float32, src *image.YCbCr, x, y, n int) int {
	double := archsimd.LoadInt8x16([]int8{0, 0, 1, 1, 2, 2, 3, 3, 4, 4, 5, 5, 6, 6, 7, 7})
	wide := src.SubsampleRatio == image.YCbCrSubsampleRatio444 || src.SubsampleRatio == image.YCbCrSubsampleRatio440
	if !wide && src.SubsampleRatio != image.YCbCrSubsampleRatio420 && src.SubsampleRatio != image.YCbCrSubsampleRatio422 {
		return 0
	}
	ys := src.Y[src.YOffset(x, y):]
	c := src.COffset(x, y)
	cbs, crs := src.Cb[c:], src.Cr[c:]
	k := archsimd.BroadcastInt32x8
	middle, bright, full, none := k(128), k(0x10101), k(0xffff), k(0)
	rr, gb, gr, bb := k(91881), k(22554), k(46802), k(116130)
	alpha := archsimd.BroadcastFloat32x8(0xffff)
	i := 0
	for ; i+16 <= n && i+16 <= len(ys); i += 8 {
		at := i
		if !wide {
			at = i / 2
		}
		if at+16 > len(cbs) || at+16 > len(crs) {
			break
		}
		u, v := archsimd.LoadUint8x16(cbs[at:]), archsimd.LoadUint8x16(crs[at:])
		if !wide {
			u, v = u.PermuteOrZero(double), v.PermuteOrZero(double)
		}
		l := archsimd.LoadUint8x16(ys[i:]).ExtendLo8ToUint32().AsInt32x8().Mul(bright)
		cb, cr := u.ExtendLo8ToUint32().AsInt32x8().Sub(middle), v.ExtendLo8ToUint32().AsInt32x8().Sub(middle)
		r := l.Add(cr.Mul(rr)).ShiftAllRight(8).Max(none).Min(full).ConvertToFloat32()
		g := l.Sub(cb.Mul(gb)).Sub(cr.Mul(gr)).ShiftAllRight(8).Max(none).Min(full).ConvertToFloat32()
		b := l.Add(cb.Mul(bb)).ShiftAllRight(8).Max(none).Min(full).ConvertToFloat32()
		// From four rows of colours to pixels.
		rgL, rgH := r.AsInt32x8().InterleaveLoGrouped(g.AsInt32x8()).AsInt64x4(), r.AsInt32x8().InterleaveHiGrouped(g.AsInt32x8()).AsInt64x4()
		baL, baH := b.AsInt32x8().InterleaveLoGrouped(alpha.AsInt32x8()).AsInt64x4(), b.AsInt32x8().InterleaveHiGrouped(alpha.AsInt32x8()).AsInt64x4()
		p04, p15 := rgL.InterleaveLoGrouped(baL).AsFloat32x8(), rgL.InterleaveHiGrouped(baL).AsFloat32x8()
		p26, p37 := rgH.InterleaveLoGrouped(baH).AsFloat32x8(), rgH.InterleaveHiGrouped(baH).AsFloat32x8()
		out := line[4*i:][:32]
		p04.ConcatPermute128Scalars(0, 2, p15).Store(out)
		p26.ConcatPermute128Scalars(0, 2, p37).Store(out[8:])
		p04.ConcatPermute128Scalars(1, 3, p15).Store(out[16:])
		p26.ConcatPermute128Scalars(1, 3, p37).Store(out[24:])
	}
	return i
}
