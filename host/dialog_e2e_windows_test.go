//go:build e2e

package main

import (
	"unsafe"

	"golang.org/x/sys/windows"
)

func findDialog(title string) uintptr {
	class, _ := windows.UTF16PtrFromString("#32770")
	name, _ := windows.UTF16PtrFromString(title)
	hwnd, _, _ := findWindow.Call(uintptr(unsafe.Pointer(class)), uintptr(unsafe.Pointer(name)))
	return hwnd
}

// answerDialog clicks a button; 0 closes a box that only has "OK".
func answerDialog(hwnd, button uintptr) {
	if button == 0 {
		sendMessage.Call(hwnd, 0x10, 0, 0) // WM_CLOSE
		return
	}
	sendMessage.Call(hwnd, 0x111, button, 0) // WM_COMMAND
}

func dialogText(hwnd uintptr) string {
	b := make([]uint16, 2048)
	user32.NewProc("GetDlgItemTextW").Call(hwnd, 0xFFFF, uintptr(unsafe.Pointer(&b[0])), uintptr(len(b)))
	return windows.UTF16ToString(b)
}
