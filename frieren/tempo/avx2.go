//go:build goexperiment.simd && amd64

package main

import "simd/archsimd"

var fast = archsimd.X86.AVX2() && archsimd.X86.FMA()

// compareFast is compare for eight samples at once. It tells how many it has done.
func compareFast(x, want []float32) (dot, energy float64, done int) {
	var d, e archsimd.Float32x8
	x = x[:len(want)]
	for ; done+8 <= len(want); done += 8 {
		v := archsimd.LoadFloat32x8(x[done:])
		d = v.MulAdd(archsimd.LoadFloat32x8(want[done:]), d)
		e = v.MulAdd(v, e)
	}
	var ds, es [8]float32
	d.StoreArray(&ds)
	e.StoreArray(&es)
	archsimd.ClearAVXUpperBits() // the compiler does not, and the plain code that runs next would be slow
	for i := range ds {
		dot += float64(ds[i])
		energy += float64(es[i])
	}
	return dot, energy, done
}
