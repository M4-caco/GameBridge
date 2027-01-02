package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
)

// audioMissing is true when the last check found no virtual audio device (sound still plays on the PC).
var audioMissing atomic.Bool

// streamSettings returns the host config values PRO2SIR wants:
//   - headless_mode: every stream gets its own virtual display at the phone's resolution and FPS
//     (no HDR, the PC's monitor and its resolution are left alone, the game shows only on the phone);
//   - system_tray off: PRO2SIR is the only icon in the tray (from the version after 0.4.6 on: see muteService);
//   - host audio muted by routing it to a virtual device (Steam Streaming Speakers or VB-Cable).
//
// audioOK is false when no virtual device exists, so the sound keeps playing on the PC.
func streamSettings(steamSpeakers, cable, keepMonitors bool) (want map[string]string, audioOK bool) {
	// ensure_only_display (default): while streaming the phone's virtual display is the PC's only screen, so every
	// game opens on it, even ones that pick a monitor by number (Hogwarts Legacy's MonitorIdx). The monitors come
	// back when the stream ends (the virtual display is removed then).
	// ensure_primary (keepMonitors): monitors stay on as extra screens, reachable with "Trocar de tela" on the phone.
	dd := "ensure_only_display"
	if keepMonitors {
		dd = "ensure_primary"
	}
	want = map[string]string{"headless_mode": "enabled", "system_tray": "disabled", "dd_configuration_option": dd,
		// away from home without a VPN: the router opens the streaming ports (UPnP; the web panel stays LAN-only)
		// and the service also listens on IPv6. Only phones already paired can stream.
		"upnp": "enabled", "address_family": "both"}
	switch {
	case steamSpeakers: // the host's default virtual sink
	case cable:
		want["virtual_sink"] = "CABLE Input"
	default:
		return want, false
	}
	return want, true
}

// mergeConfig applies want onto cur and reports whether anything changed.
// The host's POST /api/config rewrites the whole file, so cur must be the full current config.
func mergeConfig(cur map[string]any, want map[string]string) (map[string]any, bool) {
	out := map[string]any{}
	for k, v := range cur {
		switch k {
		case "status", "platform", "version": // response metadata, not config
			continue
		}
		out[k] = v
	}
	changed := false
	for k, v := range want {
		if old, had := out[k]; v == "" { // "" = remove the key
			if had {
				delete(out, k)
				changed = true
			}
		} else if fmt.Sprint(old) != v {
			out[k], changed = v, true
		}
	}
	return out, changed
}

// TuneStream makes sure the host uses the settings above (plus the night-mode commands);
// restarts the host only when something changed.
// applied is a file remembering which of our settings the service was last restarted with, so settings
// written but never loaded (e.g. a restart that failed) still get a restart on the next sync.
func (s *Sunshine) TuneStream(night Night, keepMonitors bool, applied string) (audioOK, restarted bool, err error) {
	s.changeMu.Lock()
	defer s.changeMu.Unlock()
	steam, cable := virtualAudioDevices()
	want, audioOK := streamSettings(steam, cable, keepMonitors)
	var cur map[string]any
	if err := s.do("GET", "/api/config", nil, &cur); err != nil {
		return audioOK, false, err
	}
	if exe, err := os.Executable(); err == nil {
		curPrep, _ := cur["global_prep_cmd"].(string)
		if prep, ok := nightPrepCmds(curPrep, exe, night.Auto); ok {
			want["global_prep_cmd"] = prep
		}
	}
	next, changed := mergeConfig(cur, want)
	wantJSON, _ := json.Marshal(want) // map keys come out sorted: stable
	if old, _ := os.ReadFile(applied); !changed && string(old) == string(wantJSON) {
		return audioOK, false, nil
	}
	if changed {
		if err := s.do("POST", "/api/config", next, nil); err != nil {
			return audioOK, false, err
		}
	}
	// the connection usually drops while the service restarts; only an HTTP refusal means it didn't
	if err := s.do("POST", "/api/restart", nil, nil); err != nil && strings.Contains(err.Error(), "HTTP ") {
		return audioOK, false, err
	}
	_ = os.WriteFile(applied, wantJSON, 0o600)
	return audioOK, true, nil
}

func appliedPath(cfgPath string) string {
	return filepath.Join(filepath.Dir(cfgPath), "stream-applied.json")
}
