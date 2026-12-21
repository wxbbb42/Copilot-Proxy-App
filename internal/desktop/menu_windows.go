//go:build windows

package desktop

import (
	"fmt"
	"syscall"
	"unsafe"
)

const trayAboutID = 4

type menuItemInfo struct {
	Size, Mask, Type, State, ID       uint32
	Submenu, Checked, Unchecked, Data uintptr
	Text                              *uint16
	Length                            uint32
	Bitmap                            uintptr
}
type measureItem struct {
	Type, Control, ID, Width, Height uint32
	Data                             uintptr
}
type drawItem struct {
	Type, Control, ID, Action, State uint32
	Window, DC                       uintptr
	Bounds                           rect
	Data                             uintptr
}

func (w *Window) trayConnected() bool {
	return w.view != "starting" && w.view != "quitting" && w.status["connected"] == true
}
func (w *Window) createTrayMenu() uintptr {
	menu := proc("CreatePopupMenu")
	if menu == 0 {
		return 0
	}
	connected := w.trayConnected()
	if connected {
		label := w.traySummary()
		proc("AppendMenuW", menu, 1, 501, uintptr(unsafe.Pointer(wide(label))))
	}
	for _, row := range trayBridges {
		flags := uintptr(0)
		if !connected || w.busy {
			flags = 1
		}
		if connected && w.status[row.Enabled()] == true {
			flags |= 8
		}
		proc("AppendMenuW", menu, flags, uintptr(row.id), uintptr(unsafe.Pointer(wide(row.Name))))
		// Keep the native menu string, command and enabled/checked states for
		// keyboard/accessibility; owner-draw only supplies the gray paused text.
		info := menuItemInfo{Mask: 0x100, Type: 0x100}
		info.Size = uint32(unsafe.Sizeof(info))
		proc("SetMenuItemInfoW", menu, uintptr(row.id), 0, uintptr(unsafe.Pointer(&info)))
	}
	if !connected {
		label := "Not connected"
		if w.view == "starting" {
			label = "Checking bridges…"
		}
		if w.view == "quitting" {
			label = "Stopping Bifröst…"
		}
		proc("AppendMenuW", menu, 1, 3, uintptr(unsafe.Pointer(wide(label))))
	}
	proc("AppendMenuW", menu, 0x800, 0, 0)
	add := func(id int, title string, enabled bool) {
		flags := uintptr(0)
		if !enabled {
			flags = 1
		}
		proc("AppendMenuW", menu, flags, uintptr(id), uintptr(unsafe.Pointer(wide(title))))
	}
	ready := w.view != "starting" && w.view != "quitting"
	add(idInsights, "Usage Insights…\tCtrl+I", connected && !w.busy)
	refresh := "Refresh Models\tCtrl+R"
	if w.checkingModels() {
		refresh = "Checking Models…"
	}
	add(idRefreshModels, refresh, connected && !w.busy && !w.checkingModels())
	add(idSettings, "Settings…\tCtrl+,", ready && w.view != "device" && !w.busy)
	update := "Check for Updates…"
	if w.checkingUpdates {
		update = "Checking for Updates…"
	}
	add(idUpdates, update, ready && !w.checkingUpdates)
	proc("AppendMenuW", menu, 0x800, 0, 0)
	proc("AppendMenuW", menu, 0, trayAboutID, uintptr(unsafe.Pointer(wide("About Bifröst"))))
	proc("AppendMenuW", menu, 0, 1, uintptr(unsafe.Pointer(wide("Show Bifröst"))))
	proc("AppendMenuW", menu, 0x800, 0, 0)
	proc("AppendMenuW", menu, 0, 2, uintptr(unsafe.Pointer(wide("Quit Bifröst"))))
	return menu
}
func (w *Window) measureMenuItem(address uintptr) bool {
	if address == 0 {
		return false
	}
	var item measureItem
	kernel.NewProc("RtlMoveMemory").Call(uintptr(unsafe.Pointer(&item)), address, unsafe.Sizeof(item))
	if item.Type != 1 {
		return false
	}
	for _, row := range trayBridges {
		if int(item.ID) == row.id {
			item.Width = uint32(283 * w.dpi / 96)
			item.Height = uint32(28 * w.dpi / 96)
			kernel.NewProc("RtlMoveMemory").Call(address, uintptr(unsafe.Pointer(&item)), unsafe.Sizeof(item))
			return true
		}
	}
	return false
}
func (w *Window) drawMenuItem(address uintptr) bool {
	if address == 0 {
		return false
	}
	var item drawItem
	kernel.NewProc("RtlMoveMemory").Call(uintptr(unsafe.Pointer(&item)), address, unsafe.Sizeof(item))
	if item.Type != 1 {
		return false
	}
	for _, row := range trayBridges {
		if int(item.ID) != row.id {
			continue
		}
		active := w.trayConnected() && w.status[row.Enabled()] == true
		selected, disabled := item.State&1 != 0, item.State&6 != 0
		background, foreground := uintptr(4), uintptr(7) // COLOR_MENU / COLOR_MENUTEXT
		if selected {
			background, foreground = 13, 14
		} // native selection colours
		if disabled || (!active && !selected) {
			foreground = 17
		}
		bg, fg := uint32(proc("GetSysColor", background)), uint32(proc("GetSysColor", foreground))
		toRGB := func(ref uint32) uint32 { return (ref&255)<<16 | ref&0xff00 | ref>>16 }
		brush, _, _ := gdi.NewProc("CreateSolidBrush").Call(uintptr(bg))
		proc("FillRect", item.DC, uintptr(unsafe.Pointer(&item.Bounds)), brush)
		gdi.NewProc("DeleteObject").Call(brush)
		saved, _, _ := gdi.NewProc("SaveDC").Call(item.DC)
		gdi.NewProc("SetViewportOrgEx").Call(item.DC, uintptr(item.Bounds.Left), uintptr(item.Bounds.Top), 0)
		p := painter{w: w, dc: item.DC}
		height := int(item.Bounds.Bottom-item.Bounds.Top) * 96 / w.dpi
		iconSize := menuArtworkSize(row.artwork)
		p.artwork(row.artwork, 8-(iconSize-16)/2, (height-iconSize)/2, iconSize, toRGB(bg), toRGB(fg), true)
		p.text(row.Name, 34, 0, 128, height, w.font, toRGB(fg), 0x824)
		if active {
			if label := text(object(w.activity()["labels"])[row.ID]); label != "" && !w.statusStale {
				p.text(label, 134, 0, 116, height, w.small, toRGB(fg), 0x826)
			}
			p.text("✓", 256, 0, 20, height, w.font, toRGB(fg), 0x825)
		}
		gdi.NewProc("RestoreDC").Call(item.DC, saved)
		return true
	}
	return false
}

