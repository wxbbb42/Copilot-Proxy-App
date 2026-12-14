package desktop

// Bifröst keeps the compact native layout and animation curves of the original
// dashboard. Windows composites the new palette into an opaque GDI surface.
import (
	"image"
	"image/color"
	"math"
	"sync"
)

type visualColor struct {
	RGB uint32
	A   float64
}
type visualRect struct{ X, Y, W, H float64 }
type dashboardColors struct {
	Base, Foreground, Muted, Accent, Secondary, Danger, Toggle, ToggleBorder, On, Dot, DotGray, BadgeText                                                 uint32
	Card, Panel, PanelBorder, Button, ButtonBorder, ButtonHover, HoverBorder, Code, CodeBorder, Tile, TileBorder, Badge, BadgeBorder, OnShadow, DotShadow visualColor
}

func dashboardTheme(dark bool) dashboardColors {
	if dark {
		return dashboardColors{
			Base: 0x100e0d, Foreground: 0xfff7eb, Muted: 0xbfb3a5, Accent: 0xffd28b, Secondary: 0xe69b54, Danger: 0xff9486, Toggle: 0x312b26, ToggleBorder: 0x5b4a3b, On: 0xf5ba6d, Dot: 0xffd28b, DotGray: 0x766b61, BadgeText: 0xffd28b,
			Card: visualColor{0x100e0d, .85}, Panel: visualColor{0x312b26, .85}, PanelBorder: visualColor{0x5b4a3b, .5}, Button: visualColor{0x312b26, .8}, ButtonBorder: visualColor{0x5b4a3b, .8}, ButtonHover: visualColor{0x5b4a3b, .8}, HoverBorder: visualColor{0xffd28b, .3}, Code: visualColor{0x191512, .8}, CodeBorder: visualColor{0x5b4a3b, .6}, Tile: visualColor{0x3e352e, .55}, TileBorder: visualColor{0x675848, .5}, Badge: visualColor{0xffd28b, .1}, BadgeBorder: visualColor{0xffd28b, .2}, OnShadow: visualColor{0xf5ba6d, .25}, DotShadow: visualColor{0xffd28b, .35},
		}
	}
	return dashboardColors{
		Base: 0xfaf6ef, Foreground: 0x2a1c14, Muted: 0x706052, Accent: 0x884914, Secondary: 0x9e5720, Danger: 0xb13527, Toggle: 0xe2d9cc, ToggleBorder: 0xa99b8c, On: 0x995312, Dot: 0xab621b, DotGray: 0xa99b8c, BadgeText: 0x814410,
		Card: visualColor{0xffffff, .9}, Panel: visualColor{0xf6ecdc, .6}, PanelBorder: visualColor{0x906137, .12}, Button: visualColor{0xffffff, .9}, ButtonBorder: visualColor{0x906137, .25}, ButtonHover: visualColor{0xf6ecdc, .9}, HoverBorder: visualColor{0xa86220, .5}, Code: visualColor{0xf6ecdc, .8}, CodeBorder: visualColor{0x906137, .15}, Tile: visualColor{0xffffff, .9}, TileBorder: visualColor{0x906137, .15}, Badge: visualColor{0xa86220, .1}, BadgeBorder: visualColor{0xa86220, .25}, OnShadow: visualColor{0x995312, .3}, DotShadow: visualColor{0xab621b, .4},
	}
}
func visualMix(a, b uint32, t float64) uint32 {
	t = max(0, min(1, t))
	var rgb uint32
	for shift := uint(0); shift < 24; shift += 8 {
		rgb |= uint32(math.Round(float64((a>>shift)&255)*(1-t)+float64((b>>shift)&255)*t)) << shift
	}
	return rgb
}
func visualNRGBA(rgb uint32, a float64) color.NRGBA {
	return color.NRGBA{uint8(rgb >> 16), uint8(rgb >> 8), uint8(rgb), uint8(math.Round(max(0, min(1, a)) * 255))}
}
func visualRGB(c color.NRGBA) uint32 { return uint32(c.R)<<16 | uint32(c.G)<<8 | uint32(c.B) }
func visualOver(dst, src color.NRGBA) color.NRGBA {
	a := float64(src.A) / 255
	b := float64(dst.A) / 255
	out := a + b*(1-a)
	if out == 0 {
		return color.NRGBA{}
	}
	channel := func(x, y uint8) uint8 { return uint8(math.Round((float64(y)*a + float64(x)*b*(1-a)) / out)) }
	return color.NRGBA{channel(dst.R, src.R), channel(dst.G, src.G), channel(dst.B, src.B), uint8(math.Round(out * 255))}
}

