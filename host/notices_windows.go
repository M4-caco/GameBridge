package main

import (
	"path/filepath"
	"strings"

	"golang.org/x/sys/windows/registry"
)

// muteService turns the service's own notifications off (or back to how Windows leaves them), with the switch each app
// has in Windows' settings, for this user only. Its newest version shows one whenever a game opens, pauses or closes and
// ignores "system_tray = disabled", which only exists in code not released yet.
func muteService(mute bool) {
	path := filepath.Join(serviceDir(), "sunshine.exe")
	if rest, ok := strings.CutPrefix(path, programFiles()+`\`); ok {
		path = `{6D809377-6AF0-444B-8957-A3773F02200E}\` + rest // how Windows writes Program Files there
	}
	var icons []string
	const list = `Control Panel\NotifyIconSettings`
	if root, err := registry.OpenKey(registry.CURRENT_USER, list, registry.ENUMERATE_SUB_KEYS); err == nil {
		ids, _ := root.ReadSubKeyNames(-1)
		root.Close()
		for _, id := range ids {
			if k, err := registry.OpenKey(registry.CURRENT_USER, list+`\`+id, registry.QUERY_VALUE); err == nil {
				if exe, _, _ := k.GetStringValue("ExecutablePath"); strings.EqualFold(exe, path) {
					icons = append(icons, id)
				}
				k.Close()
			}
		}
	}
	for _, name := range trayNotices(path, icons) {
		k, _, err := registry.CreateKey(registry.CURRENT_USER, `Software\Microsoft\Windows\CurrentVersion\Notifications\Settings\`+name, registry.QUERY_VALUE|registry.SET_VALUE)
		if err != nil {
			continue
		}
		if _, _, err := k.GetIntegerValue("Enabled"); mute && err == registry.ErrNotExist { // someone who turned them on again keeps them
			k.SetDWordValue("Enabled", 0)
		} else if !mute {
			k.DeleteValue("Enabled")
		}
		k.Close()
	}
}
