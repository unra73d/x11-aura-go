package light

import (
	"image"
	"image/color"
	"testing"
)

// The light on each side must have the colour of that side.
func TestEdge(t *testing.T) {
	pic := image.NewRGBA(image.Rect(0, 0, 60, 60))
	for y := range 60 {
		for x := range 60 {
			c := color.RGBA{R: 200, A: 255}
			if x >= 30 {
				c = color.RGBA{B: 200, A: 255}
			}
			pic.SetRGBA(x, y, c)
		}
	}
	l := &Ring{Size: image.Pt(400, 300), Out: 60, Edge: EdgeOf(pic)}
	img := image.NewRGBA(image.Rect(0, 0, 600, 500))
	var left, right [3]int
	for i := range 20 {
		clear(img.Pix)
		l.Set(float64(i), 1, 1)
		l.Draw(img, image.Pt(100, 100))
		for y := 150; y < 350; y++ {
			a, b := img.RGBAAt(90, y), img.RGBAAt(510, y)
			left[0], left[2], right[0], right[2] = left[0]+int(a.R), left[2]+int(a.B), right[0]+int(b.R), right[2]+int(b.B)
		}
	}
	if left[0] < 1000 || left[2]*100 > left[0] || right[2] < 1000 || right[0]*100 > right[2] {
		t.Fatal("wrong colours", left, right)
	}
}
