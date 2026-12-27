package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	procGetSystemTimes       = kernel32.NewProc("GetSystemTimes")
	procGlobalMemoryStatusEx = kernel32.NewProc("GlobalMemoryStatusEx")
	procGetSystemMetrics     = user32.NewProc("GetSystemMetrics")
	prevIdle, prevTotal      uint64
	smiRetry                 time.Time // no NVIDIA card here: don't search the disk for its tool on every sample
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
	if t, u, ok := nvmlSample(); ok {
		m.GPUTemp, m.GPUUse = t, u
	} else if time.Now().After(smiRetry) {
		if out, err := hiddenCmd(nvidiaSmi(), "--query-gpu=temperature.gpu,utilization.gpu", "--format=csv,noheader,nounits").Output(); err == nil {
			m.GPUTemp, m.GPUUse = parseNvidiaSmi(string(out))
		} else {
			smiRetry = time.Now().Add(time.Minute)
		}
	}
	m.CPUTemp = lhmCPUTemp()
	return m
}

// displayCount is how many screens Windows has right now (SM_CMONITORS), the virtual one included.
func displayCount() int {
	n, _, _ := procGetSystemMetrics.Call(80)
	return int(n)
}

// NVIDIA's management library (installed with the driver in System32); no window, no extra process.
var (
	nvml       = windows.NewLazySystemDLL("nvml.dll")
	nvmlInit   = nvml.NewProc("nvmlInit_v2")
	nvmlHandle = nvml.NewProc("nvmlDeviceGetHandleByIndex_v2")
	nvmlTemp   = nvml.NewProc("nvmlDeviceGetTemperature")
	nvmlUtil   = nvml.NewProc("nvmlDeviceGetUtilizationRates")
	nvmlReady  bool
	nvmlDev    uintptr
)

func nvmlSample() (temp, use int, ok bool) {
	if nvml.Load() != nil {
		return 0, 0, false
	}
	if !nvmlReady {
		if r, _, _ := nvmlInit.Call(); r != 0 {
			return 0, 0, false
		}
		if r, _, _ := nvmlHandle.Call(0, uintptr(unsafe.Pointer(&nvmlDev))); r != 0 {
			return 0, 0, false
		}
		nvmlReady = true
	}
	var t uint32
	var u struct{ gpu, memory uint32 }
	if r, _, _ := nvmlTemp.Call(nvmlDev, 0, uintptr(unsafe.Pointer(&t))); r != 0 { // 0 = NVML_TEMPERATURE_GPU
		return 0, 0, false
	}
	if r, _, _ := nvmlUtil.Call(nvmlDev, uintptr(unsafe.Pointer(&u))); r != 0 {
		return int(t), -1, true
	}
	return int(t), int(u.gpu), true
}

// nvidiaSmi finds nvidia-smi.exe: System32 on most drivers, the driver store on DCH drivers.
func nvidiaSmi() string {
	if p, err := exec.LookPath("nvidia-smi"); err == nil {
		return p
	}
	m, _ := filepath.Glob(filepath.Join(os.Getenv("SystemRoot"), `System32\DriverStore\FileRepository\nv*\nvidia-smi.exe`))
	if len(m) > 0 {
		return m[0]
	}
	return "nvidia-smi"
}
