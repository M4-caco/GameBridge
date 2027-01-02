package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

func TestServiceFolder(t *testing.T) {
	for path, want := range map[string]string{
		`"C:\Program Files\Apollo\tools\sunshinesvc.exe"`:            `C:\Program Files\Apollo`,
		`C:\Program Files\PRO2SIR\Transmissao\tools\sunshinesvc.exe`: `C:\Program Files\PRO2SIR\Transmissao`,
		`"D:\Tools\Jogos\Tools\sunshinesvc.exe"`:                     `D:\Tools\Jogos`,
		`C:\Windows\system32\svchost.exe -k x`:                       "",
		"":                                                           "",
	} {
		if got := serviceFolder(path); got != want {
			t.Errorf("%s: %q, want %q", path, got, want)
		}
	}
}

func TestWithoutDir(t *testing.T) {
	const own = `C:\Program Files\PRO2SIR\Transmissao`
	path := `%SystemRoot%\system32;C:\Program Files\PRO2SIR\Transmissao2;` + own + `;C:\Jogos;c:\program files\pro2sir\transmissao\tools`
	if got := withoutDir(path, own); got != `%SystemRoot%\system32;C:\Program Files\PRO2SIR\Transmissao2;C:\Jogos` {
		t.Fatal(got)
	}
}

// The file with the wrong content must never reach the disk, and an earlier run's state must not be taken for this one's.
func TestPinnedAndState(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("instalador")) }))
	defer srv.Close()
	if b, err := (pinned{srv.URL, "3cd492e850ae757a18f455783b25fe60f15354d84c1002fe987a15b18531c5c6"}).get(); err != nil || string(b) != "instalador" {
		t.Fatal(err)
	}
	if _, err := (pinned{srv.URL, strings.Repeat("0", 64)}).get(); err == nil {
		t.Fatal("another file was accepted")
	}
	dir := t.TempDir()
	partsState{PID: 7, Step: "Instalando"}.save(dir)
	if s := readState(dir, 7); s.Step != "Instalando" {
		t.Fatalf("%+v", s)
	}
	if s := readState(dir, 8); s != (partsState{}) {
		t.Fatalf("another run's state: %+v", s)
	}
	if r := readBrought(dir); r == nil || len(r.names()) != 0 {
		t.Fatalf("no record means PRO2SIR brought nothing: %v", r)
	}
	os.WriteFile(recordFile(dir), []byte("null"), 0o644)
	readBrought(dir)["service"] = true // a broken record must not be a nil map
	r := brought{"audio": true, "service": true, "pawnio": true}
	if r.save(dir); strings.Join(readBrought(dir).names(), ", ") != "serviço de transmissão, alto-falante virtual" {
		t.Fatal(readBrought(dir).names())
	}
}

// Names seen on a real Windows Server 2022 and 2025.
func TestTrayNotices(t *testing.T) {
	got := trayNotices(`{6D809377-6AF0-444B-8957-A3773F02200E}\Apollo\sunshine.exe`, []string{"12352514779777295312"})
	if strings.Join(got, " ") != "Microsoft.Explorer.Notification.{5CF8F2C1-7415-B902-85D7-65535BD28AFD} NotifyIconGeneratedAumid_12352514779777295312" {
		t.Fatal(got)
	}
}
