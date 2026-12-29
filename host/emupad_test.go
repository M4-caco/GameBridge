package main

import (
	"strings"
	"testing"
)

func TestEmulatorPad(t *testing.T) {
	const before = "[Audio]\r\nplayer_0_button_a=keep\r\n[Controls]\r\nenable_raw_input=false\r\nplayer_0_button_a\\default=true\r\nplayer_0_button_a=\"engine:keyboard,code:67\"\r\nplayer_1_button_a=\"engine:keyboard,code:67\"\r\n[Core]\r\nx=1\r\n"
	for _, layout := range []string{emuPadXbox, emuPadNintendo} {
		out, err := setEmuPad(before, layout)
		if err != nil {
			t.Fatal(err)
		}
		if again, _ := setEmuPad(out, layout); again != out {
			t.Errorf("%s: setting it twice must change nothing:\n%s", layout, again)
		}
		controls, _, _ := strings.Cut(strings.SplitN(out, "[Controls]", 2)[1], "[Core]")
		for _, want := range []string{"player_0_type=0\r\n", "player_0_button_a\\default=false\r\n", "player_0_lstick=\"engine:sdl", "player_1_button_a=\"engine:keyboard,code:67\"\r\n", "enable_raw_input=false\r\n"} {
			if !strings.Contains(controls, want) {
				t.Errorf("%s: missing %q in\n%s", layout, want, controls)
			}
		}
		if strings.Count(controls, "player_0_button_a=") != 1 || !strings.HasPrefix(out, "[Audio]\r\nplayer_0_button_a=keep\r\n") || !strings.HasSuffix(out, "[Core]\r\nx=1\r\n") {
			t.Errorf("%s: only the controls may change:\n%s", layout, out)
		}
		if got := readEmuPad(controls); got != layout {
			t.Errorf("read back %q, want %q", got, layout)
		}
	}
	if got := readEmuPad(before); got != emuPadOther {
		t.Errorf("a keyboard: %q", got)
	}
	// as the user's Fritchii saves it
	if got := readEmuPad(`player_0_button_a="engine:sdl,button:1,port:0,guid:030000005e0400008e02000014017801"`); got != emuPadNintendo {
		t.Errorf("%q", got)
	}
	if _, err := setEmuPad("[Audio]\nx=1\n", emuPadXbox); err == nil {
		t.Error("a file without the controls section")
	}
}
