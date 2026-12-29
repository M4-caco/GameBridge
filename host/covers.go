package main

import (
	"bytes"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"image"
	_ "image/jpeg"
	"image/png"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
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

// Steam store endpoints (public, no key). Variables so tests can point them at a fake server.
var (
	coverClient      = &http.Client{Timeout: 8 * time.Second}
	steamSearchURL   = "https://store.steampowered.com/api/storesearch/?l=english&cc=US&term="
	steamItemsURL    = "https://api.steampowered.com/IStoreBrowseService/GetItems/v1/?input_json="
	steamAssetPrefix = "https://shared.akamai.steamstatic.com/store_item_assets/"
)

var notAlnum = regexp.MustCompile(`[^a-z0-9]+`)

func normName(s string) string { return notAlnum.ReplaceAllString(strings.ToLower(s), "") }

// steamAppIDByName finds a game in the Steam store by name, so games from other stores (EA, emulators,
// any .exe) can borrow its official cover. Only a name match is accepted, never just the first result.
func steamAppIDByName(name string) (string, error) {
	resp, err := coverClient.Get(steamSearchURL + url.QueryEscape(name))
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	var r struct {
		Items []struct {
			ID   int    `json:"id"`
			Name string `json:"name"`
			Type string `json:"type"`
		} `json:"items"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&r); err != nil {
		return "", err
	}
	want := normName(name)
	for _, it := range r.Items { // exact name first (skips DLCs and editions listed before the game)
		if normName(it.Name) == want {
			return fmt.Sprint(it.ID), nil
		}
	}
	for _, it := range r.Items { // then names that differ only by a suffix, e.g. "… Standard Edition"
		if n := normName(it.Name); n != "" && (strings.HasPrefix(n, want) || strings.HasPrefix(want, n)) {
			return fmt.Sprint(it.ID), nil
		}
	}
	return "", fmt.Errorf("não encontrado na loja da Steam")
}

// steamAssetURL asks the store for one of the app's current pictures (library_capsule is the portrait cover). New games
// keep them under a hashed path that the plain CDN URL doesn't reach.
func steamAssetURL(appid, asset string) (string, error) {
	q := fmt.Sprintf(`{"ids":[{"appid":%s}],"context":{"language":"english","country_code":"US"},"data_request":{"include_assets":true}}`, appid)
	resp, err := coverClient.Get(steamItemsURL + url.QueryEscape(q))
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	var r struct {
		Response struct {
			StoreItems []struct {
				Assets map[string]any `json:"assets"`
			} `json:"store_items"`
		} `json:"response"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&r); err != nil {
		return "", err
	}
	if len(r.Response.StoreItems) > 0 {
		a := r.Response.StoreItems[0].Assets
		format, _ := a["asset_url_format"].(string)
		if file, _ := a[asset].(string); file != "" {
			return steamAssetPrefix + strings.Replace(format, "${FILENAME}", file, 1), nil
		}
	}
	return "", fmt.Errorf("sem imagem")
}

// steamCover tries the store's current asset, then the classic CDN paths.
func steamCover(appid, dst string) error {
	err := fmt.Errorf("sem capa")
	if u, e := steamAssetURL(appid, "library_capsule"); e == nil {
		if err = download(coverClient, u, dst); err == nil {
			return nil
		}
	}
	for _, u := range steamCoverURLs {
		if err = download(coverClient, fmt.Sprintf(u, appid), dst); err == nil {
			return nil
		}
	}
	return err
}

// ensureCovers fills missing covers: Steam from its local cache, then its CDN; Epic from the URL in
// its catalog cache. Failures are remembered so each sync doesn't retry; the card shows a placeholder.
func ensureCovers(cfgPath, steamRoot string, games []Game) {
	for _, g := range games {
		dst := coverPath(cfgPath, g.Key())
		if fileExists(dst) || fileExists(dst+noCoverMark) {
			continue
		}
		var err error = fmt.Errorf("sem capa")
		if g.Source == "Steam" {
			if p := steamLocalCover(steamRoot, g.ID); p != "" {
				if f, e := os.Open(p); e == nil {
					err = saveCover(dst, f)
					f.Close()
				}
			}
			if err != nil {
				err = steamCover(g.ID, dst)
			}
		}
		if err != nil && g.Art != "" {
			err = download(coverClient, g.Art, dst)
		}
		if err != nil && g.Source != "Steam" { // EA, emulators, .exe: borrow the Steam store cover by name
			if id, e := steamAppIDByName(g.Name); e == nil {
				err = steamCover(id, dst)
			}
		}
		if err != nil {
			os.WriteFile(dst+noCoverMark, nil, 0o600)
		}
	}
}

// noCoverMark remembers "no cover found". Its name changes when new cover sources are added, so games
// that had none get another try (v2: Steam store lookup by name).
const noCoverMark = ".nocover-v2"

// ownCoverMark is next to a cover the owner chose.
const ownCoverMark = ".own"
