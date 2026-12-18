package main

import "testing"

func TestStreamSettingsAndMerge(t *testing.T) {
	want, ok := streamSettings(false, true)
	if !ok || want["virtual_sink"] != "CABLE Input" || want["headless_mode"] != "enabled" || want["system_tray"] != "disabled" {
		t.Fatalf("cable: %v %v", want, ok)
	}
	if w, ok := streamSettings(true, true); !ok || w["virtual_sink"] != "" {
		t.Fatalf("steam speakers should use Sunshine default: %v", w)
	}
	if _, ok := streamSettings(false, false); ok {
		t.Fatal("no virtual device must report audio not ok")
	}
	cur := map[string]any{"status": true, "version": "x", "platform": "windows", "sunshine_name": "PC", "dd_configuration_option": "verify_only"}
	out, changed := mergeConfig(cur, map[string]string{"dd_configuration_option": "verify_only", "dd_hdr_option": "auto"})
	if !changed || out["sunshine_name"] != "PC" || out["dd_hdr_option"] != "auto" || out["status"] != nil {
		t.Fatalf("merge: %v %v", out, changed)
	}
	if _, changed := mergeConfig(out, map[string]string{"dd_hdr_option": "auto"}); changed {
		t.Fatal("second merge should be a no-op")
	}
}
