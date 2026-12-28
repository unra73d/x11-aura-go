//go:build !goexperiment.simd || !amd64

package sky

const fast = false

func (p *path) followFast(*noise) (shares [3]float64, wide float64) { return }
