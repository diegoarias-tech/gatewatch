package tui

import (
	"flag"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/image/font"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"
)

var (
	readmeCover     = flag.String("readme-cover", "", "write the README cover's frames as PNG files into this directory")
	readmeCoverFont = flag.String("readme-cover-font", "", "the JetBrains Mono Regular font file for the cover's text")
)

const (
	coverFrames = 80
	coverPitch  = 7
	coverWidth  = 1600
	coverHeight = 640
	coverRadius = 20
)

// coverBackground is GitHub's dark canvas, so the cover has no edge in the dark theme.
var coverBackground = color.RGBA{0x0d, 0x11, 0x17, 0xff}

// TestReadmeCover draws one turn of the splash's perimeter beside the wordmark, so the GIF loops without a seam.
func TestReadmeCover(t *testing.T) {
	if *readmeCover == "" {
		t.Skip("run scripts/render-cover.sh to draw the README cover")
	}
	data, err := os.ReadFile(*readmeCoverFont)
	if err != nil {
		t.Fatal(err)
	}
	ttf, err := opentype.Parse(data)
	if err != nil {
		t.Fatal(err)
	}
	face, err := opentype.NewFace(ttf, &opentype.FaceOptions{Size: 2 * coverPitch / 0.6, DPI: 72, Hinting: font.HintingNone})
	if err != nil {
		t.Fatal(err)
	}
	th := NewTheme(true, false)
	for i := range coverFrames {
		img := coverFrame(th, face, fastTurn*float64(i)/coverFrames)
		if err := writePNG(filepath.Join(*readmeCover, fmt.Sprintf("%03d.png", i)), img); err != nil {
			t.Fatal(err)
		}
	}
}

func coverFrame(th Theme, face font.Face, now float64) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, coverWidth, coverHeight))
	bg := coverBackground
	for i := 0; i < len(img.Pix); i += 4 {
		img.Pix[i], img.Pix[i+1], img.Pix[i+2], img.Pix[i+3] = bg.R, bg.G, bg.B, 0xff
	}
	const p = float64(coverPitch)
	px := wordmarkPixels("gatewatch")
	cols := len(px[0])
	artW, gap, markW := 67*p, 14*p, float64(2*cols)*p
	left := math.Round((coverWidth - artW - gap - markW) / 2)
	ox, oy := left-7*p, math.Round((coverHeight-64*p)/2)

	f := drawPerimeter(now, 40, 16, false)
	for cy := range f.h {
		for cx := range f.w {
			bits := f.bits[cy*f.w+cx]
			if bits == 0 {
				continue
			}
			c := rgba(paint(th, f.marks[cy*f.w+cx]))
			for dx := range 2 {
				for dy := range 4 {
					if bits&brailleBit[dx][dy] != 0 {
						disc(img, ox+(float64(cx*2+dx)+0.5)*p, oy+(float64(cy*4+dy)+0.5)*p, 0.34*p, c)
					}
				}
			}
		}
	}

	from, to := mix(fg(th.Accent), fg(th.Text), 0.55), mix(fg(th.Accent), fg(th.Rule), 0.25)
	mx, my := int(left+artW+gap), int(oy+32.5*p-12*p)
	for y, row := range px {
		for x, r := range row {
			if r != '#' {
				continue
			}
			c := rgba(mix(from, to, float64(x)/float64(cols-1)))
			for yy := range 2 * coverPitch {
				for xx := range 2 * coverPitch {
					img.SetRGBA(mx+x*2*coverPitch+xx, my+y*2*coverPitch+yy, c)
				}
			}
		}
	}
	cell := 4 * coverPitch
	m := face.Metrics()
	baseline := (fixed.I(cell)-m.Ascent-m.Descent)/2 + m.Ascent
	for row, line := range []struct {
		text string
		ink  color.Color
	}{{tagline, fg(th.Text)}, {DemoDeps().Version, fg(th.Muted)}} {
		d := font.Drawer{Dst: img, Src: image.NewUniform(line.ink), Face: face}
		d.Dot = fixed.Point26_6{X: fixed.I(mx), Y: fixed.I(my+(4+row)*cell) + baseline}
		d.DrawString(line.text)
	}
	roundCorners(img, coverRadius)
	return img
}

func roundCorners(img *image.RGBA, r int) {
	w, h := img.Rect.Dx(), img.Rect.Dy()
	for y := range r {
		for x := range r {
			if math.Hypot(float64(r-x)-0.5, float64(r-y)-0.5) <= float64(r) {
				continue
			}
			for _, p := range [][2]int{{x, y}, {w - 1 - x, y}, {x, h - 1 - y}, {w - 1 - x, h - 1 - y}} {
				img.SetRGBA(p[0], p[1], color.RGBA{})
			}
		}
	}
}

func disc(img *image.RGBA, cx, cy, r float64, c color.RGBA) {
	for y := int(cy - r - 1); y <= int(cy+r+1); y++ {
		for x := int(cx - r - 1); x <= int(cx+r+1); x++ {
			a := min(max(r+0.5-math.Hypot(float64(x)+0.5-cx, float64(y)+0.5-cy), 0), 1)
			if a == 0 || !(image.Point{x, y}.In(img.Rect)) {
				continue
			}
			d := img.RGBAAt(x, y)
			blend := func(s, d uint8) uint8 { return uint8(float64(s)*a + float64(d)*(1-a) + 0.5) }
			img.SetRGBA(x, y, color.RGBA{blend(c.R, d.R), blend(c.G, d.G), blend(c.B, d.B), 0xff})
		}
	}
}

func rgba(c color.Color) color.RGBA {
	r, g, b, _ := c.RGBA()
	return color.RGBA{uint8(r >> 8), uint8(g >> 8), uint8(b >> 8), 0xff}
}

func writePNG(path string, img image.Image) error {
	f, err := os.Create(filepath.Clean(path))
	if err != nil {
		return err
	}
	if err := png.Encode(f, img); err != nil {
		_ = f.Close()
		return err
	}
	return f.Close()
}
