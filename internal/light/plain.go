//go:build !goexperiment.simd || !amd64

package light

const fast = false

func (l *Ring) spanFast(line []cell, pos, step, dist, grow, depth int)   {}
func (l *Ring) raysFast(line []cell, pos, dist []float32, depth float32) {}
func (a *aim) pointsFast(pos, dist []float32, x0, x1 int)                {}
func shineFast(o []uint8, a, b *cell, partA, partB, alpha float32)       {}
