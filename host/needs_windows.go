package main

import (
	"strings"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

func checkParts() pcParts {
	p := pcParts{WindowsBuild: windows.RtlGetVersion().BuildNumber, Brought: readBrought(partsDir())}
	p.Service, _ = sunshineService()
	steam, cable := virtualAudioDevices()
	p.Audio = steam || cable
	if k, err := registry.OpenKey(registry.LOCAL_MACHINE, `SYSTEM\CurrentControlSet\Services\ViGEmBus`, registry.QUERY_VALUE); err == nil {
		_, _, err := k.GetIntegerValue("DeleteFlag") // removed, and only waiting for the PC to restart
		p.Gamepad = err != nil
		k.Close()
	}
	// every installed display adapter, virtual ones included
	const class = `SYSTEM\CurrentControlSet\Control\Class\{4d36e968-e325-11ce-bfc1-08002be10318}`
	k, err := registry.OpenKey(registry.LOCAL_MACHINE, class, registry.ENUMERATE_SUB_KEYS)
	if err != nil {
		return p
	}
	defer k.Close()
	subs, _ := k.ReadSubKeyNames(-1)
	for _, s := range subs {
		a, err := registry.OpenKey(registry.LOCAL_MACHINE, class+`\`+s, registry.QUERY_VALUE)
		if err != nil {
			continue
		}
		get := func(name string) string { v, _, _ := a.GetStringValue(name); return v }
		if strings.Contains(strings.ToLower(get("MatchingDeviceId")), "sudovda") {
			p.VirtualDisplay = true
		} else if get("DriverDesc") != "" {
			p.GPUs = append(p.GPUs, gpuDriver{get("DriverDesc"), get("ProviderName"), get("DriverDate")})
		}
		a.Close()
	}
	return p
}
