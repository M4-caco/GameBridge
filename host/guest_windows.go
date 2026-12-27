package main

import (
	"os/exec"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

func hideWindow(cmd *exec.Cmd) { cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true} }

// stableIPv6 is this PC's public IPv6 that doesn't rotate: Windows also creates temporary (privacy) ones,
// replaced every day, which would break codes and addresses already given out.
func stableIPv6() string {
	size := uint32(32 << 10)
	for try := 0; try < 3; try++ {
		buf := make([]byte, size)
		first := (*windows.IpAdapterAddresses)(unsafe.Pointer(&buf[0]))
		err := windows.GetAdaptersAddresses(windows.AF_INET6, windows.GAA_FLAG_SKIP_ANYCAST|windows.GAA_FLAG_SKIP_MULTICAST|windows.GAA_FLAG_SKIP_DNS_SERVER, 0, first, &size)
		if err == windows.ERROR_BUFFER_OVERFLOW {
			continue
		}
		if err != nil {
			return ""
		}
		const suffixRandom, statePreferred = 5, 4 // IpSuffixOriginRandom = temporary address
		for a := first; a != nil; a = a.Next {
			for u := a.FirstUnicastAddress; u != nil; u = u.Next {
				ip := u.Address.IP()
				if ip != nil && ip.To4() == nil && ip.IsGlobalUnicast() && !ip.IsPrivate() && u.SuffixOrigin != suffixRandom && u.DadState == statePreferred {
					return ip.String()
				}
			}
		}
		return ""
	}
	return ""
}
