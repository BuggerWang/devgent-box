package main

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"math"
)

// buildTrayIconPNG renders a crisp 32x32 RGBA PNG icon matching the Devgent Box
// hexagonal BrandMark. Windows Vista+ accepts PNG bytes directly in CreateIconFromResourceEx.
func buildTrayIconPNG() []byte {
	const size = 32
	img := image.NewNRGBA(image.Rect(0, 0, size, size))

	// 1. Rounded-square gradient background (#0F172A -> #1E293B -> #2563EB)
	const radius = 7.5
	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			fx, fy := float64(x)+0.5, float64(y)+0.5
			alpha := roundedRectCoverage(fx, fy, 1, 1, size-2, size-2, radius)
			if alpha <= 0 {
				continue
			}
			t := (fx + fy) / (2 * size)
			r := lerpU8(15, 37, t)
			g := lerpU8(23, 99, t)
			b := lerpU8(42, 235, t)
			img.SetNRGBA(x, y, color.NRGBA{R: r, G: g, B: b, A: uint8(math.Round(alpha * 255))})
		}
	}

	// 2. Crisp white/cyan hexagon vertices (centered at 16,16, R=9.8)
	cx, cy, hr := 16.0, 16.0, 9.8
	hex := make([][2]float64, 6)
	for i := 0; i < 6; i++ {
		ang := -math.Pi/2 + float64(i)*math.Pi/3
		hex[i] = [2]float64{cx + hr*math.Cos(ang), cy + hr*math.Sin(ang)}
	}
	strokeCol := color.NRGBA{R: 224, G: 242, B: 254, A: 235}
	for i := 0; i < 6; i++ {
		a, b := hex[i], hex[(i+1)%6]
		drawThickLine(img, a[0], a[1], b[0], b[1], 1.55, strokeCol)
	}

	// 3. Inner 3 cube ribs connecting top, bottom-right, bottom-left to center
	ribCol := color.NRGBA{R: 186, G: 230, B: 253, A: 195}
	for _, idx := range []int{0, 2, 4} {
		drawThickLine(img, hex[idx][0], hex[idx][1], cx, cy, 1.35, ribCol)
	}

	// 4. Glowing cyan core + white highlight dot
	drawCircle(img, cx, cy, 3.6, color.NRGBA{R: 56, G: 189, B: 248, A: 255})
	drawCircle(img, cx, cy, 1.55, color.NRGBA{R: 255, G: 255, B: 255, A: 255})

	var buf bytes.Buffer
	_ = png.Encode(&buf, img)
	return buf.Bytes()
}

func lerpU8(a, b uint8, t float64) uint8 {
	if t < 0 {
		t = 0
	} else if t > 1 {
		t = 1
	}
	return uint8(math.Round(float64(a) + (float64(b)-float64(a))*t))
}

func roundedRectCoverage(px, py, rx, ry, rw, rh, rad float64) float64 {
	// Signed distance to rounded box
	cx, cy := rx+rw/2, ry+rh/2
	qx := math.Abs(px-cx) - (rw/2 - rad)
	qy := math.Abs(py-cy) - (rh/2 - rad)
	dx, dy := math.Max(qx, 0), math.Max(qy, 0)
	dist := math.Hypot(dx, dy) + math.Min(math.Max(qx, qy), 0) - rad
	if dist <= -0.5 {
		return 1
	}
	if dist >= 0.5 {
		return 0
	}
	return 0.5 - dist
}

func blendOver(dst, src color.NRGBA, cov float64) color.NRGBA {
	sa := (float64(src.A) / 255.0) * cov
	if sa <= 0 {
		return dst
	}
	da := float64(dst.A) / 255.0
	oa := sa + da*(1-sa)
	if oa <= 0 {
		return color.NRGBA{}
	}
	blend := func(sc, dc uint8) uint8 {
		return uint8(math.Round((float64(sc)*sa + float64(dc)*da*(1-sa)) / oa))
	}
	return color.NRGBA{
		R: blend(src.R, dst.R),
		G: blend(src.G, dst.G),
		B: blend(src.B, dst.B),
		A: uint8(math.Round(oa * 255)),
	}
}

func drawCircle(img *image.NRGBA, cx, cy, rad float64, col color.NRGBA) {
	b := img.Bounds()
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			d := math.Hypot(float64(x)+0.5-cx, float64(y)+0.5-cy) - rad
			if d < 0.7 {
				cov := math.Max(0, math.Min(1, 0.7-d))
				img.SetNRGBA(x, y, blendOver(img.NRGBAAt(x, y), col, cov))
			}
		}
	}
}

func drawThickLine(img *image.NRGBA, x1, y1, x2, y2, width float64, col color.NRGBA) {
	half := width / 2.0
	dx, dy := x2-x1, y2-y1
	lenSq := dx*dx + dy*dy
	if lenSq == 0 {
		return
	}
	b := img.Bounds()
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			px, py := float64(x)+0.5, float64(y)+0.5
			t := ((px-x1)*dx + (py-y1)*dy) / lenSq
			if t < 0 {
				t = 0
			} else if t > 1 {
				t = 1
			}
			dist := math.Hypot(px-(x1+t*dx), py-(y1+t*dy)) - half
			if dist < 0.7 {
				cov := math.Max(0, math.Min(1, 0.7-dist))
				img.SetNRGBA(x, y, blendOver(img.NRGBAAt(x, y), col, cov))
			}
		}
	}
}
