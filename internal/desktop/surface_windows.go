//go:build windows

package desktop

import (
	"image"
	"image/color"
	"math"
	"time"
	"unsafe"
)

func (w *Window) visualBounds(id int) visualRect {
	for _, c := range w.controls {
		if c.id == id {
			return visualRect{float64(c.x), float64(c.y), float64(c.w), float64(c.h)}
		}
	}
	return visualRect{}
}
func (w *Window) visualTheme() dashboardColors {
	c := windowsSolidTheme(w.dark)
	if !w.highContrast {
		return c
	}
	p := w.palette
	c.Base, c.Foreground, c.Muted, c.Accent, c.Secondary, c.Danger = p.background, p.text, p.text, p.accent, p.accent, p.text
	c.Toggle, c.ToggleBorder, c.On, c.Dot, c.DotGray, c.BadgeText = p.button, p.text, p.on, p.text, p.text, p.text
	c.Card = visualColor{p.background, 1}
	c.Panel = visualColor{p.background, 1}
	c.PanelBorder = visualColor{p.text, 1}
	c.Button = visualColor{p.button, 1}
	c.ButtonBorder = visualColor{p.text, 1}
	c.ButtonHover = visualColor{p.button, 1}
	c.HoverBorder = visualColor{p.accent, 1}
	c.Code = visualColor{p.input, 1}
	c.CodeBorder = visualColor{p.text, 1}
	c.Tile = visualColor{p.button, 1}
	c.TileBorder = visualColor{p.text, 1}
	c.Badge = visualColor{p.background, 1}
	c.BadgeBorder = visualColor{p.text, 1}
	c.OnShadow, c.DotShadow = visualColor{}, visualColor{}
	return c
}

func windowsSolidTheme(dark bool) dashboardColors {
	c := dashboardTheme(dark)
	if !dark {
		// The translucent reference surface lifted the light danger colour.
		// Use the opaque Windows equivalent so row errors retain 4.5:1 contrast.
		c.Danger = 0xb91c1c
	}
	// Keep the control backgrounds opaque over the prismatic canvas.
	base := c.Base
	var panel, tile uint32
	if dark {
		panel, tile = 0x191b20, 0x1c1e23
	} else {
		panel, tile = 0xffffff, 0xeff1f4
	}
	c.Base = base
	c.Card = visualColor{base, 1}
	c.Panel = visualColor{panel, 1}
	c.Button = visualColor{visualMix(base, c.Button.RGB, c.Button.A), 1}
	c.ButtonHover = visualColor{visualMix(base, c.ButtonHover.RGB, c.ButtonHover.A), 1}
	c.Code = visualColor{visualMix(base, c.Code.RGB, c.Code.A), 1}
	c.Tile = visualColor{tile, 1}
	return c
}

