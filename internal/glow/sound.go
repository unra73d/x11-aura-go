package glow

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

	now   [2][bands]float64 // loudness at the last update
	level Levels
	peak  [bands]float64 // recent loudness of each band, which counts as full
	room  bool           // ignore the steady noise that a microphone hears
	noise [bands]float64 // loudness of that noise
	echo  *Echo          // what the speakers play into the microphone; may be nil
}

// Echo tells how much of the sound in the microphone comes from the speakers.
type Echo struct {
	play         *Ear // what is playing, updated before the microphone
	recent, gain [bands]float64
	heard        float64 // seconds of sound learned from
}

// guess returns the expected loudness of the echo in each band. It learns from
// now, the loudness in the microphone.
func (e *Echo) guess(now *[2][bands]float64, dt float64) (echo [bands]float64) {
	play := &e.play.now
	loudest := 0.0
	for b := range bands {
		// The echo comes a little later than the sound and rings on.
		e.recent[b] = max(play[0][b], play[1][b], e.recent[b]*math.Exp(-dt/0.15))
		loudest = max(loudest, e.recent[b])
	}
	if loudest < 0.003 {
		return
	}
	// The gain settles where the microphone is louder 30% of the time. It
	// learns fast at first, and then slowly, so as not to take a voice for echo.
	speed := 0.5 + 4*math.Exp(-e.heard)
	e.heard += dt
	for b := range bands {
		// Small speakers distort, so a loud band is heard in the others too.
		from := max(e.recent[b], 0.1*loudest)
		if e.gain[b] == 0 {
			e.gain[b] = 20
		}
		if max(now[0][b], now[1][b]) > e.gain[b]*from {
			e.gain[b] *= math.Exp(0.7 * speed * dt)
		} else {
			e.gain[b] *= math.Exp(-0.3 * speed * dt)
		}
		e.gain[b] = min(max(e.gain[b], 1e-4), 50)
		echo[b] = e.gain[b] * from
	}
	return
}

// quiet removes the steady noise. Its loudness is the lowest one heard
// lately: speech has pauses, and a fan has none.
func (e *Ear) quiet(now *[2][bands]float64, dt float64) {
	for b := range bands {
		loud := max(now[0][b], now[1][b])
		if e.noise[b] == 0 {
			e.noise[b] = loud
		}
		if loud == 0 { // no sound arrived
			continue
		}
		e.noise[b] = max(min(loud, e.noise[b]*math.Exp(dt/5)), 0.002)
		for ch := range now {
			now[ch][b] = max(0, now[ch][b]-6*e.noise[b])
		}
	}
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

// measure returns the loudness of the current sound by channel and band.
func (e *Ear) measure() (now [2][bands]float64) {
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
				l, r := p+q, p-q
				sum[0] += (real(l)*real(l) + imag(l)*imag(l)) / 4
				sum[1] += (real(r)*real(r) + imag(r)*imag(r)) / 4
			}
			for ch := range now {
				now[ch][b] = math.Sqrt(sum[ch]) / (fftSize / 4)
			}
		}
	}
	return
}

// update moves the levels towards the current sound. dt is in seconds.
func (e *Ear) update(dt float64) {
	now := e.measure()
	e.now = now
	var echo [bands]float64
	if e.echo != nil {
		echo = e.echo.guess(&now, dt)
	}
	if e.room {
		e.quiet(&now, dt)
	}
	for b := range bands {
		for ch := range now {
			now[ch][b] = max(0, now[ch][b]-2*echo[b])
		}
	}
	least := 0.001
	if e.room {
		least = 0.02
	}
	loudest := 0.0
	for b := range bands {
		e.peak[b] = max(now[0][b], now[1][b], e.peak[b]*math.Exp(-dt/8))
		loudest = max(loudest, e.peak[b])
	}
	for b := range bands {
		// Each band is measured against itself, so that quiet cymbals show as
		// well as a loud bass; but nearly silent bands stay dark.
		full := max(e.peak[b], 0.03*loudest, least, echo[b])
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

// turns are the steps around the circle that fft needs.
var turns = func() (t [fftSize / 2]complex128) {
	for i := range t {
		t[i] = cmplx.Rect(1, -2*math.Pi*float64(i)/fftSize)
	}
	return
}()

// fft takes up to fftSize values, a power of two.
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
		for i := 0; i < n; i += size {
			low, high := x[i:i+size/2], x[i+size/2:i+size]
			for k := range low {
				w, h := turns[k*(fftSize/size)], high[k]
				a, b := low[k], complex(real(h)*real(w)-imag(h)*imag(w), real(h)*imag(w)+imag(h)*real(w))
				low[k], high[k] = a+b, a-b
			}
		}
	}
}
