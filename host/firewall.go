package main

import (
	"os"
	"path/filepath"
	"strconv"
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

// siteAllowed reads Windows' firewall rules (as the registry has them) and says whether phones can reach exe on webPort;
// blocks are the names of the rules that stop them, left when someone says no to Windows' own question.
func siteAllowed(rules []string, exe string) (ok bool, blocks []string) {
	for _, r := range rules {
		f := map[string]string{}
		for _, part := range strings.Split(r, "|") {
			if k, v, found := strings.Cut(part, "="); found {
				f[k] = v
			}
		}
		if !strings.EqualFold(os.ExpandEnv(f["App"]), exe) || f["Dir"] != "In" || !strings.EqualFold(f["Active"], "TRUE") || (f["Protocol"] != "" && f["Protocol"] != "17") {
			continue
		}
		if f["Action"] == "Block" {
			blocks = append(blocks, f["Name"])
		} else if f["LPort"] == "" || f["LPort"] == strconv.Itoa(webPort) {
			ok = true
		}
	}
	return ok && len(blocks) == 0, blocks
}
