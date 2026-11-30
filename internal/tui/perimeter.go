package tui

import (
	"image/color"
	"math"
	"strings"

	"charm.land/lipgloss/v2"
)

type tone uint8

const (
	toneNone tone = iota
	toneAxis
	toneRing
	toneEdge
	toneTrail
	toneBeam
	toneAttempt
	toneCore
	toneIntruder
	toneServer
)

type mark struct {
	tone  tone
	level float64
}

type perimeterFrame struct {
	w, h  int
	bits  []uint8
	marks []mark
}

type attempt struct{ angle, ring float64 }

var attempts = []attempt{
	{-2.70, 1},
	{-2.20, 1},
	{2.86, 0.74},
	{-1.95, 0.74},
	{2.05, 1},
	{-0.95, 1},
	{0.45, 1},
	{-0.28, 0.74},
	{2.42, 0.74},
	{1.05, 1},
	{1.62, 0.74},
}

const (
	intruderAngle = -1.12
	intruderRing  = 0.6
	trailArc      = 1.1
	fastTurn      = 4.0
	calmTurn      = 10.0
)

var bayer = [4][4]float64{{0, 8, 2, 10}, {12, 4, 14, 6}, {3, 11, 1, 9}, {15, 7, 13, 5}}

var brailleBit = [2][4]uint8{{0x01, 0x02, 0x04, 0x40}, {0x08, 0x10, 0x20, 0x80}}

func (f *perimeterFrame) set(x, y int, tn tone, level float64) {
	if x < 0 || y < 0 || x >= f.w*2 || y >= f.h*4 {
		return
	}
	i := (y/4)*f.w + x/2
	f.bits[i] |= brailleBit[x%2][y%4]
	if m := f.marks[i]; tn > m.tone || (tn == m.tone && level > m.level) {
		f.marks[i] = mark{tn, level}
	}
}

func (f *perimeterFrame) circle(cx, cy, r float64, tn tone, dotted bool, level func(float64) float64) {
	if r <= 0 {
		return
	}
	step := 0.5 / r
	for a := 0.0; a < 2*math.Pi; a += step {
		if dotted && int(a*r)%2 == 1 {
			continue
		}
		f.set(int(math.Round(cx+r*math.Cos(a))), int(math.Round(cy+r*math.Sin(a))), tn, level(a))
	}
}

func wrapAngle(a float64) float64 {
	a = math.Mod(a, 2*math.Pi)
	if a < 0 {
		a += 2 * math.Pi
	}
	return a
}

