package main

import (
	"os/exec"
	"syscall"
	"unsafe"
)

var (
	procGetSystemTimes       = kernel32.NewProc("GetSystemTimes")
	procGlobalMemoryStatusEx = kernel32.NewProc("GlobalMemoryStatusEx")
	prevIdle, prevTotal      uint64
)

type memoryStatusEx struct {
	length, memoryLoad                   uint32
	totalPhys, availPhys                 uint64
	totalPageFile, availPageFile         uint64
	totalVirtual, availVirtual, availExt uint64
}

func ft(f [2]uint32) uint64 { return uint64(f[1])<<32 | uint64(f[0]) }

// sampleMetrics reads CPU usage (since the last sample), memory and the NVIDIA GPU. CPU temperature
// needs a kernel driver on Windows, so it stays unknown.
func sampleMetrics() Metrics {
	m := Metrics{GPUTemp: -1, GPUUse: -1, CPUUse: -1, CPUTemp: -1}
	var idle, kern, user [2]uint32
	if r, _, _ := procGetSystemTimes.Call(uintptr(unsafe.Pointer(&idle)), uintptr(unsafe.Pointer(&kern)), uintptr(unsafe.Pointer(&user))); r != 0 {
		i, total := ft(idle), ft(kern)+ft(user) // kernel time includes idle
		if prevTotal != 0 && total > prevTotal {
			m.CPUUse = int(100 - 100*(i-prevIdle)/(total-prevTotal))
		}
		prevIdle, prevTotal = i, total
	}
	ms := memoryStatusEx{length: uint32(unsafe.Sizeof(memoryStatusEx{}))}
	if r, _, _ := procGlobalMemoryStatusEx.Call(uintptr(unsafe.Pointer(&ms))); r != 0 {
		m.RAMTotal = float64(ms.totalPhys) / (1 << 30)
		m.RAMUsed = float64(ms.totalPhys-ms.availPhys) / (1 << 30)
	}
	cmd := exec.Command("nvidia-smi", "--query-gpu=temperature.gpu,utilization.gpu", "--format=csv,noheader,nounits")
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000} // CREATE_NO_WINDOW
	if out, err := cmd.Output(); err == nil {
		m.GPUTemp, m.GPUUse = parseNvidiaSmi(string(out))
	}
	return m
}
