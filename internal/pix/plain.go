//go:build !goexperiment.simd || !amd64

package pix

import (
	"image"
	"image/color"
)

const fast = false

func swapFast(dst, src []uint8) int                                                 { return 0 }
func fillFast(row []uint8, add *[4]uint32, keep uint32) int                         { return 0 }
func overFast(dst, src []uint8) int                                                 { return 0 }
func inkFast(dst, mask []uint8, c color.NRGBA) int                                  { return 0 }
func lightFast(dst []uint8, light [][4]float32) int                                 { return 0 }
func shineFast(dst []uint8, colors [][4]float32, share []float32, pale float32) int { return 0 }
func photoFast(dst []uint8, src *image.YCbCr, x, y int) int                         { return 0 }
func halfFast(dst, a, b []uint8) int                                                { return 0 }
func stretch(dst *image.RGBA, at image.Rectangle, src *image.RGBA, o bool)          {}
func smooth(dst *image.RGBA, at image.Rectangle, src image.Image, sr image.Rectangle, o bool) {
}
