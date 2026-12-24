package main

import (
	"math"
	"math/rand/v2"
	"testing"
)

func tone(hz, left, right float64) *Ear {
	e := &Ear{fresh: fftSize}
	for i := range fftSize {
		v := math.Sin(2 * math.Pi * hz * float64(i) / rate)
		e.ring[0][i], e.ring[1][i] = left*v, right*v
	}
	return e
}

func TestBandsAndChannels(t *testing.T) {
	for b, hz := range []float64{70, 170, 350, 700, 1500, 3300, 7000} {
		for ch := range 2 {
			amp := [2]float64{}
			amp[ch] = 0.3
			e := tone(hz, amp[0], amp[1])
			e.update(1)
			for c := range e.level {
				for i, v := range e.level[c] {
					if want := c == ch && i == b; want && v < 0.9 || !want && v > 0.35 {
						t.Errorf("%v Hz in channel %d: channel %d band %d is at %.2f", hz, ch, c, i, v)
					}
				}
			}
			l := newLight(1920, 1)
			l.paint(&e.level, 0)
			var side [2]int
			for i, v := range l.row {
				side[i*2/len(l.row)] += int(v)
			}
			times := 5
			if b == 0 {
				times = 2 // the lowest spot is in the middle and spills over
			}
			if side[ch] < times*side[1-ch] {
				t.Errorf("%v Hz in channel %d lights the sides as %v", hz, ch, side)
			}
		}
	}
}

func TestSymmetry(t *testing.T) {
	l := newLight(1920, 1)
	same := [bands]float64{0.9, 0.2, 0.7, 0.1, 0.5, 0.3, 0.8}
	level := Levels{same, same}
	l.paint(&level, 12)
	n := len(l.row) / 4
	for i := range n / 2 {
		a, b := l.row[4*i:4*i+3], l.row[4*(n-1-i):4*(n-1-i)+3]
		for c := range a {
			if d := int(a[c]) - int(b[c]); d < -1 || d > 1 {
				t.Fatalf("cell %d is %v, its mirror is %v", i, a, b)
			}
		}
	}
}

func TestSilence(t *testing.T) {
	e := tone(400, 0.3, 0.3)
	e.update(0.05)
	for range 200 {
		e.update(0.05) // no new sound arrives
	}
	if v := e.level.max(); v > 0.02 {
		t.Errorf("still glows: %v", v)
	}
}

func TestRoomNoise(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	e := &Ear{room: true}
	hear := func(voice float64) {
		for i := range fftSize {
			v := 0.01*r.NormFloat64() + voice*math.Sin(2*math.Pi*700*float64(i)/rate)
			e.ring[0][i], e.ring[1][i] = v, v
		}
		e.fresh = fftSize
		e.update(0.05)
	}
	for range 400 {
		hear(0)
	}
	if v := e.level.max(); v > 0.02 {
		t.Errorf("glows from noise: %v", v)
	}
	for range 10 {
		hear(0.2)
	}
	if v := e.level.max(); v < 0.5 {
		t.Errorf("does not hear the voice: %v", v)
	}
}

func TestEcho(t *testing.T) {
	speakers := &Ear{}
	e := &Ear{room: true, echo: &Echo{play: speakers}}
	hear := func(voice float64) {
		for i := range fftSize {
			at := 2 * math.Pi * float64(i) / rate
			play := 0.1 * math.Sin(350*at)
			mic := 3*play + voice*math.Sin(1500*at)
			for ch := range 2 {
				speakers.ring[ch][i], e.ring[ch][i] = play, mic
			}
		}
		e.fresh, speakers.fresh = fftSize, fftSize
		speakers.update(0.05)
		e.update(0.05)
	}
	for range 200 {
		hear(0)
	}
	if v := e.level.max(); v > 0.02 {
		t.Errorf("glows from the speakers: %v", v)
	}
	for range 10 {
		hear(0.3)
	}
	if v := e.level.max(); v < 0.4 {
		t.Errorf("does not hear a voice over the speakers: %v", v)
	}
}

func TestFade(t *testing.T) {
	f := fade(50)
	if f[3] != 255 || f[len(f)-1] != 0 {
		t.Errorf("fades from %d to %d", f[3], f[len(f)-1])
	}
}

func BenchmarkFrame(b *testing.B) {
	l := newLight(1920, 0.45)
	e := tone(400, 0.3, 0.3)
	for b.Loop() {
		e.fresh = 1
		e.update(0.05)
		l.paint(&e.level, 1)
	}
}
