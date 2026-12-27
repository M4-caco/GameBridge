package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestRemoveLater(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "pasta com espaço")
	if err := os.MkdirAll(filepath.Join(dir, "Moonlight"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := removeLater(dir); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 40; i++ {
		if _, err := os.Stat(dir); os.IsNotExist(err) {
			return
		}
		time.Sleep(250 * time.Millisecond)
	}
	t.Fatal("uninstalling left the folder behind")
}
