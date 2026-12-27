package main

import (
	"math"
	"math/rand/v2"
	"testing"
)

func speech(n int) []float64 {
	r := rand.New(rand.NewPCG(1, 2))
	x := make([]float64, n)
	for i := range x {
		t := float64(i) / 24000
		x[i] = 9000*math.Sin(2*math.Pi*140*t)*(1+math.Sin(9*t)) + 2000*math.Sin(2*math.Pi*930*t) + 300*r.NormFloat64()
	}
	return x
}

func TestCompare(t *testing.T) {
	x := second(speech(400))
	for n := range 100 {
		a, b := x[:n], x[60:60+n]
		dot, energy := 0., 0.
		for i := range a {
			dot += float64(a[i]) * float64(b[i])
			energy += float64(a[i]) * float64(a[i])
		}
		if d, e := compare(a, b); math.Abs(d-dot) > 1e-5*energy || math.Abs(e-energy) > 1e-5*energy {
			t.Fatal(n, d, dot, e, energy)
		}
	}
}

func TestStretch(t *testing.T) {
	x := speech(48000)
	for _, speed := range []float64{.7, 1.3, 2} {
		y := stretch(x, 24000, speed)
		if want := 48000 / speed; math.Abs(float64(len(y))-want) > 900 {
			t.Errorf("at %v there are %d samples, not about %.0f", speed, len(y), want)
		}
		up := func(x []float64) (n float64) { // the pitch: how often it goes up through zero
			low := 0.
			for _, v := range x {
				was := low
				low += (v - low) * .05
				if was < 0 && low >= 0 {
					n++
				}
			}
			return n / float64(len(x))
		}
		if a, b := up(x), up(y); math.Abs(a-b) > .1*a {
			t.Errorf("at %v the pitch goes from %v to %v", speed, a, b)
		}
	}
}

func BenchmarkStretch(b *testing.B) {
	x := speech(240000) // ten seconds
	for b.Loop() {
		stretch(x, 24000, 1.3)
	}
}
