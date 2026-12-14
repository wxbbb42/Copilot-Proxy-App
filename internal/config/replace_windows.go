package config

import (
	"syscall"
	"unsafe"
)

var kernel = syscall.NewLazyDLL("kernel32.dll")

func wide(s string) *uint16 { p, _ := syscall.UTF16PtrFromString(s); return p }
func replaceFile(source, target string) error {
	ok, _, err := kernel.NewProc("MoveFileExW").Call(uintptr(unsafe.Pointer(wide(source))), uintptr(unsafe.Pointer(wide(target))), 0x1|0x8)
	if ok == 0 {
		return err
	}
	return nil
}