func deviceSpinnerTheta(x, y, pageOffset, phase float64) float64 {
	angle := math.Mod(phase/.7, 1) * 2 * math.Pi
	theta := math.Atan2(y-362-pageOffset, x-39) - angle
	for theta < 0 {
		theta += 2 * math.Pi
	}
	return theta
}
func (w *Window) hoverAmount(id int) float64 {
	for _, c := range w.controls {
		if c.id == id {
			if w.noTransitions || w.reducedMotion {
				if c.hover {
					return 1
				}
				return 0
			}
			progress := dashboardEase(time.Since(c.hoverAt).Seconds() / .15)
			if c.hover {
				return c.hoverFrom + (1-c.hoverFrom)*progress
			}
			return c.hoverFrom * (1 - progress)
		}
	}
	return 0
}
func (w *Window) pressAmount(id int) float64 {
	for _, c := range w.controls {
		if c.id == id {
			if w.noTransitions || w.reducedMotion {
				if c.pressed {
					return 1
				}
				return 0
			}
			duration := .15
			if c.pressed {
				duration = .11
			}
			progress := dashboardEase(time.Since(c.pressAt).Seconds() / duration)
			if c.pressed {
				return c.pressFrom + (1-c.pressFrom)*progress
			}
			return c.pressFrom * (1 - progress)
		}
	}
	return 0
}
func (w *Window) pressedBounds(id int) visualRect {
	r := w.visualBounds(id)
	s := 1 - .03*w.pressAmount(id)
	return visualRect{r.X + r.W*(1-s)/2, r.Y + r.H*(1-s)/2, r.W * s, r.H * s}
}
func (w *Window) pageOpacity() float64 {
	if w.noTransitions || w.reducedMotion || w.pageAt.IsZero() {
		return 1
	}
	return dashboardEase(time.Since(w.pageAt).Seconds() / .18)
}
func (w *Window) pageOffset() int { return int(math.Round(8 * (1 - w.pageOpacity()))) }
func (w *Window) usageFill() float64 {
	if w.noTransitions || w.reducedMotion || w.usageAt.IsZero() {
		return w.usageTarget
	}
	progress := dashboardBezier(time.Since(w.usageAt).Seconds()/.6, .4, 0, .2, 1)
	return w.usageFrom + (w.usageTarget-w.usageFrom)*progress
}
func (w *Window) rebuildSurface() {
	if w.surface != nil {
		return
	}
	if w.staticSurface != nil && !w.visualMoving() {
		img := image.NewNRGBA(w.staticSurface.Bounds())
		copy(img.Pix, w.staticSurface.Pix)
		_, _, usage := w.usage()
		w.paintDynamicSurface(img, float64(w.dpi)/96, w.visualTheme(), usage)
		w.surface = img
		return
	}
	scale := float64(w.dpi) / 96
	img := image.NewNRGBA(image.Rect(0, 0, 400*w.dpi/96, dashboardHeight*w.dpi/96))
	theme := w.visualTheme()
	background := theme.Base
	if w.highContrast {
		background = w.palette.background
	}
	bg := visualNRGBA(background, 1)
	for y := 0; y < img.Bounds().Dy(); y++ {
		for x := 0; x < img.Bounds().Dx(); x++ {
			img.SetNRGBA(x, y, bg)
		}
	}
	round := func(r visualRect, radius float64, fill, border visualColor) {
		visualRound(img, scale, r, radius, fill, border)
	}
	button := func(id int, radius float64, fill, border visualColor) {
		bounds := w.visualBounds(id)
		if id == idConnect || id == idLogin {
			bounds = w.pressedBounds(id)
		}
		hover := w.hoverAmount(id)
		if id == idConnect || id == idLogin || id == idDone {
			ink := visualMix(theme.Foreground, theme.Base, .12*hover)
			fill, border = visualColor{ink, 1}, visualColor{ink, 1}
		} else if id != idDone && id != idInsightsDone && hover > 0 && proc("IsWindowEnabled", w.control(id)) != 0 {
			fill = visualColor{visualMix(fill.RGB, theme.ButtonHover.RGB, hover), fill.A + (theme.ButtonHover.A-fill.A)*hover}
			border = visualColor{visualMix(border.RGB, theme.HoverBorder.RGB, hover), border.A + (theme.HoverBorder.A-border.A)*hover}
			if !w.highContrast && id != idCopy {
				visualShadow(img, scale, bounds, radius, 20, 0, visualColor{theme.Accent, .1 * hover})
			}
		}
		if id == idCopy {
			if _, copied := copyButtonFeedback(w.copiedUntil, time.Now()); copied {
				border = visualColor{theme.Dot, 1}
			}
		}
		opacity := 1.0
		if proc("IsWindowEnabled", w.control(id)) == 0 {
			opacity = .45
		}
		visualRoundOpacity(img, scale, bounds, radius, fill, border, opacity)
	}
	w.paintPrismBase(img, scale, theme)
	if w.waitingToQuit {
		button(idCancelWait, 8, theme.Button, theme.ButtonBorder)
	}
	if r := w.visualBounds(idMore); r.W > 0 {
		round(r, 16, visualColor{theme.ButtonHover.RGB, w.hoverAmount(idMore)}, visualColor{})
	}
	if w.view == "connected" {
		if w.highContrast {
			round(w.visualBounds(idRefreshModels), 8, theme.Button, theme.CodeBorder)
		} else {
			round(w.visualBounds(idRefreshModels), 16, visualColor{theme.ButtonHover.RGB, w.hoverAmount(idRefreshModels)}, visualColor{})
		}
	}
	if w.view == "connected" {
		if w.highContrast {
			round(w.visualBounds(idInsights), 8, theme.Button, theme.CodeBorder)
		} else {
			round(w.visualBounds(idInsights), 16, visualColor{theme.ButtonHover.RGB, w.hoverAmount(idInsights)}, visualColor{})
		}
	}
	themeHover := w.hoverAmount(idTheme)
	if w.highContrast {
		round(w.visualBounds(idTheme), 8, theme.Button, theme.CodeBorder)
	} else {
		round(w.visualBounds(idTheme), 16, visualColor{theme.ButtonHover.RGB, themeHover}, visualColor{})
	}
	_, _, usage := w.usage()
	base := img
	if w.view == "connected" || w.view == "device" {
		img = image.NewNRGBA(base.Bounds())
	}
	pageOffset := float64(w.pageOffset())
	switch w.view {
	case "connected":
		hover := w.hoverAmount(idDisconnect)
		disconnectOpacity := 1.0
		if proc("IsWindowEnabled", w.control(idDisconnect)) == 0 {
			disconnectOpacity = .45
		}
		disconnectFill, disconnectBorder := disconnectAlphas(hover, w.highContrast)
		visualRoundOpacity(img, scale, w.pressedBounds(idDisconnect), 8, visualColor{theme.Danger, disconnectFill}, visualColor{theme.Danger, disconnectBorder}, disconnectOpacity)
		divider := visualColor{0xe1e4e8, 1}
		if w.dark {
			divider.RGB = 0x2b2e35
		}
		if w.highContrast {
			divider.RGB = theme.Foreground
			round(visualRect{32, 165 + pageOffset, 336, 260}, 8, theme.Panel, theme.PanelBorder)
		}
		for i := 1; i < len(dashboardBridges); i++ {
			y := 165 + 52*float64(i) + pageOffset
			visualPaint(img, scale, visualRect{76, y, 292, 1}, func(x, y float64) color.NRGBA {
				return visualNRGBA(divider.RGB, divider.A)
			})
		}
		for i, id := range []int{idClaude, idCodex, idGrok, idAntigravity, idWorkBuddy} {
			openID := []int{idOpenClaude, idOpenCodex, idOpenGrok, idOpenAntigravity, idOpenWorkBuddy}[i]
			icon := w.visualBounds(openID)
			hover := w.hoverAmount(openID)
			if proc("IsWindowEnabled", w.control(openID)) == 0 {
				hover = 0
			}
			border := visualColor{visualMix(theme.TileBorder.RGB, theme.HoverBorder.RGB, hover), theme.TileBorder.A + (theme.HoverBorder.A-theme.TileBorder.A)*hover}
			if openID != idOpenWorkBuddy && !w.highContrast {
				border.A *= hover
			}
			if w.launchErrorID == openID {
				border = visualColor{theme.Danger, 1}
			}
			iconOpacity := 1.0
			if w.busy && w.pendingLaunchID == openID {
				iconOpacity = .65
			}
			visualGroup(img, scale, visualRect{icon.X - 30, icon.Y - 30, icon.W + 60, icon.H + 60}, iconOpacity, func() {
				if !w.highContrast {
					visualShadow(img, scale, icon, 8, 20, 0, visualColor{0xf6cd79, .16 * hover})
				}
				tile := theme.ButtonHover
				tile.A = hover
				if w.highContrast {
					tile = theme.Tile
				}
				round(icon, 8, tile, border)
			})
			field := []string{"claudeEnabled", "codexEnabled", "grokEnabled", "antigravityEnabled", "workbuddyEnabled"}[i]
			on := w.status[field] == true
			amount := w.toggleAmount(i, on)
			track := w.visualBounds(id)
			toggleOpacity := 1.0
			if proc("IsWindowEnabled", w.control(id)) == 0 {
				toggleOpacity = .65
			}
			visualGroup(img, scale, visualRect{track.X - 18, track.Y - 18, track.W + 36, track.H + 36}, toggleOpacity, func() {
				rail := visualRect{track.X + 4, track.Y + 2, 36, 20}
				trackColor := visualColor{visualMix(theme.Toggle, theme.On, amount), 1}
				edge := trackColor
				if w.highContrast {
					edge = theme.PanelBorder
				}
				round(rail, 10, trackColor, edge)
				knob := visualRect{track.X + 7 + 16*amount, track.Y + 5, 14, 14}
				off := uint32(0xffffff)
				if w.dark {
					off = 0xc1c5cb
				}
				knobRGB := visualMix(off, w.palette.knob, amount)
				if w.highContrast {
					knobRGB = w.palette.knob
				}
				round(knob, 7, visualColor{knobRGB, 1}, visualColor{})
			})
		}
		if usage {
			for i := 0; i < 56; i++ {
				height := 8.
				if i%5 == 0 {
					height = 11
				}
				color := theme.Toggle
				if float64(i) < w.usageFill()*56 {
					color = theme.Accent
				}
				round(visualRect{32 + 6*float64(i), 150 + pageOffset - height, 3, height}, 1, visualColor{color, 1}, visualColor{})
			}
		}
	case "idle", "token":
		button(idConnect, 10, theme.Button, theme.ButtonBorder)
		if w.view == "token" {
			input := visualRect{60, 290 - float64(w.tokenErrorShift), 280, 39}
			border := theme.CodeBorder
			if proc("GetFocus") == w.control(idToken) {
				border = theme.HoverBorder
				if !w.highContrast {
					visualShadow(img, scale, input, 10, 20, 0, visualColor{theme.Accent, .1})
				}
			}
			if w.tokenInvalid {
				border = visualColor{theme.Danger, .3}
			}
			round(input, 10, theme.Code, border)
			button(idLogin, 10, theme.Button, theme.ButtonBorder)
			if w.tokenErrorHeight > 0 {
				top := 390 - float64(w.tokenErrorShift)
				alpha := .08
				if !w.dark {
					alpha = .06
				}
				round(visualRect{60, top, 280, float64(w.tokenErrorHeight)}, 9, visualColor{theme.Danger, alpha}, visualColor{theme.Danger, .3})
				visualPaint(img, scale, visualRect{72, top + 11, 13, 13}, func(x, y float64) color.NRGBA {
					cx, cy := 78.5, top+17.5
					d := math.Abs(math.Hypot(x-cx, y-cy)-5.9) - .6
					d = min(d, visualDistance(x, y, visualRect{cx - .61, cy - 3, 1.22, 4}, .61))
					d = min(d, math.Hypot(x-cx, y-cy-3)-.85)
					return visualNRGBA(theme.Danger, max(0, min(1, .5-d*scale)))
				})
			}
		}
	case "device":
		button(idCancelDevice, 8, theme.Button, theme.ButtonBorder)
		round(visualRect{32, 150 + pageOffset, 336, 168}, 12, theme.Code, theme.CodeBorder)
		button(idCopy, 6, theme.Button, theme.CodeBorder)
		if _, copied := copyButtonFeedback(w.copiedUntil, time.Now()); copied {
			box := w.visualBounds(idCopy)
			mark := visualRect{box.X + 13, box.Y + (box.H-12)/2, 12, 12}
			// The original check SVG is a 1.5-unit, round-joined stroke in 16×16.
			visualPaint(img, scale, mark, func(x, y float64) color.NRGBA {
				x, y = (x-mark.X)*16/12, (y-mark.Y)*16/12
				segment := func(ax, ay, bx, by float64) float64 {
					dx, dy := bx-ax, by-ay
					t := max(0, min(1, ((x-ax)*dx+(y-ay)*dy)/(dx*dx+dy*dy)))
					return math.Hypot(x-ax-t*dx, y-ay-t*dy)
				}
				d := min(segment(2.75, 8.75, 6, 12), segment(6, 12, 13.25, 4.75)) - .75
				return visualNRGBA(theme.Dot, max(0, min(1, .5-d*12/16*scale)))
			})
		}
	case "insights":
		line := uint32(0xe1e4e8)
		if w.dark {
			line = 0x2b2e35
		}
		if w.highContrast {
			line = theme.Foreground
		}
		for _, y := range []float64{175, 329} {
			round(visualRect{32, y, 336, 1}, 0, visualColor{line, 1}, visualColor{})
		}
		for _, id := range []int{idPeriod, idWeek} {
			fill := visualColor{theme.ButtonHover.RGB, w.hoverAmount(id)}
			if (id == idWeek) == w.weekly {
				fill = visualColor{0xe3e6eb, 1}
				if w.dark {
					fill.RGB = 0x34373e
				}
			}
			edge := visualColor{}
			if w.highContrast {
				fill = theme.Button
				edge = theme.PanelBorder
				if (id == idWeek) == w.weekly {
					edge = visualColor{theme.Accent, 1}
				}
			}
			round(w.visualBounds(id), 8, fill, edge)
		}
		button(idDetails, 9, theme.Button, theme.ButtonBorder)
		button(idInsightsDone, 9, theme.Button, theme.ButtonBorder)
	case "settings":
		for _, y := range []float64{187, 287} {
			line := uint32(0xe1e4e8)
			if w.dark {
				line = 0x2b2e35
			}
			if w.highContrast {
				line = theme.Foreground
			}
			round(visualRect{32, y, 336, 1}, 0, visualColor{line, 1}, visualColor{})
		}
		button(idDone, 8, visualColor{theme.On, 1}, visualColor{theme.On, 1})
	}
	if img != base {
		alpha := w.pageOpacity()
		for y := 0; y < img.Bounds().Dy(); y++ {
			for x := 0; x < img.Bounds().Dx(); x++ {
				c := img.NRGBAAt(x, y)
				if c.A != 0 {
					c.A = uint8(math.Round(float64(c.A) * alpha))
					base.SetNRGBA(x, y, visualOver(base.NRGBAAt(x, y), c))
				}
			}
		}
		img = base
	}
	if w.keyboardFocus && proc("SendMessageW", w.Handle, 0x129, 0, 0)&1 == 0 {
		for _, id := range []int{idClaude, idCodex, idGrok, idAntigravity, idWorkBuddy, idOpenClaude, idOpenCodex, idOpenGrok, idOpenAntigravity, idOpenWorkBuddy} {
			if proc("GetFocus") != w.control(id) || proc("IsWindowEnabled", w.control(id)) == 0 {
				continue
			}
			r := w.visualBounds(id)
			radius := 8.0
			if id == idClaude || id == idCodex || id == idGrok || id == idAntigravity || id == idWorkBuddy {
				radius = 12
			}
			outer := visualRect{r.X - 5, r.Y - 5, r.W + 10, r.H + 10}
			inner := visualRect{r.X - 3, r.Y - 3, r.W + 6, r.H + 6}
			visualPaint(img, scale, outer, func(x, y float64) color.NRGBA {
				a := max(0, min(1, .5-visualDistance(x, y, outer, radius+5)*scale))
				b := max(0, min(1, .5-visualDistance(x, y, inner, radius+3)*scale))
				return visualNRGBA(theme.Accent, max(0, a-b))
			})
		}
	}
	if !w.visualMoving() {
		w.staticSurface = image.NewNRGBA(img.Bounds())
		copy(w.staticSurface.Pix, img.Pix)
	}
	w.paintDynamicSurface(img, scale, theme, usage)
	w.surface = img
}

