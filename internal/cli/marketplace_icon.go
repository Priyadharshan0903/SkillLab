package cli

import (
	"bytes"
	"hash/fnv"
	"image"
	"image/color"
	"image/png"
	"math"
)

const iconSize = 512

// defaultIcon draws a plain icon for the marketplace: three stacked cards on a
// rounded square. The background colour comes from the plugin name, so two
// libraries don't look the same, and the same name always gives the same file.
func defaultIcon(name string) ([]byte, error) {
	hash := fnv.New32a()
	hash.Write([]byte(name))
	hue := float64(hash.Sum32()%360) / 360
	top, bottom := hsl(hue, 0.55, 0.52), hsl(math.Mod(hue+0.08, 1), 0.6, 0.38)

	img := image.NewNRGBA(image.Rect(0, 0, iconSize, iconSize))
	cards := []struct{ x, y, w, h, alpha float64 }{
		{150, 112, 260, 110, 0.55},
		{126, 192, 260, 110, 0.75},
		{102, 272, 260, 128, 1},
	}
	shade := func(x, y float64) (r, g, b float64, inside bool) {
		if roundedRect(x, y, 16, 16, iconSize-32, iconSize-32, 110) > 0 {
			return 0, 0, 0, false
		}
		r, g, b = mix(top, bottom, y/iconSize)
		for _, card := range cards {
			if roundedRect(x, y, card.x, card.y, card.w, card.h, 26) <= 0 {
				r, g, b = mixRGB(r, g, b, 1, 1, 1, card.alpha)
			}
		}
		return r, g, b, true
	}
	// nearEdge tells whether a pixel needs smoothing: only pixels that an
	// edge crosses are sampled several times.
	nearEdge := func(x, y float64) bool {
		if math.Abs(roundedRect(x, y, 16, 16, iconSize-32, iconSize-32, 110)) < 1.5 {
			return true
		}
		for _, card := range cards {
			if math.Abs(roundedRect(x, y, card.x, card.y, card.w, card.h, 26)) < 1.5 {
				return true
			}
		}
		return false
	}
	const samples = 3
	for py := range iconSize {
		for px := range iconSize {
			if !nearEdge(float64(px)+0.5, float64(py)+0.5) {
				if r, g, b, inside := shade(float64(px)+0.5, float64(py)+0.5); inside {
					img.SetNRGBA(px, py, color.NRGBA{to8(r), to8(g), to8(b), 255})
				}
				continue
			}
			var r, g, b, a float64
			for sy := range samples {
				for sx := range samples {
					cr, cg, cb, inside := shade(float64(px)+(float64(sx)+0.5)/samples, float64(py)+(float64(sy)+0.5)/samples)
					if inside {
						r, g, b, a = r+cr, g+cg, b+cb, a+1
					}
				}
			}
			if a == 0 {
				continue
			}
			n := float64(samples * samples)
			img.SetNRGBA(px, py, color.NRGBA{to8(r / a), to8(g / a), to8(b / a), to8(a / n)})
		}
	}
	var out bytes.Buffer
	err := png.Encode(&out, img)
	return out.Bytes(), err
}

// roundedRect is negative inside the rectangle and positive outside.
func roundedRect(x, y, left, top, width, height, radius float64) float64 {
	cx, cy := left+width/2, top+height/2
	dx := math.Abs(x-cx) - (width/2 - radius)
	dy := math.Abs(y-cy) - (height/2 - radius)
	outside := math.Hypot(math.Max(dx, 0), math.Max(dy, 0))
	return outside + math.Min(math.Max(dx, dy), 0) - radius
}

type rgb struct{ r, g, b float64 }

func hsl(h, s, l float64) rgb {
	channel := func(n float64) float64 {
		k := math.Mod(n+h*12, 12)
		return l - s*math.Min(l, 1-l)*math.Max(-1, math.Min(math.Min(k-3, 9-k), 1))
	}
	return rgb{channel(0), channel(8), channel(4)}
}

func mix(a, b rgb, t float64) (float64, float64, float64) {
	return a.r + (b.r-a.r)*t, a.g + (b.g-a.g)*t, a.b + (b.b-a.b)*t
}

func mixRGB(r, g, b, r2, g2, b2, t float64) (float64, float64, float64) {
	return r + (r2-r)*t, g + (g2-g)*t, b + (b2-b)*t
}

func to8(v float64) uint8 {
	return uint8(math.Round(math.Max(0, math.Min(1, v)) * 255))
}
