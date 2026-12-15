package main

import (
	"bytes"
	"crypto/sha1"
	"encoding/hex"
	"fmt"
	"image"
	_ "image/jpeg"
	"image/png"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"time"
)

// Covers are stored as PNG (the format Sunshine requires for app images) next to config.json.
func coverPath(cfgPath, key string) string {
	h := sha1.Sum([]byte(key))
	return filepath.Join(filepath.Dir(cfgPath), "covers", hex.EncodeToString(h[:8])+".png")
}

// saveCover decodes a JPEG/PNG and stores it as PNG.
func saveCover(dst string, r io.Reader) error {
	img, _, err := image.Decode(io.LimitReader(r, 20<<20))
	if err != nil {
		return fmt.Errorf("imagem inválida (use PNG ou JPG): %w", err)
	}
	if b := img.Bounds(); b.Dx() < 16 || b.Dy() < 16 {
		return fmt.Errorf("imagem pequena demais")
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
		return err
	}
	tmp := dst + ".tmp"
	if err := os.WriteFile(tmp, buf.Bytes(), 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, dst)
}

// steamCoverURLs are Steam's public portrait library images, newest CDN first.
var steamCoverURLs = []string{
	"https://shared.steamstatic.com/store_item_assets/steam/apps/%s/library_600x900.jpg",
	"https://cdn.cloudflare.steamstatic.com/steam/apps/%s/library_600x900.jpg",
}

// fetchSteamCover downloads the official cover for a Steam appid. Some apps (tools) have none.
func fetchSteamCover(client *http.Client, appid, dst string) error {
	var last error
	for _, f := range steamCoverURLs {
		resp, err := client.Get(fmt.Sprintf(f, appid))
		if err != nil {
			last = err
			continue
		}
		if resp.StatusCode != 200 {
			resp.Body.Close()
			last = fmt.Errorf("HTTP %d", resp.StatusCode)
			continue
		}
		err = saveCover(dst, resp.Body)
		resp.Body.Close()
		return err
	}
	return last
}

// ensureCovers fills missing Steam covers; failures are ignored (the card shows a placeholder).
func ensureCovers(cfgPath string, games []Game) {
	client := &http.Client{Timeout: 8 * time.Second}
	for _, g := range games {
		dst := coverPath(cfgPath, g.Key())
		if g.Source != "Steam" {
			continue
		}
		if _, err := os.Stat(dst); err == nil {
			continue
		}
		if _, err := os.Stat(dst + ".none"); err == nil {
			continue
		}
		if fetchSteamCover(client, g.ID, dst) != nil {
			os.WriteFile(dst+".none", nil, 0o600) // don't retry every sync
		}
	}
}
