package main

import (
	"errors"
	"fmt"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

const siteRule = "PRO2SIR (jogar pelo site)"

func firewallRules() []string {
	k, err := registry.OpenKey(registry.LOCAL_MACHINE, `SYSTEM\CurrentControlSet\Services\SharedAccess\Parameters\FirewallPolicy\FirewallRules`, registry.QUERY_VALUE)
	if err != nil {
		return nil
	}
	defer k.Close()
	names, _ := k.ReadValueNames(-1)
	var out []string
	for _, n := range names {
		if v, _, err := k.GetStringValue(n); err == nil {
			out = append(out, v)
		}
	}
	return out
}

// longExe is this program without 8.3 short names (C:\Users\JOAODA~1), which the firewall refuses.
func longExe() string {
	short, err := windows.UTF16PtrFromString(selfExe())
	if err != nil {
		return selfExe()
	}
	b := make([]uint16, 1024)
	if n, err := windows.GetLongPathName(short, &b[0], uint32(len(b))); err != nil || n == 0 || int(n) > len(b) {
		return selfExe()
	}
	return windows.UTF16ToString(b)
}

// allowSite makes sure Windows lets phones reach PRO2SIR. The first time it asks for the administrator's permission.
func allowSite() error {
	if ok, _ := siteAllowed(firewallRules(), longExe()); ok {
		return nil
	}
	if err := shellExec("runas", selfExe(), "--allow-site", windows.SW_HIDE); err != nil {
		return errors.New("para o celular chegar a este PC, o Windows precisa da sua permissão: tente de novo e clique em Sim")
	}
	for i := 0; i < 40; i++ {
		if ok, _ := siteAllowed(firewallRules(), longExe()); ok {
			return nil
		}
		time.Sleep(250 * time.Millisecond)
	}
	return errors.New("o Windows não liberou o acesso do celular; tente de novo")
}

var (
	clsidFwPolicy = windows.GUID{Data1: 0xE2B3C97F, Data2: 0x6AE1, Data3: 0x41AC, Data4: [8]byte{0x81, 0x7A, 0xF6, 0xF9, 0x21, 0x66, 0xD7, 0xDD}}
	iidFwPolicy   = windows.GUID{Data1: 0x98325047, Data2: 0xC671, Data3: 0x4174, Data4: [8]byte{0x8D, 0x81, 0xDE, 0xFC, 0xD3, 0xF0, 0x31, 0x86}}
	clsidFwRule   = windows.GUID{Data1: 0x2C5BC43E, Data2: 0x3369, Data3: 0x4C33, Data4: [8]byte{0xAB, 0x0C, 0xBE, 0x94, 0x69, 0x67, 0x7A, 0xF4}}
	iidFwRule     = windows.GUID{Data1: 0xAF230D27, Data2: 0xBABA, Data3: 0x4E42, Data4: [8]byte{0xAC, 0xED, 0xF5, 0x24, 0xF2, 0x2C, 0xFC, 0xE2}}

	sysAllocString = windows.NewLazySystemDLL("oleaut32.dll").NewProc("SysAllocString")
	sysFreeString  = windows.NewLazySystemDLL("oleaut32.dll").NewProc("SysFreeString")
)

func newCOM(clsid, iid *windows.GUID) (o *comObject, err error) {
	if r, _, _ := coCreateInstance.Call(uintptr(unsafe.Pointer(clsid)), 0, 1, uintptr(unsafe.Pointer(iid)), uintptr(unsafe.Pointer(&o))); int32(r) < 0 {
		return nil, syscall.Errno(uint32(r))
	}
	return o, nil
}

// callText calls a method that takes one text.
func (o *comObject) callText(method int, text string) error {
	t, err := windows.UTF16PtrFromString(text)
	if err != nil {
		return err
	}
	b, _, _ := sysAllocString.Call(uintptr(unsafe.Pointer(t)))
	defer sysFreeString.Call(b)
	return o.call(method, b)
}

// addSiteRule lets UDP webPort in, for this program only. Needs an administrator. The numbers are the methods' places in
// INetFwPolicy2, INetFwRules and INetFwRule (netfw.h).
func addSiteRule() error {
	return inCOM(func() error {
		policy, err := newCOM(&clsidFwPolicy, &iidFwPolicy)
		if err != nil {
			return err
		}
		defer policy.release()
		var rules *comObject
		if err := policy.call(18, uintptr(unsafe.Pointer(&rules))); err != nil {
			return err
		}
		defer rules.release()
		_, blocks := siteAllowed(firewallRules(), longExe())
		for _, name := range append(blocks, siteRule) {
			rules.callText(9, name) // Remove
		}
		rule, err := newCOM(&clsidFwRule, &iidFwRule)
		if err != nil {
			return err
		}
		defer rule.release()
		const udp, in, allow, yes, anyNetwork = 17, 1, 1, 0xFFFF, 0x7FFFFFFF
		for step, f := range []func() error{
			func() error { return rule.callText(8, siteRule) },
			func() error { return rule.callText(12, longExe()) },
			func() error { return rule.call(16, udp) },
			func() error { return rule.callText(18, "47997") }, // webPort
			func() error { return rule.call(28, in) },
			func() error { return rule.call(42, allow) },
			func() error { return rule.call(38, anyNetwork) },
			func() error { return rule.call(34, yes) },
			func() error { return rules.call(8, uintptr(unsafe.Pointer(rule))) }, // Add
		} {
			if err := f(); err != nil {
				return fmt.Errorf("regra do firewall, etapa %d: %w", step, err)
			}
		}
		return nil
	})
}
