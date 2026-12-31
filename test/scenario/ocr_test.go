package scenario

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os/exec"
	"strconv"
	"strings"

	"github.com/unra73d/x11-aura-go/test/desk"
)

// ocrLines reads the lines of text in img with tesseract in the given page-segmentation mode.
// It enlarges the picture four times and gives it a margin of its background first, because tesseract
// misses small text close to the edge of a window and words in a sparse screenshot.
func ocrLines(img *image.RGBA, psm string) ([]desk.Line, error) {
	return ocrLinesWith(img, psm, false)
}

// ocrLinesFaint reads the faint, faded text that the plain pass misses, by stretching the brightness
// away from the background before tesseract sees it.
func ocrLinesFaint(img *image.RGBA, psm string) ([]desk.Line, error) {
	return ocrLinesWith(img, psm, true)
}

func ocrLinesWith(img *image.RGBA, psm string, faint bool) ([]desk.Line, error) {
	if img.Rect.Empty() {
		return nil, nil
	}
	const margin = 20 // pixels of the picture around it, before the four times enlargement
	big := image.NewRGBA(image.Rect(0, 0, (img.Rect.Dx()+2*margin)*4, (img.Rect.Dy()+2*margin)*4))
	bg := img.RGBAAt(img.Rect.Min.X, img.Rect.Min.Y)
	gray := func(c color.RGBA) int { return (int(c.R) + int(c.G) + int(c.B)) / 3 }
	bgGray := gray(bg)
	for i := 0; i < len(big.Pix); i += 4 {
		big.Pix[i], big.Pix[i+1], big.Pix[i+2], big.Pix[i+3] = bg.R, bg.G, bg.B, 255
	}
	for y := 0; y < img.Rect.Dy(); y++ {
		for x := 0; x < img.Rect.Dx(); x++ {
			c := img.RGBAAt(img.Rect.Min.X+x, img.Rect.Min.Y+y)
			c.A = 255
			if faint {
				v := gray(c)
				if v >= bgGray {
					v = bgGray + (v-bgGray)*4
				} else {
					v = bgGray - (bgGray-v)*4
				}
				v = max(0, min(255, v))
				c.R, c.G, c.B = uint8(v), uint8(v), uint8(v)
			}
			for dy := 0; dy < 4; dy++ {
				for dx := 0; dx < 4; dx++ {
					big.SetRGBA((margin+x)*4+dx, (margin+y)*4+dy, c)
				}
			}
		}
	}
	var picture, said bytes.Buffer
	_ = png.Encode(&picture, big)
	cmd := exec.Command("tesseract", "stdin", "stdout", "--psm", psm, "tsv")
	cmd.Stdin = &picture
	cmd.Stderr = &said
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("tesseract: %v: %s", err, strings.TrimSpace(said.String()))
	}
	off := margin * 4
	at := func(v int) int {
		v -= off
		if v < 0 {
			return 0
		}
		return v / 4
	}
	groups := map[string]int{}
	var lines []desk.Line
	for _, row := range strings.Split(string(out), "\n") {
		f := strings.SplitN(row, "\t", 12)
		if len(f) < 12 || f[0] != "5" || strings.TrimSpace(f[11]) == "" {
			continue
		}
		if conf, _ := strconv.Atoi(f[10]); conf < 0 {
			continue
		}
		left, _ := strconv.Atoi(f[6])
		top, _ := strconv.Atoi(f[7])
		width, _ := strconv.Atoi(f[8])
		height, _ := strconv.Atoi(f[9])
		x0 := img.Rect.Min.X + min(img.Rect.Dx(), at(left))
		x1 := img.Rect.Min.X + min(img.Rect.Dx(), at(left+width))
		y0 := img.Rect.Min.Y + min(img.Rect.Dy(), at(top))
		y1 := img.Rect.Min.Y + min(img.Rect.Dy(), at(top+height))
		if x1 <= x0 || y1 <= y0 {
			continue
		}
		key := strings.Join(f[1:5], "/")
		i, ok := groups[key]
		if !ok {
			i = len(lines)
			groups[key] = i
			lines = append(lines, desk.Line{Rect: image.Rect(img.Rect.Min.X, y0, img.Rect.Max.X, y1)})
		}
		line := &lines[i]
		line.Rect.Min.Y = min(line.Rect.Min.Y, y0)
		line.Rect.Max.Y = max(line.Rect.Max.Y, y1)
		line.Ink = line.Ink.Union(image.Rect(x0, y0, x1, y1))
		line.Text = strings.TrimSpace(line.Text + " " + f[11])
	}
	return lines, nil
}
