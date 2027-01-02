package main

import (
	"crypto/md5"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf16"
)

// The parts PRO2SIR needs (streaming service, drivers) are installed and removed by a second copy of itself that
// Windows starts with the administrator's permission. That copy downloads straight into a folder only administrators
// can change, so nothing it runs can be swapped between the check and the run.

// partsState is what that copy tells the window while it works.
type partsState struct {
	PID   uint32 `json:"pid"` // the window ignores what an earlier run left
	Step  string `json:"step"`
	Error string `json:"error"`
}

func stateFile(dir string) string { return filepath.Join(dir, "andamento.json") }

func (s partsState) save(dir string) {
	b, _ := json.Marshal(s)
	tmp := stateFile(dir) + ".new" // the window may be reading it
	if os.WriteFile(tmp, b, 0o644) == nil {
		os.Rename(tmp, stateFile(dir))
	}
}

func readState(dir string, pid uint32) (s partsState) {
	b, _ := os.ReadFile(stateFile(dir))
	if json.Unmarshal(b, &s) != nil || s.PID != pid {
		return partsState{}
	}
	return s
}

// brought records which parts PRO2SIR itself installed on this PC: only those are ever hidden or removed.
type brought map[string]bool

func recordFile(dir string) string { return filepath.Join(dir, "instalado.json") }

func readBrought(dir string) brought {
	b, _ := os.ReadFile(recordFile(dir))
	r := brought{}
	if json.Unmarshal(b, &r) != nil || r == nil {
		return brought{}
	}
	return r
}

func (r brought) save(dir string) error {
	b, _ := json.Marshal(r)
	return os.WriteFile(recordFile(dir), b, 0o644)
}

// names lists the parts in the window's words.
func (r brought) names() (out []string) {
	for _, p := range [][2]string{{"service", "serviço de transmissão"}, {"display", "tela virtual"}, {"gamepad", "controle virtual"}, {"audio", "alto-falante virtual"}, {"cpu", "leitor de temperatura"}} {
		if r[p[0]] {
			out = append(out, p[1])
		}
	}
	return out
}

// serviceFolder is the folder of the service whose program is imagePath ("<folder>\tools\sunshinesvc.exe").
func serviceFolder(imagePath string) string {
	p := strings.Trim(strings.TrimSpace(imagePath), `"`)
	i := strings.LastIndex(strings.ToLower(p), `\tools\`)
	if i <= 0 {
		return ""
	}
	return p[:i]
}

// withoutDir takes dir and the folders inside it out of a PATH.
func withoutDir(path, dir string) string {
	var keep []string
	for _, p := range strings.Split(path, ";") {
		if l := strings.ToLower(p) + `\`; !strings.HasPrefix(l, strings.ToLower(dir)+`\`) {
			keep = append(keep, p)
		}
	}
	return strings.Join(keep, ";")
}

// trayNotices are the names under which Windows keeps the notifications of a program's tray icon (the first one it
// makes). Before Windows 11 22H2 it is a hash of the path; since then, the number Windows gave to the icon.
func trayNotices(path string, icons []string) []string {
	var b []byte
	for _, u := range utf16.Encode([]rune(path + ".0")) {
		b = binary.LittleEndian.AppendUint16(b, u)
	}
	h := md5.Sum(b)
	names := []string{fmt.Sprintf("Microsoft.Explorer.Notification.{%08X-%04X-%04X-%X-%X}", binary.LittleEndian.Uint32(h[:]), binary.LittleEndian.Uint16(h[4:]), binary.LittleEndian.Uint16(h[6:]), h[8:10], h[10:])}
	for _, id := range icons {
		names = append(names, "NotifyIconGeneratedAumid_"+id)
	}
	return names
}

// fetchFile gets a whole file, telling the progress.
func fetchFile(url string) ([]byte, error) {
	resp, err := (&http.Client{Timeout: 15 * time.Minute}).Get(url)
	if err != nil {
		return nil, fmt.Errorf("sem internet para baixar o que falta: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("download: HTTP %d", resp.StatusCode)
	}
	data, err := io.ReadAll(&progressReader{r: resp.Body, total: resp.ContentLength})
	if err != nil {
		return nil, fmt.Errorf("o download parou no meio: %w", err)
	}
	return data, nil
}

// pinned is a file that runs with full rights: always this exact one.
type pinned struct{ url, sha256 string }

func (p pinned) get() ([]byte, error) {
	data, err := fetchFile(p.url)
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(data)
	if got := hex.EncodeToString(sum[:]); got != p.sha256 {
		log.Printf("%s: %d bytes, sha256 %s", p.url, len(data), got)
		return nil, errors.New("o arquivo baixado não é o esperado")
	}
	return data, nil
}
