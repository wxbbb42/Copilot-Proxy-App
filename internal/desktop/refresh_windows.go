package desktop

import "unsafe"

func (w *Window) modelRefresh() map[string]any {
	v, _ := w.status["modelRefresh"].(map[string]any)
	return v
}
func (w *Window) checkingModels() bool {
	return w.pendingModelRefresh != "" || w.modelRefresh()["running"] == true
}
func (w *Window) showModelReport(message string) {
	proc("MessageBoxW", w.Handle, uintptr(unsafe.Pointer(wide(message))), uintptr(unsafe.Pointer(wide("Model refresh"))), 0x40)
}
func (w *Window) receiveModelReport() {
	if w.pendingModelRefresh == "" {
		return
	}
	r := w.modelRefresh()
	if w.status["connected"] != true || text(r["id"]) != w.pendingModelRefresh {
		w.pendingModelRefresh = ""
		return
	}
	if r["running"] == false {
		w.pendingModelRefresh = ""
		w.showModelReport(text(r["summary"]))
	}
}
