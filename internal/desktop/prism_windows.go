package desktop

import (
	"image"
	"image/color"
	"math"
)

func portalView(view string) bool { return view == "idle" || view == "token" || view == "starting" }
func (w *Window) prismOffset() float64 {
	if w.view == "idle" {
		return 36
	}
	return 0
}

func (w *Window) paintPrismBase(img *image.NRGBA, scale float64, theme dashboardColors) {
	if portalView(w.view) && !w.highContrast {
		name := "portal-light"
		if w.dark {
			name = "portal-dark"
		}
		const height = 240
		offset := w.prismOffset()
		if art, ok := w.artwork[name].(*image.NRGBA); ok {
			visualPaint(img, scale, visualRect{0, offset, 400, height}, func(x, y float64) color.NRGBA {
				return art.NRGBAAt(int(x*2), int((y-offset)*2))
			})
		}
	}
	name := "bifrost-template"
	size := int(math.Round(scale * 26))
	mark := w.artworkAt(name, size)
	visualPaint(img, scale, visualRect{28, 21, 26, 26}, func(x, y float64) color.NRGBA {
		c := mark.NRGBAAt(int((x-28)*scale), int((y-21)*scale))
		ink := theme.Accent
		if w.highContrast {
			ink = theme.Foreground
		}
		return visualNRGBA(ink, float64(c.A)/255)
	})
}

// Follow the fibers in scripts/brand.py. Paint only the moving highlights over the cached base.
func (w *Window) paintPrismMotion(img *image.NRGBA, scale float64, theme dashboardColors) {
	if w.highContrast || w.reducedMotion || w.noTransitions || !w.animation {
		return
	}
	if !portalView(w.view) {
		if w.view == "connected" && !w.statusStale && metric(w.activity()["count"]) > 0 {
			for _, row := range dashboardBridges {
				if w.status[row.Enabled()] == true {
					w.paintMarkShimmer(img, scale)
					break
				}
			}
		}
		return
	}
	ink := theme.Accent
	if w.dark {
		ink = 0xffffff
	}
	offset := w.prismOffset()
	const height = 240.
	for i, lane := range []float64{-.77, .32, -.25, .84, .04} {
		head := .95 - math.Mod(w.phase/3.6+float64(i)*.39, 1)*1.45
		for j := 0; j < 20; j++ {
			t := head + float64(j)*.007
			if t <= 0 || t >= .95 {
				continue
			}
			x, y := 200+lane*(6+252*t*t), 99+128*t
			fade := min(1, t*15, (.95-t)*7, y/10, (height-y)/10)
			if fade <= 0 {
				continue
			}
			y += offset
			alpha := fade * math.Pow(1-float64(j)/20, 2)
			visualPaint(img, scale, visualRect{x - 4, y - 4, 8, 8}, func(px, py float64) color.NRGBA {
				d2 := (x-px)*(x-px) + (y-py)*(y-py)
				return visualNRGBA(ink, alpha*(math.Exp(-d2/.85)+.13*math.Exp(-d2/6)))
			})
		}
	}
}

func (w *Window) paintMarkShimmer(img *image.NRGBA, scale float64) {
	t := math.Mod(w.phase, 3.6)
	if t >= 1.2 {
		return
	}
	mask := w.artworkAt("bifrost-template", int(math.Round(scale*26)))
	center := 54 - t*34
	visualPaint(img, scale, visualRect{28, 21, 26, 26}, func(x, y float64) color.NRGBA {
		a := mask.NRGBAAt(int((x-28)*scale), int((y-21)*scale)).A
		return visualNRGBA(0xffffff, .7*float64(a)/255*math.Exp(-(y-center)*(y-center)/12))
	})
}