func disconnectAlphas(hover float64, highContrast bool) (fill, border float64) {
	hover = max(0, min(1, hover))
	if highContrast {
		return 0, 1
	}
	return .09 * hover, .24 * hover
}
func (w *Window) toggleAmount(index int, on bool) float64 {
	target := 0.0
	if on {
		target = 1
	}
	transition := w.toggleTransitions[index]
	if w.noTransitions || w.reducedMotion || transition.at.IsZero() {
		return target
	}
	progress := dashboardEase(time.Since(transition.at).Seconds() / .22)
	return transition.from + (target-transition.from)*progress
}
func (p painter) backgroundSurface(x, y, width, height int) {
	p.w.rebuildSurface()
	startX, startY := x*p.w.dpi/96, y*p.w.dpi/96
	pixelW, pixelH := width*p.w.dpi/96, height*p.w.dpi/96
	data := make([]byte, pixelW*pixelH*4)
	for row := 0; row < pixelH; row++ {
		for column := 0; column < pixelW; column++ {
			c := p.w.surface.NRGBAAt(startX+column, startY+row)
			i := (row*pixelW + column) * 4
			data[i], data[i+1], data[i+2] = c.B, c.G, c.R
		}
	}
	header := struct {
		Size                   uint32
		Width, Height          int32
		Planes, Bits           uint16
		Compression, ImageSize uint32
		X, Y                   int32
		Used, Important        uint32
	}{Size: 40, Width: int32(pixelW), Height: -int32(pixelH), Planes: 1, Bits: 32}
	gdi.NewProc("StretchDIBits").Call(p.dc, 0, 0, uintptr(pixelW), uintptr(pixelH), 0, 0, uintptr(pixelW), uintptr(pixelH), uintptr(unsafe.Pointer(&data[0])), uintptr(unsafe.Pointer(&header)), 0, 0xcc0020)
}