func dashboardPanelTop(index int, usage bool) float64 {
	return 165 + 52*float64(index)
}
func dashboardPulse(seconds float64) float64 {
	t := math.Mod(seconds, 2)
	if t < 0 {
		t += 2
	}
	if t <= 1 {
		return 1 - .5*dashboardBezier(t, .42, 0, .58, 1)
	}
	return .5 + .5*dashboardBezier(t-1, .42, 0, .58, 1)
}
func dashboardEase(t float64) float64 {
	return dashboardBezier(t, .25, .1, .25, 1)
}
func dashboardBezier(t, x1, y1, x2, y2 float64) float64 {
	// CSS ease: cubic-bezier(.25,.1,.25,1), inverted in x.
	t = max(0, min(1, t))
	lo, hi := 0.0, 1.0
	for i := 0; i < 24; i++ {
		u := (lo + hi) / 2
		x := 3*(1-u)*(1-u)*u*x1 + 3*(1-u)*u*u*x2 + u*u*u
		if x < t {
			lo = u
		} else {
			hi = u
		}
	}
	u := (lo + hi) / 2
	return 3*(1-u)*(1-u)*u*y1 + 3*(1-u)*u*u*y2 + u*u*u
}

// Antialiased, alpha-composited rounded rectangles and CSS box-shadow masks.
// Rectangles use logical coordinates; rasterization happens at actual DPI.
func visualDistance(x, y float64, r visualRect, radius float64) float64 {
	radius = min(radius, min(r.W, r.H)/2)
	qx := math.Abs(x-r.X-r.W/2) - (r.W/2 - radius)
	qy := math.Abs(y-r.Y-r.H/2) - (r.H/2 - radius)
	return math.Hypot(max(qx, 0), max(qy, 0)) + min(max(qx, qy), 0) - radius
}
func visualPaint(img *image.NRGBA, scale float64, bounds visualRect, pixel func(float64, float64) color.NRGBA) {
	x0, y0 := max(0, int(math.Floor(bounds.X*scale))), max(0, int(math.Floor(bounds.Y*scale)))
	x1, y1 := min(img.Bounds().Dx(), int(math.Ceil((bounds.X+bounds.W)*scale))), min(img.Bounds().Dy(), int(math.Ceil((bounds.Y+bounds.H)*scale)))
	for y := y0; y < y1; y++ {
		for x := x0; x < x1; x++ {
			src := pixel((float64(x)+.5)/scale, (float64(y)+.5)/scale)
			if src.A != 0 {
				img.SetNRGBA(x, y, visualOver(img.NRGBAAt(x, y), src))
			}
		}
	}
}
func visualRound(img *image.NRGBA, scale float64, r visualRect, radius float64, fill, border visualColor) {
	visualRoundOpacity(img, scale, r, radius, fill, border, 1)
}
func visualRoundOpacity(img *image.NRGBA, scale float64, r visualRect, radius float64, fill, border visualColor, opacity float64) {
	inner := visualRect{r.X + 1, r.Y + 1, r.W - 2, r.H - 2}
	visualPaint(img, scale, r, func(x, y float64) color.NRGBA {
		outer := max(0, min(1, .5-visualDistance(x, y, r, radius)*scale))
		inside := max(0, min(1, .5-visualDistance(x, y, inner, max(0, radius-1))*scale))
		pixel := visualOver(visualNRGBA(fill.RGB, fill.A*outer), visualNRGBA(border.RGB, border.A*max(0, outer-inside)))
		pixel.A = uint8(math.Round(float64(pixel.A) * opacity))
		return pixel
	})
}
func visualGroup(img *image.NRGBA, scale float64, bounds visualRect, opacity float64, draw func()) {
	if opacity >= 1 {
		draw()
		return
	}
	x0, y0 := max(0, int(math.Floor(bounds.X*scale))), max(0, int(math.Floor(bounds.Y*scale)))
	x1, y1 := min(img.Bounds().Dx(), int(math.Ceil((bounds.X+bounds.W)*scale))), min(img.Bounds().Dy(), int(math.Ceil((bounds.Y+bounds.H)*scale)))
	before := make([]color.NRGBA, max(0, x1-x0)*max(0, y1-y0))
	for y := y0; y < y1; y++ {
		for x := x0; x < x1; x++ {
			before[(y-y0)*(x1-x0)+x-x0] = img.NRGBAAt(x, y)
		}
	}
	draw()
	for y := y0; y < y1; y++ {
		for x := x0; x < x1; x++ {
			a, b := before[(y-y0)*(x1-x0)+x-x0], img.NRGBAAt(x, y)
			alpha := float64(a.A)*(1-opacity) + float64(b.A)*opacity
			pixel := color.NRGBA{}
			if alpha > 0 {
				mix := func(left, right uint8) uint8 {
					return uint8(math.Round((float64(left)*float64(a.A)*(1-opacity) + float64(right)*float64(b.A)*opacity) / alpha))
				}
				pixel = color.NRGBA{mix(a.R, b.R), mix(a.G, b.G), mix(a.B, b.B), uint8(math.Round(alpha))}
			}
			img.SetNRGBA(x, y, pixel)
		}
	}
}