// drawPerimeter renders the perimeter at time t (seconds) into a w by h cell grid; calm turns slowly and pulses green.
func drawPerimeter(t float64, w, h int, calm bool) perimeterFrame {
	f := perimeterFrame{w: w, h: h, bits: make([]uint8, w*h), marks: make([]mark, w*h)}
	turn := fastTurn
	if calm {
		turn = calmTurn
	}
	omega := 2 * math.Pi / turn
	theta := wrapAngle(t * omega)
	cx, cy := float64(w), float64(h*2)
	radius := min(cx, cy) - 1
	box := max(2, math.Round(radius*0.16))
	inner := box + 2
	behind := func(a float64) float64 { return wrapAngle(theta - a) }
	glow := func(a float64) float64 { return max(0, 1-behind(a)/trailArc) }

	for x := 0; x < w*2; x += 2 {
		if d := math.Abs(float64(x) - cx); d > inner && d <= radius+2 {
			f.set(x, int(cy), toneAxis, 0)
		}
	}
	for y := 0; y < h*4; y += 2 {
		if d := math.Abs(float64(y) - cy); d > inner && d <= radius+2 {
			f.set(int(cx), y, toneAxis, 0)
		}
	}
	f.circle(cx, cy, radius, toneEdge, false, glow)
	f.circle(cx, cy, radius*0.74, toneRing, false, glow)
	f.circle(cx, cy, radius*0.48, toneRing, true, glow)

	for y := 0; y < h*4; y++ {
		for x := 0; x < w*2; x++ {
			dx, dy := float64(x)-cx, float64(y)-cy
			r := math.Hypot(dx, dy)
			if r <= inner || r > radius-0.5 {
				continue
			}
			lv := 1 - behind(math.Atan2(dy, dx))/trailArc
			if lv > 0 && math.Pow(lv, 1.6)*0.95*16 > bayer[y%4][x%4] {
				f.set(x, y, toneTrail, lv)
			}
		}
	}
	nx, ny := -math.Sin(theta)*0.6, math.Cos(theta)*0.6
	for s := inner; s <= radius; s += 0.5 {
		bx, by := cx+s*math.Cos(theta), cy+s*math.Sin(theta)
		f.set(int(math.Round(bx)), int(math.Round(by)), toneBeam, 1)
		f.set(int(math.Round(bx-nx)), int(math.Round(by-ny)), toneBeam, 1)
	}

	for _, at := range attempts {
		ax := int(math.Round(cx + radius*at.ring*math.Cos(at.angle)))
		ay := int(math.Round(cy + radius*at.ring*math.Sin(at.angle)))
		lv := math.Exp(-behind(at.angle) / omega / 1.6)
		for _, d := range [][2]int{{0, 0}, {1, 0}, {0, 1}, {1, 1}} {
			f.set(ax+d[0], ay+d[1], toneAttempt, lv)
		}
	}

	if calm {
		phase := math.Mod(t, 2.6) / 2.6
		f.circle(cx, cy, box+1+phase*radius*0.32, toneCore, false, func(float64) float64 { return 1 - phase })
	} else {
		ix := cx + radius*intruderRing*math.Cos(intruderAngle)
		iy := cy + radius*intruderRing*math.Sin(intruderAngle)
		age := behind(intruderAngle) / omega
		lv := math.Exp(-age / 1.2)
		for dy := -1; dy <= 2; dy++ {
			for dx := -1; dx <= 2; dx++ {
				f.set(int(math.Round(ix))+dx, int(math.Round(iy))+dy, toneIntruder, lv)
			}
		}
		if age < 1.4 {
			f.circle(ix+0.5, iy+0.5, 3+age*5, toneIntruder, false, func(float64) float64 { return 0.9 * (1 - age/1.4) })
		}
	}

	pulse := 0.0
	if calm {
		pulse = 0.5 + 0.5*math.Cos(2*math.Pi*t/2.6)
	}
	x0, x1, y0, y1 := int(cx-box), int(cx+box)-1, int(cy-box), int(cy+box)-1
	for x := x0; x <= x1; x++ {
		for y := y0; y <= y1; y++ {
			edge := x == x0 || x == x1 || y == y0 || y == y1
			corner := (x == x0 || x == x1) && (y == y0 || y == y1)
			stripe := x > x0+1 && x < x1-1 && (y-y0)%2 == 0 && y > y0 && y < y1
			if (edge && !corner) || stripe {
				f.set(x, y, toneServer, pulse)
			}
		}
	}
	return f
}

func (f perimeterFrame) rows() []string {
	out := make([]string, f.h)
	for y := range f.h {
		var b strings.Builder
		for x := range f.w {
			if bits := f.bits[y*f.w+x]; bits == 0 {
				b.WriteRune(' ')
			} else {
				b.WriteRune(0x2800 + rune(bits))
			}
		}
		out[y] = b.String()
	}
	return out
}

func (f perimeterFrame) render(t Theme, plain bool) string {
	rows := f.rows()
	if plain {
		return strings.Join(rows, "\n")
	}
	out := make([]string, f.h)
	for y, row := range rows {
		var b strings.Builder
		runes := []rune(row)
		for x, r := range runes {
			m := f.marks[y*f.w+x]
			if m.tone == toneNone {
				b.WriteRune(r)
				continue
			}
			b.WriteString(lipgloss.NewStyle().Foreground(paint(t, m)).Render(string(r)))
		}
		out[y] = b.String()
	}
	return strings.Join(out, "\n")
}

func paint(t Theme, m mark) color.Color {
	rule, muted, text := fg(t.Rule), fg(t.Muted), fg(t.Text)
	accent := fg(t.Accent)
	switch m.tone {
	case toneAxis:
		return rule
	case toneRing:
		return mix(mix(rule, muted, 0.5), accent, m.level*0.85)
	case toneEdge:
		return mix(mix(rule, muted, 0.8), accent, m.level)
	case toneTrail:
		return mix(mix(rule, accent, 0.35), accent, m.level)
	case toneBeam:
		return mix(accent, text, 0.3)
	case toneAttempt:
		return mix(muted, text, m.level)
	case toneCore:
		return mix(rule, fg(t.Success), m.level)
	case toneIntruder:
		danger := fg(t.Danger)
		return mix(danger, mix(danger, text, 0.35), m.level)
	case toneServer:
		return mix(text, fg(t.Success), m.level)
	}
	return text
}