func (w *Window) visualMoving() bool {
	if w.noTransitions || w.reducedMotion {
		return false
	}
	if !w.pageAt.IsZero() && time.Since(w.pageAt) < 180*time.Millisecond {
		return true
	}
	if !w.usageAt.IsZero() && time.Since(w.usageAt) < 600*time.Millisecond {
		return true
	}
	for _, c := range w.controls {
		if (!c.hoverAt.IsZero() && time.Since(c.hoverAt) < 150*time.Millisecond) || (!c.pressAt.IsZero() && time.Since(c.pressAt) < 150*time.Millisecond) {
			return true
		}
	}
	for _, tr := range w.toggleTransitions {
		if !tr.at.IsZero() && time.Since(tr.at) < 220*time.Millisecond {
			return true
		}
	}
	return false
}
func (w *Window) paintDynamicSurface(img *image.NRGBA, scale float64, theme dashboardColors, usage bool) {
	pageOffset := float64(w.pageOffset())
	// Live bars are painted beside measured status text in paintWindow.
	if w.view == "device" {
		spinner := visualRect{32, 355 + pageOffset, 14, 14}
		visualPaint(img, scale, spinner, func(x, y float64) color.NRGBA {
			d := math.Hypot(x-39, y-362-pageOffset)
			cover := max(0, min(1, .5-math.Abs(d-6)*scale))
			theta := deviceSpinnerTheta(x, y, pageOffset, w.phase)
			rgb, a := theme.ButtonBorder.RGB, theme.ButtonBorder.A
			if theta > math.Pi && theta < 1.5*math.Pi {
				rgb, a = theme.Accent, 1
			}
			return visualNRGBA(rgb, a*cover)
		})
	}

	w.paintPrismMotion(img, scale, theme)
}
