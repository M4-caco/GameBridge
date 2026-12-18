package main

import (
	"os"
	"path/filepath"
	"strings"
	"time"
)

// sunshineDir is where the host (Apollo) installer puts the program and its log (config\sunshine.log).
func sunshineDir() string {
	pf := os.Getenv("ProgramFiles")
	if pf == "" {
		pf = `C:\Program Files`
	}
	return filepath.Join(pf, "Apollo")
}

// streamBlocked reads the end of Sunshine's log: "Initial Ping Timeout" right after a client connected
// means the phone's video/audio packets never reached the PC, almost always the Windows firewall.
func streamBlocked(logText string, now time.Time) bool {
	lines := strings.Split(logText, "\n")
	for i := len(lines) - 1; i >= 0 && i >= len(lines)-80; i-- {
		l := lines[i]
		if strings.Contains(l, "Initial Ping Timeout") {
			// [2026-12-18 09:50:18.067]: Error: Initial Ping Timeout
			if len(l) > 24 && l[0] == '[' {
				if t, err := time.ParseInLocation("2006-01-02 15:04:05", l[1:20], time.Local); err == nil {
					return now.Sub(t) < 30*time.Minute
				}
			}
			return true
		}
		if strings.Contains(l, "CLIENT CONNECTED") && i < len(lines)-1 && !strings.Contains(strings.Join(lines[i:], "\n"), "Ping Timeout") {
			continue
		}
	}
	return false
}

func sunshineStreamBlocked() bool {
	f, err := os.Open(filepath.Join(sunshineDir(), "config", "sunshine.log"))
	if err != nil {
		return false
	}
	defer f.Close()
	st, _ := f.Stat()
	const tail = 64 << 10
	if st != nil && st.Size() > tail {
		f.Seek(st.Size()-tail, 0)
	}
	buf := make([]byte, tail)
	n, _ := f.Read(buf)
	return streamBlocked(string(buf[:n]), time.Now())
}
