// Tempo changes the speed of a mono 16-bit WAV file and keeps its pitch (WSOLA).
//
//	tempo 1.3 in.wav out.wav
package main

import (
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"os"
	"strconv"
)

func main() {
	if len(os.Args) != 4 {
		fail(errors.New("usage: tempo SPEED in.wav out.wav"))
	}
	speed, err := strconv.ParseFloat(os.Args[1], 64)
	if err != nil || !(speed >= 0.5 && speed <= 3) {
		fail(errors.New("speed must be 0.5 to 3"))
	}
	b, err := os.ReadFile(os.Args[2])
	if err != nil {
		fail(err)
	}
	rate, x, err := decode(b)
	if err != nil {
		fail(err)
	}
	if err := os.WriteFile(os.Args[3], encode(rate, stretch(x, rate, speed)), 0o600); err != nil {
		fail(err)
	}
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, "tempo:", err)
	os.Exit(1)
}

func decode(b []byte) (rate int, x []float64, err error) {
	le := binary.LittleEndian
	if len(b) < 12 || string(b[:4]) != "RIFF" || string(b[8:12]) != "WAVE" {
		return 0, nil, errors.New("not a WAV file")
	}
	for p := 12; p+8 <= len(b); {
		id, n := string(b[p:p+4]), int(le.Uint32(b[p+4:]))
		body := b[p+8:]
		body = body[:min(n, len(body))]
		switch {
		case id == "fmt " && len(body) >= 16:
			if le.Uint16(body) != 1 || le.Uint16(body[2:]) != 1 || le.Uint16(body[14:]) != 16 {
				return 0, nil, errors.New("only mono 16-bit PCM is supported")
			}
			rate = int(le.Uint32(body[4:]))
		case id == "data" && rate > 0:
			x = make([]float64, len(body)/2)
			for i := range x {
				x[i] = float64(int16(le.Uint16(body[2*i:])))
			}
			return rate, x, nil
		}
		p += 8 + n + n&1
	}
	return 0, nil, errors.New("no audio data")
}

func encode(rate int, x []float64) []byte {
	le := binary.LittleEndian
	b := append([]byte("RIFF"), le.AppendUint32(nil, uint32(36+2*len(x)))...)
	b = append(b, "WAVEfmt \x10\x00\x00\x00\x01\x00\x01\x00"...)
	b = le.AppendUint32(b, uint32(rate))
	b = le.AppendUint32(b, uint32(2*rate))
	b = append(b, "\x02\x00\x10\x00data"...)
	b = le.AppendUint32(b, uint32(2*len(x)))
	for _, v := range x {
		b = le.AppendUint16(b, uint16(int16(math.Round(max(-32768, min(32767, v))))))
	}
	return b
}

// stretch overlaps windowed frames. Each frame is taken from near its ideal
// position, where it best continues the frame before it.
func stretch(x []float64, rate int, speed float64) []float64 {
	hop := rate * 12 / 1000
	size, seek := 2*hop, rate*8/1000
	if speed == 1 || len(x) < 2*size+seek {
		return x
	}
	win := make([]float64, size) // a periodic Hann window: halves add up to one
	for i := range win {
		win[i] = 0.5 - 0.5*math.Cos(2*math.Pi*float64(i)/float64(size))
	}
	out := make([]float64, 0, int(float64(len(x))/speed)+size)
	out = append(out, x[:hop]...)
	tail := x[hop : 2*hop] // what would naturally come next
	for n := 1; ; n++ {
		ideal := int(float64(n*hop) * speed)
		if ideal+seek+size > len(x) {
			break
		}
		at := best(x, tail, max(0, ideal-seek), ideal+seek)
		for i := range hop {
			out = append(out, tail[i]*win[hop+i]+x[at+i]*win[i])
		}
		tail = x[at+hop : at+size]
	}
	return append(out, tail...)
}

// best looks at every second place, and there at every second sample.
func best(x, want []float64, from, to int) int {
	sound, wanted := second(x[from:to+len(want)]), second(want)
	at, top := from, math.Inf(-1)
	for p := from; p <= to; p += 2 {
		dot, energy := compare(sound[(p-from)/2:][:len(wanted)], wanted)
		if s := dot / math.Sqrt(energy+1); s > top {
			at, top = p, s
		}
	}
	return at
}

func second(x []float64) []float32 {
	y := make([]float32, (len(x)+1)/2)
	for i := range y {
		y[i] = float32(x[2*i])
	}
	return y
}

// compare tells how much two sounds are alike, and how loud the first is.
func compare(x, want []float32) (dot, energy float64) {
	i := 0
	if fast {
		dot, energy, i = compareFast(x, want)
	}
	for ; i < len(want); i++ {
		v := float64(x[i])
		dot += v * float64(want[i])
		energy += v * v
	}
	return dot, energy
}
