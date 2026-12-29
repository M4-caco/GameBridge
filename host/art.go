package main

import (
	"bytes"
	"fmt"
	"image"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sync"
)

// The wide picture and the logo of a game, for the page in the browser: the phone's app finds its own.

func artPath(cfgPath, kind, name string) string { return coverPath(cfgPath, kind+"/"+name) }

var (
	artMu    sync.Mutex
	artTried = map[string]bool{}
)

// ensureArt gets what is missing from the Steam store, by name; what isn't there isn't asked for again until
// PRO2SIR starts again.
func ensureArt(cfgPath string, names []string) {
	artMu.Lock()
	defer artMu.Unlock()
	for _, name := range names {
		hero, logo := artPath(cfgPath, "hero", name), artPath(cfgPath, "logo", name)
		if artTried[hero] || fileExists(hero) {
			continue
		}
		artTried[hero] = true
		os.MkdirAll(filepath.Dir(hero), 0o700)
		id, err := steamAppIDByName(name)
		if err != nil {
			continue
		}
		urls := []string{"https://shared.steamstatic.com/store_item_assets/steam/apps/" + id + "/library_hero.jpg"}
		if u, e := steamAssetURL(id, "library_hero"); e == nil {
			urls = append([]string{u}, urls...)
		}
		for _, u := range urls {
			if downloadRaw(u, hero) == nil {
				break
			}
		}
		downloadRaw("https://shared.steamstatic.com/store_item_assets/steam/apps/"+id+"/logo.png", logo) // without one, the page writes the name
	}
}

func downloadRaw(url, dst string) error {
	r, err := coverClient.Get(url)
	if err != nil {
		return err
	}
	defer r.Body.Close()
	b, err := io.ReadAll(io.LimitReader(r.Body, 4<<20))
	if err != nil {
		return err
	}
	if r.StatusCode != http.StatusOK {
		return fmt.Errorf("HTTP %d", r.StatusCode)
	}
	if _, _, err := image.DecodeConfig(bytes.NewReader(b)); err != nil {
		return err
	}
	return replaceFile(dst, b)
}
