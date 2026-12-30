package desk

import (
	"bytes"
	"fmt"
	"image"
	"image/png"
	"os/exec"
	"strconv"
	"strings"
)

// Line is one line of text read from a picture, with its box on the screen.
type Line struct {
	Text string
	Rect image.Rectangle // the whole line, as wide as its picture
	Ink  image.Rectangle // only the letters, from the first to the last
}

// OCR reads the lines of text in img. It enlarges the picture four times first,
// because tesseract reads the small text better that way.
func OCR(img *image.RGBA) ([]Line, error) {
	if img.Rect.Empty() {
		return nil, nil
	}
	big := image.NewRGBA(image.Rect(0, 0, img.Rect.Dx()*4, img.Rect.Dy()*4))
	for y := 0; y < big.Rect.Dy(); y++ {
		for x := 0; x < big.Rect.Dx(); x++ {
			big.SetRGBA(x, y, img.RGBAAt(img.Rect.Min.X+x/4, img.Rect.Min.Y+y/4))
		}
	}
	var picture, said bytes.Buffer
	_ = png.Encode(&picture, big)
	cmd := exec.Command("tesseract", "stdin", "stdout", "--psm", "6", "tsv")
	cmd.Stdin = &picture
	cmd.Stderr = &said
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("tesseract: %v: %s", err, tail(said.String()))
	}
	groups := map[string]int{}
	var lines []Line
	for _, row := range strings.Split(string(out), "\n") {
		f := strings.SplitN(row, "\t", 12)
		if len(f) < 12 || f[0] != "5" || strings.TrimSpace(f[11]) == "" {
			continue
		}
		if conf, _ := strconv.Atoi(f[10]); conf < 0 {
			continue
		}
		top, _ := strconv.Atoi(f[7])
		height, _ := strconv.Atoi(f[9])
		left, _ := strconv.Atoi(f[6])
		width, _ := strconv.Atoi(f[8])
		y0 := img.Rect.Min.Y + top/4
		y1 := img.Rect.Min.Y + (top+height)/4
		key := strings.Join(f[1:5], "/")
		i, ok := groups[key]
		if !ok {
			i = len(lines)
			groups[key] = i
			lines = append(lines, Line{Rect: image.Rect(img.Rect.Min.X, y0, img.Rect.Max.X, y1)})
		}
		line := &lines[i]
		line.Rect.Min.Y = min(line.Rect.Min.Y, y0)
		line.Rect.Max.Y = max(line.Rect.Max.Y, y1)
		line.Ink = line.Ink.Union(image.Rect(img.Rect.Min.X+left/4, y0, img.Rect.Min.X+(left+width)/4, y1))
		line.Text = strings.TrimSpace(line.Text + " " + f[11])
	}
	return lines, nil
}
