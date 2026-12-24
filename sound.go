package main

import (
	"encoding/binary"
	"io"
	"math"
	"math/cmplx"
	"sync"
)

const (
	rate    = 24000
	fftSize = 1024
	bands   = 7
)

// limits are the borders between the bands, in Hz.
var limits = [bands + 1]float64{35, 110, 240, 500, 1000, 2200, 4800, 10000}

// Levels holds the smoothed loudness, 0 to 1, by channel and band.
type Levels [2][bands]float64

func (l *Levels) max() float64 {
	m := 0.0
	for _, ch := range l {
		for _, v := range ch {
			m = max(m, v)
		}
	}
	return m
}

// Ear keeps the latest stereo sound and tells how loud each band of it is.
type Ear struct {
	mu    sync.Mutex
	ring  [2][fftSize]float64
	pos   int
	fresh int // samples since the last look

	level Levels
	peak  [bands]float64 // recent loudness of each band, which counts as full
}

func (e *Ear) listen(r io.Reader) error {
	buf := make([]byte, 4*rate/50)
	for {
		n, err := io.ReadFull(r, buf)
		e.mu.Lock()
		for i := 0; i+3 < n; i += 4 {
			for ch := range e.ring {
				e.ring[ch][e.pos] = float64(int16(binary.LittleEndian.Uint16(buf[i+2*ch:]))) / 32768
			}
			e.pos = (e.pos + 1) % fftSize
		}
		e.fresh += n / 4
		e.mu.Unlock()
		if err != nil {
			return err
		}
	}
}

var window = func() (w [fftSize]float64) {
	for i := range w {
		w[i] = 0.5 - 0.5*math.Cos(2*math.Pi*float64(i)/fftSize)
	}
	return
}()

// update moves the levels towards the current sound. dt is in seconds.
func (e *Ear) update(dt float64) {
	var now [2][bands]float64
	// Both channels fit in one transform, as the real and imaginary parts.
	var x [fftSize]complex128
	e.mu.Lock()
	silent := e.fresh == 0
	e.fresh = 0
	for i := range x {
		k := (e.pos + i) % fftSize
		x[i] = complex(e.ring[0][k]*window[i], e.ring[1][k]*window[i])
	}
	e.mu.Unlock()
	if !silent {
		fft(x[:])
		for b := range bands {
			lo := max(1, int(math.Round(limits[b]*fftSize/rate)))
			hi := max(lo+1, int(math.Round(limits[b+1]*fftSize/rate)))
			var sum [2]float64
			for i := lo; i < hi; i++ {
				p, q := x[i], cmplx.Conj(x[fftSize-i])
				l, r := cmplx.Abs(p+q)/2, cmplx.Abs(p-q)/2
				sum[0] += l * l
				sum[1] += r * r
			}
			for ch := range now {
				now[ch][b] = math.Sqrt(sum[ch]) / (fftSize / 4)
			}
		}
	}
	loudest := 0.0
	for b := range bands {
		e.peak[b] = max(now[0][b], now[1][b], e.peak[b]*math.Exp(-dt/8))
		loudest = max(loudest, e.peak[b])
	}
	for b := range bands {
		// Each band is measured against itself, so that quiet cymbals show as
		// well as a loud bass; but nearly silent bands stay dark.
		full := max(e.peak[b], 0.03*loudest, 0.001)
		place := float64(b) / (bands - 1)
		rise, fall := 0.16-0.09*place, 0.9-0.45*place // low notes move slower
		for ch := range now {
			v := math.Pow(now[ch][b]/full, 1.2)
			tau := fall
			if v > e.level[ch][b] {
				tau = rise
			}
			e.level[ch][b] += (v - e.level[ch][b]) * (1 - math.Exp(-dt/tau))
		}
	}
}

func fft(x []complex128) {
	n := len(x)
	for i, j := 1, 0; i < n; i++ {
		bit := n >> 1
		for ; j&bit != 0; bit >>= 1 {
			j ^= bit
		}
		j ^= bit
		if i < j {
			x[i], x[j] = x[j], x[i]
		}
	}
	for size := 2; size <= n; size <<= 1 {
		step := cmplx.Rect(1, -2*math.Pi/float64(size))
		for i := 0; i < n; i += size {
			w := complex(1, 0)
			for k := i; k < i+size/2; k++ {
				a, b := x[k], x[k+size/2]*w
				x[k], x[k+size/2] = a+b, a-b
				w *= step
			}
		}
	}
}
