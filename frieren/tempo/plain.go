//go:build !goexperiment.simd || !amd64

package main

const fast = false

func compareFast(x, want []float32) (dot, energy float64, done int) { return }
