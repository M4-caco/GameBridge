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

// download saves an image from url as the cover PNG.
func download(client *http.Client, url, dst string) error {
	resp, err := client.Get(url)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	return saveCover(dst, resp.Body)
}

// steamLocalCover finds the portrait cover the Steam client already cached. Newer clients keep it in
// librarycache/<appid>/[<hash>/]library_600x900.jpg, older ones in librarycache/<appid>_library_600x900.jpg.
func steamLocalCover(steamRoot, appid string) string {
	if steamRoot == "" {
		return ""
	}
	lc := filepath.Join(steamRoot, "appcache", "librarycache")
	for _, pat := range []string{
		filepath.Join(lc, appid, "library_600x900*.jpg"),
		filepath.Join(lc, appid, "*", "library_600x900*.jpg"),
		filepath.Join(lc, appid+"_library_600x900*.jpg"),
		filepath.Join(lc, appid, "library_capsule*.jpg"),
		filepath.Join(lc, appid, "*", "library_capsule*.jpg"),
	} {
		if m, _ := filepath.Glob(pat); len(m) > 0 {
			return m[0]
		}
	}
	return ""
}

// ensureCovers fills missing covers: Steam from its local cache, then its CDN; Epic from the URL in
// its catalog cache. Failures are remembered so each sync doesn't retry; the card shows a placeholder.
func ensureCovers(cfgPath, steamRoot string, games []Game) {
	client := &http.Client{Timeout: 8 * time.Second}
	for _, g := range games {
		dst := coverPath(cfgPath, g.Key())
		if fileExists(dst) || fileExists(dst+".nocover") {
			continue
		}
		var err error = fmt.Errorf("sem capa")
		switch {
		case g.Source == "Steam":
			if p := steamLocalCover(steamRoot, g.ID); p != "" {
				if f, e := os.Open(p); e == nil {
					err = saveCover(dst, f)
					f.Close()
				}
			}
			for _, u := range steamCoverURLs {
				if err == nil {
					break
				}
				err = download(client, fmt.Sprintf(u, g.ID), dst)
			}
		case g.Art != "":
			err = download(client, g.Art, dst)
		}
		if err != nil {
			os.WriteFile(dst+".nocover", nil, 0o600)
		}
	}
}
