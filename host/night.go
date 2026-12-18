package main

import (
	"encoding/json"
	"strings"
	"sync"
)

var openRGBFound = sync.OnceValue(func() bool { return findOpenRGB() != "" }) // registry scan; once per run

const nightMarker = " night on" // identifies PRO2SIR's entry in Sunshine's global_prep_cmd

// nightPrepCmds returns Sunshine's global_prep_cmd (a JSON list stored as text) with PRO2SIR's
// night-mode entry added (auto) or removed, keeping the user's other commands. ok=false: cur isn't
// valid JSON, so it must be left alone.
func nightPrepCmds(cur, exe string, auto bool) (string, bool) {
	var list []map[string]any
	if strings.TrimSpace(cur) != "" {
		if err := json.Unmarshal([]byte(cur), &list); err != nil {
			return cur, false
		}
	}
	kept := list[:0]
	for _, c := range list {
		if do, _ := c["do"].(string); strings.Contains(do, "PRO2SIR") && strings.HasSuffix(do, nightMarker) {
			continue
		}
		kept = append(kept, c)
	}
	if auto {
		q := `"` + exe + `"`
		kept = append(kept, map[string]any{"do": q + nightMarker, "undo": q + " night off", "elevated": false})
	}
	if len(kept) == 0 {
		return "", true // empty value: Sunshine drops the key
	}
	b, _ := json.Marshal(kept)
	return string(b), true
}
