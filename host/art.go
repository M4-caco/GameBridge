package main

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"time"
)

// The wide picture ("hero") and the logo of a game. What the owner chose, here or in the phone's app, comes before what the
// Steam store has; both sides keep each other up to date with it.

func artPath(cfgPath, kind, name string) string { return coverPath(cfgPath, kind+"/"+name) }

var (
	artMu    sync.Mutex
	artTried = map[string]bool{}
)

// ensureArt gets what is missing from the Steam store, by name; what isn't there isn't asked for again until
// PRO2SIR starts again.
func ensureArt(cfgPath string, names []string) (news bool) {
	artMu.Lock()
	defer artMu.Unlock()
	for _, name := range names {
		hero, logo := artPath(cfgPath, "hero", name), artPath(cfgPath, "logo", name)
		if artTried[hero] || fileExists(hero) && fileExists(logo) {
			continue
		}
		artTried[hero] = true
		os.MkdirAll(filepath.Dir(hero), 0o700)
		id, err := steamAppIDByName(name)
		if err != nil {
			continue
		}
		heroes := []string{steamClassic + id + "/library_hero.jpg"}
		logos := []string{steamClassic + id + "/logo.png"} // without one, the name is written
		if u, err := steamAssetURL(id, "library_hero"); err == nil {
			heroes = append([]string{u}, heroes...)
		}
		h, l := steamHashedArt(id)
		if h != "" {
			heroes = append([]string{steamClassic + id + "/" + h}, heroes...)
		}
		if l != "" {
			logos = append([]string{steamClassic + id + "/" + l}, logos...)
		}
		for dst, urls := range map[string][]string{hero: heroes, logo: logos} {
			for _, u := range urls {
				if fileExists(dst) || downloadRaw(u, dst) == nil {
					news = true
					break
				}
			}
		}
	}
	return news
}

var (
	steamClassic = "https://shared.steamstatic.com/store_item_assets/steam/apps/"
	steamInfoURL = "https://api.steamcmd.net/v1/info/"
)

// steamHashedArt finds where newer games keep these pictures: the store's own answer leaves the logo out.
func steamHashedArt(id string) (hero, logo string) {
	r, err := coverClient.Get(steamInfoURL + id)
	if err != nil {
		return "", ""
	}
	defer r.Body.Close()
	type asset struct {
		Image struct {
			English string `json:"english"`
		} `json:"image"`
	}
	var in struct {
		Data map[string]struct {
			Common struct {
				Assets struct {
					Hero asset `json:"library_hero"`
					Logo asset `json:"library_logo"`
				} `json:"library_assets_full"`
			} `json:"common"`
		} `json:"data"`
	}
	json.NewDecoder(io.LimitReader(r.Body, 4<<20)).Decode(&in)
	a := in.Data[id].Common.Assets
	return a.Hero.Image.English, a.Logo.Image.English
}

// ownArt is the one the owner chose. When he goes back to the automatic one, ".auto" says since when.
func ownArt(cfgPath, kind, name string) string { return artPath(cfgPath, "own-"+kind, name) }

// artFile is the picture to show, or "".
func artFile(cfgPath, kind, name string) string {
	for _, p := range []string{ownArt(cfgPath, kind, name), artPath(cfgPath, kind, name)} {
		if fileExists(p) {
			return p
		}
	}
	return ""
}

// stamp is when a file was last changed, in milliseconds; 0 when there is none.
func stamp(path string) int64 {
	st, err := os.Stat(path)
	if err != nil {
		return 0
	}
	return st.ModTime().UnixMilli()
}

// setArt changes the owner's choice, made at that time; no picture = back to the automatic one.
func setArt(cfgPath, kind, name string, b []byte, at time.Time) error {
	if kind != "hero" && kind != "logo" || name == "" {
		return errors.New("imagem desconhecida")
	}
	p := ownArt(cfgPath, kind, name)
	os.MkdirAll(filepath.Dir(p), 0o700)
	put, gone := p, p+".auto"
	if len(b) == 0 {
		put, gone = gone, put
	} else if _, _, err := image.DecodeConfig(bytes.NewReader(b)); err != nil {
		return errors.New("não consegui abrir essa imagem")
	}
	if err := replaceFile(put, b); err != nil {
		return err
	}
	os.Remove(gone)
	return os.Chtimes(put, at, at)
}

// moveArt follows a game that got another name.
func moveArt(cfgPath, from, to string) {
	for _, kind := range []string{"hero", "logo"} {
		for _, end := range []string{"", ".auto"} {
			os.Rename(ownArt(cfgPath, kind, from)+end, ownArt(cfgPath, kind, to)+end)
		}
	}
}

// phoneArt says, for each game, when its pictures were chosen (negative: when it went back to the automatic one).
func (a *App) phoneArt() map[string]map[string]int64 {
	games, _ := scanAll(a.Cfg())
	out := map[string]map[string]int64{}
	for _, g := range games {
		for _, kind := range []string{"hero", "logo"} {
			p := ownArt(a.path, kind, g.Name)
			at := stamp(p)
			if at == 0 {
				at = -stamp(p + ".auto")
			}
			if at != 0 {
				if out[g.Name] == nil {
					out[g.Name] = map[string]int64{}
				}
				out[g.Name][kind] = at
			}
		}
	}
	return out
}

// artHandler lets a phone that knows the token get and send the pictures chosen for the games. Every request is signed
// as a whole. One heard on the network and repeated changes nothing: only a newer choice is taken.
func (a *App) artHandler(token string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 4<<20))
		sum := sha256.Sum256(b)
		if token == "" || err != nil || !hmac.Equal([]byte(r.Header.Get("X-GB-Sign")), []byte(sign(token, r.Method+" "+r.URL.RequestURI()+" "+hex.EncodeToString(sum[:])))) {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		q := r.URL.Query()
		kind, name := q.Get("kind"), q.Get("name")
		switch {
		case r.URL.Path == "/art/list":
			w.Header().Set("Content-Type", "application/json")
			json.NewEncoder(w).Encode(a.phoneArt())
		case r.Method == http.MethodPost:
			ms, _ := strconv.ParseInt(q.Get("at"), 10, 64)
			at, p := time.UnixMilli(min(ms, time.Now().UnixMilli())), ownArt(a.path, kind, name)
			if at.UnixMilli() <= max(stamp(p), stamp(p+".auto")) {
				return
			}
			if err := setArt(a.path, kind, name, b, at); err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
			}
		default:
			http.ServeFile(w, r, ownArt(a.path, kind, name)) // both are hashed: no path traversal
		}
	})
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
