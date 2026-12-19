package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestSetupModeAndCopy(t *testing.T) {
	if !isSetupMode(`C:\Users\x\Downloads\PRO2SIR-Setup.exe`, nil) || !isSetupMode(`C:\t\PRO2SIR-Setup-update.exe`, nil) {
		t.Fatal("setup name not detected")
	}
	if isSetupMode(`C:\Users\x\AppData\Local\Programs\PRO2SIR\PRO2SIR.exe`, []string{"--minimized"}) {
		t.Fatal("installed app must not run the installer")
	}
	if !isSetupMode(`PRO2SIR.exe`, []string{"--install"}) || !isSilent([]string{"/VERYSILENT", "/NORESTART"}) || isSilent(nil) {
		t.Fatal("flags")
	}
	dir := t.TempDir()
	src, dst := filepath.Join(dir, "a.exe"), filepath.Join(dir, "PRO2SIR.exe")
	os.WriteFile(src, []byte("novo"), 0o755)
	os.WriteFile(dst, []byte("velho"), 0o755)
	if err := copyWithRetry(src, dst); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(dst); string(b) != "novo" {
		t.Fatal("not replaced")
	}
	if _, err := os.Stat(dst + ".old"); err == nil {
		t.Fatal("leftover .old")
	}
}
