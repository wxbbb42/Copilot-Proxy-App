package desktop

import (
	"fmt"
	"strings"
	"unsafe"
)

func (w *Window) activity() map[string]any { return object(w.status["activity"]) }
func (w *Window) report() map[string]any {
	key := "Today"
	if w.weekly {
		key = "Week"
	}
	return object(w.activity()[key])
}
func metric(v any) int64 { n, _ := v.(float64); return int64(n) }
func (w *Window) drawInsights(p painter) {
	c := w.palette
	d := w.report()
	count := metric(d["Requests"])
	success := text(d["Success"])
	if success == "" {
		success = "—"
	}
	p.text("Usage insights", 32, 67, 190, 25, w.heading, c.text, 0x824)
	for i, m := range [][2]string{{"Requests", fmt.Sprint(count)}, {"Success", success}, {"First byte", text(d["First"])}} {
		x := 32 + 118*i
		p.text(m[0], x, 111, 100, 18, w.small, c.muted, 0x824)
		font := w.figure
		if p.measureText(m[1], font) > 105 {
			font = w.heading
		}
		p.text(m[1], x, 130, 106, 30, font, c.text, 0x8824)
	}
	p.text("Requests by client", 32, 187, 310, 18, w.smallBold, c.text, 0x824)
	for i, row := range dashboardBridges {
		y := 210 + i*24
		n := metric(object(d["Clients"])[row.ID])
		p.text(row.Name, 32, y, 92, 18, w.small, c.muted, 0x824)
		p.round(130, y+7, 186, 4, 2, c.toggle, c.toggle)
		if n > 0 {
			p.round(130, y+7, max(4, int(186*n/max(1, count))), 4, 2, c.on, c.on)
		}
		p.text(fmt.Sprint(n), 317, y, 51, 18, w.smallBold, c.text, 0x826)
	}
	p.text("Tokens", 32, 339, 98, 18, w.smallBold, c.text, 0x824)
	p.text(fmt.Sprintf("%d of %d requests reported", metric(d["Reports"]), count), 128, 340, 240, 17, w.tiny, c.muted, 0x826)
	p.text(text(d["Tokens"]), 32, 357, 336, 18, w.small, c.muted, 0x824)
	p.text(w.storageWarning(), 32, 373, 336, 16, w.small, c.danger, 0x824)
}
func (w *Window) showBreakdown() {
	period := "Today"
	if w.weekly {
		period = "Last 7 days"
	}
	w.prompt(period, w.liveDetails(), 0x40)
}
func (w *Window) checkUpdates() {
	if w.checkingUpdates {
		return
	}
	w.checkingUpdates = true
	go func() {
		data, err := w.request("/api/updates/check", map[string]any{})
		w.events <- event{path: "/api/updates/check", value: data, err: err}
		proc("PostMessageW", w.Handle, eventMessage, 0, 0)
	}()
}
func (w *Window) updateResult(e event) {
	w.checkingUpdates = false
	if w.view == "quitting" {
		return
	}
	w.Show()
	title, message, flags := "No newer stable release", text(e.value["message"]), uintptr(0x40)
	if e.err != nil {
		title, message, flags = "Update check failed", e.err.Error(), 0x30
	} else if e.value["available"] == true {
		title = "A new version is available"
		message += "\n\nView the release on GitHub?"
		flags = 0x44
	}
	if proc("MessageBoxW", w.Handle, uintptr(unsafe.Pointer(wide(strings.ReplaceAll(message, "\n", "\r\n")))), uintptr(unsafe.Pointer(wide(title))), flags) == 6 {
		if err := OpenURL("https://github.com/wxbbb42/Copilot-Proxy-App/releases/latest"); err != nil {
			ShowError(err.Error())
		}
	}
}
