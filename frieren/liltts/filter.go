package main

// The alternative voices are a filter on a voice of the model. The samples are read at another pace, which
// moves the formants, the resonances that make a voice sound like its owner. The model is asked before for
// a slower or faster speech, so the pace of the result stays the same, and for the pitch that the filter wants.
type filter struct{ formant, pitch float64 } // both as ratios to the voice

var filters = map[string]filter{
	"frieren":  {1.09, 1},    // a smaller, lighter head
	"taliesin": {0.85, 0.85}, // a bigger, deeper one, who also speaks lower
}

// resample reads the samples step by step of the given size, with a cubic curve between them.
func resample(in []float32, step float64) []float32 {
	if step == 1 || len(in) == 0 {
		return in
	}
	at := func(i int) float32 { return in[min(max(i, 0), len(in)-1)] }
	out := make([]float32, int(float64(len(in))/step))
	for n := range out {
		x := float64(n) * step
		i := int(x)
		t := float32(x - float64(i))
		a, b, c, d := at(i-1), at(i), at(i+1), at(i+2)
		out[n] = b + 0.5*t*(c-a+t*(2*a-5*b+4*c-d+t*(3*(b-c)+d-a)))
	}
	return out
}