type shadowMaskKey struct{ Width, Height, Radius, Blur, DPI int }
type nativeShadowMask struct {
	width, height int
	alpha         []float32
}

var nativeShadowCache = struct {
	sync.Mutex
	masks map[shadowMaskKey]*nativeShadowMask
	order []shadowMaskKey
}{masks: map[shadowMaskKey]*nativeShadowMask{}}

func gaussianShadowMask(key shadowMaskKey) *nativeShadowMask {
	nativeShadowCache.Lock()
	cached := nativeShadowCache.masks[key]
	nativeShadowCache.Unlock()
	if cached != nil {
		return cached
	}
	sigma := max(.5, float64(key.Blur)/2)
	pad := int(math.Ceil(sigma * 3))
	width, height := key.Width+pad*2, key.Height+pad*2
	raw, pass := make([]float32, width*height), make([]float32, width*height)
	r := visualRect{float64(pad), float64(pad), float64(key.Width), float64(key.Height)}
	for y := pad; y < pad+key.Height; y++ {
		for x := pad; x < pad+key.Width; x++ {
			raw[y*width+x] = float32(max(0, min(1, .5-visualDistance(float64(x)+.5, float64(y)+.5, r, float64(key.Radius)))))
		}
	}
	kernel := make([]float64, pad*2+1)
	sum := 0.0
	for i := range kernel {
		d := float64(i - pad)
		kernel[i] = math.Exp(-d * d / (2 * sigma * sigma))
		sum += kernel[i]
	}
	for i := range kernel {
		kernel[i] /= sum
	}
	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			v := 0.0
			for k, w := range kernel {
				column := x + k - pad
				if column >= 0 && column < width {
					v += float64(raw[y*width+column]) * w
				}
			}
			pass[y*width+x] = float32(v)
		}
	}
	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			v := 0.0
			for k, w := range kernel {
				row := y + k - pad
				if row >= 0 && row < height {
					v += float64(pass[row*width+x]) * w
				}
			}
			raw[y*width+x] = float32(v)
		}
	}
	mask := &nativeShadowMask{width, height, raw}
	nativeShadowCache.Lock()
	defer nativeShadowCache.Unlock()
	if existing := nativeShadowCache.masks[key]; existing != nil {
		return existing
	}
	// Geometry is quantized to device pixels. Opacity, colour, press phase and
	// location never enter the key, and the FIFO cap prevents long-lived growth.
	if len(nativeShadowCache.order) >= 64 {
		delete(nativeShadowCache.masks, nativeShadowCache.order[0])
		nativeShadowCache.order = nativeShadowCache.order[1:]
	}
	nativeShadowCache.order = append(nativeShadowCache.order, key)
	nativeShadowCache.masks[key] = mask
	return mask
}
func visualShadow(img *image.NRGBA, scale float64, r visualRect, radius, blur, dy float64, c visualColor) {
	if c.A <= 0 || r.W <= 0 || r.H <= 0 {
		return
	}
	key := shadowMaskKey{max(1, int(math.Round(r.W*scale))), max(1, int(math.Round(r.H*scale))), max(0, int(math.Round(radius*scale))), max(1, int(math.Round(blur*scale))), int(math.Round(scale * 96))}
	mask := gaussianShadowMask(key)
	width, height := float64(mask.width)/scale, float64(mask.height)/scale
	bounds := visualRect{r.X + (r.W-width)/2, r.Y + dy + (r.H-height)/2, width, height}
	sample := func(x, y int) float64 {
		if x < 0 || y < 0 || x >= mask.width || y >= mask.height {
			return 0
		}
		return float64(mask.alpha[y*mask.width+x])
	}
	visualPaint(img, scale, bounds, func(x, y float64) color.NRGBA {
		u, v := (x-bounds.X)*scale-.5, (y-bounds.Y)*scale-.5
		x0, y0 := int(math.Floor(u)), int(math.Floor(v))
		fx, fy := u-float64(x0), v-float64(y0)
		alpha := (sample(x0, y0)*(1-fx)+sample(x0+1, y0)*fx)*(1-fy) + (sample(x0, y0+1)*(1-fx)+sample(x0+1, y0+1)*fx)*fy
		return visualNRGBA(c.RGB, c.A*alpha)
	})
}
