package desktop

import (
	"fmt"
	"strings"
	"time"
	"unsafe"
)

type previousPage struct {
	view  string
	focus uintptr
}

func (w *Window) enterPage(view string, focus int) {
	if w.busy || w.view == view || w.view == "device" || w.view == "starting" || w.view == "quitting" {
		return
	}
	back := false
	for i, page := range w.history {
		if page.view == view {
			w.history = w.history[:i]
			back = true
			break
		}
	}
	if !back {
		w.history = append(w.history, previousPage{w.view, proc("GetFocus")})
	}
	w.view = view
	w.notice = ""
	w.render()
	proc("SetFocus", w.control(focus))
}
func (w *Window) back() {
	if w.busy {
		return
	}
	target, focus := "idle", w.control(idConnect)
	connected := w.status["connected"] == true
	if connected {
		target, focus = "connected", w.control(idInsights)
	}
	if w.view == "device" {
		w.device = ""
		w.code = ""
		w.verification = ""
	}
	if n := len(w.history); n > 0 && (w.view == "insights" || w.view == "settings") {
		previous := w.history[n-1]
		w.history = w.history[:n-1]
		if previous.view == "settings" || connected && (previous.view == "connected" || previous.view == "insights") || !connected && (previous.view == "token" || previous.view == "idle") {
			target, focus = previous.view, previous.focus
		}
	}
	w.view = target
	w.notice = ""
	w.render()
	if focus == 0 || proc("IsWindowVisible", focus) == 0 {
		switch target {
		case "token":
			focus = w.control(idToken)
		case "insights":
			focus = w.control(idPeriod)
		case "settings":
			focus = w.control(idStartup)
		case "connected":
			focus = w.control(idInsights)
		default:
			focus = w.control(idConnect)
		}
	}
	proc("SetFocus", focus)
}
func (w *Window) endDevice(reason string) {
	w.device = ""
	w.code = ""
	w.verification = ""
	w.copiedUntil = time.Time{}
	w.view = "idle"
	w.notice = reason
	w.focus = w.control(idConnect)
	w.render()
	w.restoreFocus()
}
func (w *Window) prompt(title, message string, flags uintptr) uintptr {
	return proc("MessageBoxW", w.Handle, uintptr(unsafe.Pointer(wide(message))), uintptr(unsafe.Pointer(wide(title))), flags)
}
func (w *Window) confirmInterruption(count int64) bool {
	if count == 0 {
		return true
	}
	return w.prompt("Interrupt ongoing work?", fmt.Sprintf("%d request(s) may be interrupted. Continue?", count), 0x134) == 6
}
func (w *Window) storageWarning() string {
	if w.activity()["unsaved"] != true {
		return ""
	}
	if warning := text(w.activity()["storage"]); warning != "" {
		return warning
	}
	return "Session only · history unavailable"
}
func (w *Window) liveDetails() string {
	var lines []string
	if warning := w.storageWarning(); warning != "" {
		lines = append(lines, warning)
	}
	if details, ok := w.activity()["details"].([]any); ok {
		for _, v := range details {
			lines = append(lines, text(v))
		}
	}
	lines = append(lines, text(w.report()["Summary"]))
	return strings.ReplaceAll(strings.Join(lines, "\n"), "\n", "\r\n")
}
func (w *Window) requestQuit() {
	if w.view == "quitting" || w.quitPrompt {
		return
	}
	n := w.app.PrepareQuit(false)
	if n == 0 {
		w.quit()
		return
	}
	w.quitPrompt = true
	result := w.prompt("Requests still running", fmt.Sprintf("%d request(s) in progress.\r\n\r\nYes — wait for completion and pause new requests.\r\nNo — quit immediately.\r\nCancel — keep running.", n), 0x223)
	w.quitPrompt = false
	switch result {
	case 6:
		if w.app.PrepareQuit(true) == 0 {
			w.quit()
			return
		}
		w.waitingToQuit = true
		w.Show()
		w.render()
	case 7:
		w.quit()
	default:
		w.app.CancelQuit()
		w.waitingToQuit = false
		w.render()
	}
}

func (w *Window) shortcut(key uintptr) bool {
	if w.busy || w.view == "quitting" || w.view == "starting" {
		return false
	}
	if key == 0x1b && (w.view == "settings" || w.view == "insights" || w.view == "device" || w.view == "token") {
		w.back()
		return true
	}
	if proc("GetKeyState", 0x11)&0x8000 == 0 {
		return false
	}
	switch key {
	case 0x49:
		if w.trayConnected() {
			w.command(idInsights)
			return true
		}
	case 0x52:
		if w.trayConnected() {
			w.command(idRefreshModels)
			return true
		}
	case 0xbc:
		if w.view != "device" {
			w.command(idSettings)
			return true
		}
	}
	return false
}
