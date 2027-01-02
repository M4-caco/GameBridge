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

func answerDialog(hwnd, button uintptr) { sendMessage.Call(hwnd, 0x111, button, 0) } // WM_COMMAND