func menuArtworkSize(name string) int {
	if name == "menu-grok" {
		return 18
	}
	return 16
}

func (w *Window) trayMenu() {
	menu := w.createTrayMenu()
	if menu == 0 {
		return
	}
	defer proc("DestroyMenu", menu)
	var p point
	proc("GetCursorPos", uintptr(unsafe.Pointer(&p)))
	proc("SetForegroundWindow", w.Handle)
	selected := proc("TrackPopupMenu", menu, 0x100|2, uintptr(p.X), uintptr(p.Y), 0, w.Handle, 0)
	w.activateTrayItem(selected)
	proc("PostMessageW", w.Handle, 0, 0, 0)
}

func (w *Window) activateTrayItem(selected uintptr) {
	switch selected {
	case 1:
		w.Show()
	case 2:
		w.requestQuit()
	case idUpdates:
		w.checkUpdates()
	case idSettings, idInsights, idRefreshModels:
		if !w.busy {
			w.Show()
			w.command(int(selected))
		}
	case trayAboutID:
		w.showAbout()
	case idClaude, idCodex, idGrok, idAntigravity, idWorkBuddy:
		if w.trayConnected() && !w.busy {
			w.command(int(selected))
		}
	}
}

func (w *Window) traySummary() string {
	if w.statusStale {
		return "Status unavailable"
	}
	label := "Idle"
	if n := metric(w.activity()["count"]); n > 0 {
		label = fmt.Sprintf("%d in progress", n)
	}
	if used, total, valid := w.usage(); valid {
		label += fmt.Sprintf("  ·  %.0f%% credits used", 100*used/total)
	}

	return label
}
func (w *Window) updateTrayTip() {
	if !w.tray {
		return
	}
	label := "Bifröst"
	if w.trayConnected() {
		label += " · " + w.traySummary()
	}
	if label == w.trayTip {
		return
	}
	n := notifyIcon{HWnd: w.Handle, ID: 1, Flags: 4}
	n.Size = uint32(unsafe.Sizeof(n))
	copy(n.Tip[:], syscall.StringToUTF16(label))
	if ok, _, _ := shell.NewProc("Shell_NotifyIconW").Call(1, uintptr(unsafe.Pointer(&n))); ok != 0 {
		w.trayTip = label
	}
}
