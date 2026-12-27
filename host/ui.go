package main

import (
	"crypto/rand"
	"crypto/subtle"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime/debug"
	"strings"
	"time"
)

//go:embed ui/index.html
var indexHTML string

// UI serves the GameBridge window on 127.0.0.1 only. Every request must carry the random
// per-run token, and the Host header must be our loopback address (blocks DNS rebinding).
type UI struct {
	onQuit func() // set by the tray; lets a newer version close this one politely
	app    *App
	token  string
	addr   string
}

// uiPort is fixed (with a random fallback) and the token is kept on disk, so a window that is
// already open keeps working after GameBridge restarts or updates.
const uiPort = "127.0.0.1:47995"

func NewUI(app *App) (*UI, net.Listener, error) {
	ln, err := net.Listen("tcp", uiPort)
	if err != nil {
		if ln, err = net.Listen("tcp", "127.0.0.1:0"); err != nil {
			return nil, nil, err
		}
	}
	tokFile := filepath.Join(filepath.Dir(app.path), "ui.token")
	tok, _ := os.ReadFile(tokFile)
	if _, err := hex.DecodeString(string(tok)); err != nil || len(tok) != 32 {
		b := make([]byte, 16)
		if _, err := rand.Read(b); err != nil {
			return nil, nil, err
		}
		tok = []byte(hex.EncodeToString(b))
		_ = os.WriteFile(tokFile, tok, 0o600)
	}
	return &UI{app: app, token: string(tok), addr: ln.Addr().String()}, ln, nil
}

func (u *UI) URL() string { return "http://" + u.addr + "/?t=" + u.token }

func (u *UI) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		if !u.ok(r.URL.Query().Get("t")) {
			http.Error(w, "acesso negado", http.StatusForbidden)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; img-src 'self' data:; style-src 'unsafe-inline'; script-src 'unsafe-inline'")
		fmt.Fprint(w, strings.Replace(indexHTML, "{{TOKEN}}", u.token, 1))
	})
	// Covers are <img> sources, which cannot send headers, so this route takes the token in the query.
	mux.HandleFunc("GET /cover", func(w http.ResponseWriter, r *http.Request) {
		if !u.ok(r.URL.Query().Get("t")) {
			http.Error(w, "acesso negado", http.StatusForbidden)
			return
		}
		w.Header().Set("Cache-Control", "no-cache")
		http.ServeFile(w, r, coverPath(u.app.path, r.URL.Query().Get("k"))) // key is hashed: no path traversal
	})
	api := func(pattern string, h func(r *http.Request) (any, error)) {
		mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
			if !u.ok(r.Header.Get("X-GB-Token")) {
				http.Error(w, "acesso negado", http.StatusForbidden)
				return
			}
			defer func() { // a bug in one action must answer with a message, not drop the connection
				if p := recover(); p != nil {
					log.Printf("PANIC %s: %v\n%s", pattern, p, debug.Stack())
					w.WriteHeader(http.StatusInternalServerError)
					json.NewEncoder(w).Encode(map[string]string{"error": fmt.Sprintf("erro interno (%v); detalhes em gamebridge.log", p)})
				}
			}()
			out, err := h(r)
			if err != nil {
				log.Printf("%s: %v", pattern, err)
			}
			w.Header().Set("Content-Type", "application/json")
			if err != nil {
				w.WriteHeader(http.StatusBadRequest)
				json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
				return
			}
			json.NewEncoder(w).Encode(out)
		})
	}
	body := func(r *http.Request, v any) error {
		return json.NewDecoder(http.MaxBytesReader(nil, r.Body, 64<<10)).Decode(v)
	}

	api("GET /api/status", func(r *http.Request) (any, error) {
		st, msg := u.app.SunshineState()
		_, slot, pad := readPad()
		c := u.app.Cfg()
		return map[string]any{
			"sunshine": st, "sunshineMsg": msg, "user": c.SunshineUser,
			"pad": pad, "padSlot": slot + 1, "foreground": foregroundExe(),
			"mapping": c.MappingEnabled, "mapStatus": u.app.MapStatus(), "pair": u.app.Pair(),
			"profiles": c.Profiles, "emulators": c.Emulators, "autostart": isAutostart(),
			"streamBlocked": sunshineStreamBlocked(), "audioMissing": audioMissing.Load(), "version": version, "cpuTempOK": currentMetrics().CPUTemp >= 0,
			"night": c.Night, "openrgb": c.Night.OpenRGBExe != "" || openRGBFound(), "keepMonitors": c.KeepMonitors, "guestOnly": c.GuestOnly, "remote": currentRemote(),
		}, nil
	})
	api("GET /api/ping", func(r *http.Request) (any, error) { return map[string]any{"ok": true, "version": version}, nil })
	api("POST /api/quit", func(r *http.Request) (any, error) {
		if u.onQuit != nil {
			go func() { time.Sleep(200 * time.Millisecond); u.onQuit() }() // answer first, then exit
		}
		return map[string]bool{"ok": true}, nil
	})
	api("POST /api/login", func(r *http.Request) (any, error) {
		var in struct{ User, Pass string }
		if err := body(r, &in); err != nil {
			return nil, err
		}
		return map[string]bool{"ok": true}, u.app.Login(in.User, in.Pass)
	})
	api("POST /api/setup", func(r *http.Request) (any, error) {
		var in struct{ User, Pass, Confirm string }
		if err := body(r, &in); err != nil {
			return nil, err
		}
		return map[string]bool{"ok": true}, u.app.CreateAccount(in.User, in.Pass, in.Confirm)
	})
	api("POST /api/firewall", func(r *http.Request) (any, error) {
		return map[string]bool{"ok": true}, allowSunshineInFirewall()
	})
	api("POST /api/update", func(r *http.Request) (any, error) {
		started, latest, err := updateNow(func() {
			if u.onQuit != nil {
				u.onQuit()
			}
		})
		return map[string]any{"started": started, "latest": latest, "current": buildOf(version)}, err
	})
	api("POST /api/audio/install", func(r *http.Request) (any, error) {
		return map[string]bool{"ok": true}, installHostParts(map[string]bool{"audio": true})
	})
	api("POST /api/night", func(r *http.Request) (any, error) {
		var in struct{ On bool }
		if err := body(r, &in); err != nil {
			return nil, err
		}
		return map[string]bool{"ok": true}, applyNight(u.app.path, u.app.Cfg().Night, in.On)
	})
	api("POST /api/invite", func(r *http.Request) (any, error) {
		var in struct{ Name string }
		if err := body(r, &in); err != nil {
			return nil, err
		}
		code, err := u.app.CreateInvite(in.Name)
		return map[string]string{"code": code}, err
	})
	api("POST /api/guest/connect", func(r *http.Request) (any, error) {
		var in struct{ Code string }
		if err := body(r, &in); err != nil {
			return nil, err
		}
		name, err := u.app.GuestConnect(in.Code)
		return map[string]string{"name": name}, err
	})
	api("GET /api/guest/state", func(r *http.Request) (any, error) { return map[string]string{"step": step()}, nil })
	api("GET /api/needs", func(r *http.Request) (any, error) { return needs(u.app.Cfg().GuestOnly, checkParts()), nil })
	api("POST /api/needs", func(r *http.Request) (any, error) {
		return map[string]bool{"ok": true}, installNeeds(u.app.Cfg().GuestOnly)
	})
	api("POST /api/role", func(r *http.Request) (any, error) {
		var in struct{ Guest bool }
		if err := body(r, &in); err != nil {
			return nil, err
		}
		return map[string]bool{"ok": true}, u.app.update(func(c *Config) { c.GuestOnly = in.Guest })
	})
	api("GET /api/guest/games", func(r *http.Request) (any, error) {
		host := u.app.Cfg().GuestHostName
		if len(u.app.Cfg().GuestAddrs) == 0 {
			return map[string]any{"host": "", "games": []string{}}, nil
		}
		games, err := u.app.GuestGames()
		return map[string]any{"host": host, "games": games}, err
	})
	api("POST /api/guest/play", func(r *http.Request) (any, error) {
		var in struct{ Game string }
		if err := body(r, &in); err != nil {
			return nil, err
		}
		return map[string]bool{"ok": true}, u.app.GuestPlay(in.Game)
	})
	api("GET /api/guests", func(r *http.Request) (any, error) {
		s, err := u.app.client()
		if err != nil {
			return nil, err
		}
		return s.Guests()
	})
	api("POST /api/guests/pair", func(r *http.Request) (any, error) {
		var in struct{ Pin, Name string }
		if err := body(r, &in); err != nil {
			return nil, err
		}
		s, err := u.app.client()
		if err != nil {
			return nil, err
		}
		return map[string]bool{"ok": true}, s.PairGuest(in.Pin, in.Name)
	})
	api("POST /api/guests/remove", func(r *http.Request) (any, error) {
		var in struct{ UUID string }
		if err := body(r, &in); err != nil {
			return nil, err
		}
		s, err := u.app.client()
		if err != nil {
			return nil, err
		}
		return map[string]bool{"ok": true}, s.RemoveGuest(in.UUID)
	})
	api("POST /api/screens", func(r *http.Request) (any, error) {
		var in struct{ Keep bool }
		if err := body(r, &in); err != nil {
			return nil, err
		}
		return map[string]bool{"ok": true}, u.app.SetKeepMonitors(in.Keep)
	})
	api("POST /api/night/config", func(r *http.Request) (any, error) {
		var in struct {
			Auto             bool
			Profile, Restore string
		}
		if err := body(r, &in); err != nil {
			return nil, err
		}
		return map[string]bool{"ok": true}, u.app.SetNight(in.Auto, in.Profile, in.Restore)
	})
	api("POST /api/night/openrgb", func(r *http.Request) (any, error) {
		p, ok := pickExe()
		if !ok {
			return map[string]string{}, nil
		}
		return map[string]string{"path": p}, u.app.update(func(c *Config) { c.Night.OpenRGBExe = p })
	})
	api("POST /api/autostart", func(r *http.Request) (any, error) {
		var in struct{ On bool }
		if err := body(r, &in); err != nil {
			return nil, err
		}
		return map[string]bool{"ok": true}, setAutostart(in.On)
	})
	api("POST /api/sunshine/install", func(r *http.Request) (any, error) {
		return map[string]bool{"ok": true}, installHostParts(map[string]bool{"service": true})
	})
	api("POST /api/sunshine/start", func(r *http.Request) (any, error) { return map[string]bool{"ok": true}, startSunshine() })
	api("GET /api/games", func(r *http.Request) (any, error) {
		games, errs := scanAll(u.app.Cfg())
		inSun := map[string]bool{}
		if s, err := u.app.client(); err == nil {
			var res struct{ Apps []struct{ Name string } }
			if s.do("GET", "/api/apps", nil, &res) == nil {
				for _, a := range res.Apps {
					inSun[a.Name] = true
				}
			}
		}
		type item struct {
			Name, Source, Exe, Key string
			OnPhone, Hidden        bool
			Cover                  int64 // cover file mtime, 0 = none (also busts the <img> cache)
		}
		custom := map[string]string{}
		for _, g := range u.app.Cfg().CustomGames {
			custom[g.Name] = g.Exe
		}
		out := []item{}
		for _, g := range games {
			it := item{Name: g.Name, Source: g.Source, Exe: custom[g.Name], Key: g.Key(), OnPhone: inSun[g.Name], Hidden: u.app.Cfg().Games[g.Key()].Hidden}
			if st, err := os.Stat(coverPath(u.app.path, g.Key())); err == nil {
				it.Cover = st.ModTime().UnixMilli()
			}
			out = append(out, it)
		}
		warn := []string{}
		for _, e := range errs {
			warn = append(warn, e.Error())
		}
		return map[string]any{"games": out, "warnings": warn}, nil
	})
	api("POST /api/sync", func(r *http.Request) (any, error) {
		msg, err := u.app.Sync()
		return map[string]string{"message": msg}, err
	})
	api("POST /api/pair", func(r *http.Request) (any, error) { return u.app.StartPair() })
	api("POST /api/mapping", func(r *http.Request) (any, error) {
		var in struct{ On bool }
		if err := body(r, &in); err != nil {
			return nil, err
		}
		return map[string]bool{"ok": true}, u.app.SetMapping(in.On)
	})
	api("POST /api/pick-exe", func(r *http.Request) (any, error) {
		p, ok := pickExe()
		return map[string]any{"path": p, "picked": ok}, nil
	})
	api("POST /api/games/add", func(r *http.Request) (any, error) {
		var in struct{ Name, Exe string }
		if err := body(r, &in); err != nil {
			return nil, err
		}
		if err := u.app.AddGame(in.Name, in.Exe); err != nil {
			return nil, err
		}
		if _, err := u.app.client(); err == nil {
			u.app.Sync() // show up on the phone right away; failures surface on the next status poll
		}
		return map[string]bool{"ok": true}, nil
	})
	api("POST /api/games/hide", func(r *http.Request) (any, error) {
		var in struct {
			Key    string
			Hidden bool
		}
		if err := body(r, &in); err != nil {
			return nil, err
		}
		if err := u.app.SetHidden(in.Key, in.Hidden); err != nil {
			return nil, err
		}
		go u.app.Sync() // update the phone in the background
		return map[string]bool{"ok": true}, nil
	})
	api("POST /api/games/cover", func(r *http.Request) (any, error) {
		var in struct{ Key string }
		if err := body(r, &in); err != nil {
			return nil, err
		}
		p, ok := pickImage()
		if !ok {
			return map[string]bool{"picked": false}, nil
		}
		if err := u.app.SetCover(in.Key, p); err != nil {
			return nil, err
		}
		go u.app.Sync()
		return map[string]bool{"picked": true}, nil
	})
	api("POST /api/games/rename", func(r *http.Request) (any, error) {
		var in struct{ Key, Title string }
		if err := body(r, &in); err != nil {
			return nil, err
		}
		if err := u.app.SetTitle(in.Key, in.Title); err != nil {
			return nil, err
		}
		go u.app.Sync()
		return map[string]bool{"ok": true}, nil
	})
	api("POST /api/emulators/add", func(r *http.Request) (any, error) {
		dir, ok := pickFolder("Escolha a pasta onde estão o emulador e os jogos (ex.: D:\\NITENDO SWITCH 2)")
		if !ok {
			return map[string]any{"picked": false}, nil
		}
		e, err := u.app.AddEmulatorFolder(dir)
		if err != nil {
			return nil, err
		}
		go u.app.Sync()
		return map[string]any{"picked": true, "name": e.Name, "games": len(ScanEmulator(e))}, nil
	})
	api("POST /api/emulators/update", func(r *http.Request) (any, error) {
		var in struct {
			I    int
			Args string
		}
		if err := body(r, &in); err != nil {
			return nil, err
		}
		return map[string]bool{"ok": true}, u.app.UpdateEmulator(in.I, in.Args)
	})
	api("POST /api/emulators/remove", func(r *http.Request) (any, error) {
		var in struct{ I int }
		if err := body(r, &in); err != nil {
			return nil, err
		}
		return map[string]bool{"ok": true}, u.app.RemoveEmulator(in.I)
	})
	api("POST /api/games/remove", func(r *http.Request) (any, error) {
		var in struct{ Exe string }
		if err := body(r, &in); err != nil {
			return nil, err
		}
		return map[string]bool{"ok": true}, u.app.RemoveGame(in.Exe)
	})
	api("POST /api/open", func(r *http.Request) (any, error) {
		var in struct{ What string }
		if err := body(r, &in); err != nil {
			return nil, err
		}
		switch in.What {
		case "sunshine":
			openURL(u.app.Cfg().SunshineURL)
		case "sunshine-download":
			openURL("https://github.com/ClassicOldSong/Apollo/releases/latest")
		case "windowsupdate":
			openURL("ms-settings:windowsupdate")
		case "lhm":
			openURL("https://github.com/LibreHardwareMonitor/LibreHardwareMonitor/releases/latest")
		case "vbcable":
			openURL("https://vb-audio.com/Cable/")
		case "config":
			openURL(filepath.Dir(u.app.path))
		default:
			return nil, fmt.Errorf("destino desconhecido")
		}
		return map[string]bool{"ok": true}, nil
	})

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Host != u.addr {
			http.Error(w, "host inválido", http.StatusForbidden)
			return
		}
		mux.ServeHTTP(w, r)
	})
}

func (u *UI) ok(t string) bool { return subtle.ConstantTimeCompare([]byte(t), []byte(u.token)) == 1 }

// Serve runs the UI and records where it lives so a second launch can just reopen the window.
func (u *UI) Serve(ln net.Listener) error {
	_ = os.WriteFile(instanceFile(u.app.path), []byte(u.URL()), 0o600)
	srv := &http.Server{Handler: u.Handler(), ReadHeaderTimeout: 5 * time.Second}
	return srv.Serve(ln)
}

// askToQuit asks a running instance (v0.6+) to close and waits until its UI port is free.
func askToQuit(url string) {
	tok := url[strings.LastIndex(url, "=")+1:]
	req, err := http.NewRequest("POST", strings.Replace(url, "/?t="+tok, "/api/quit", 1), strings.NewReader("{}"))
	if err != nil {
		return
	}
	req.Header.Set("X-GB-Token", tok)
	if resp, err := (&http.Client{Timeout: 2 * time.Second, Transport: &http.Transport{Proxy: nil}}).Do(req); err == nil {
		resp.Body.Close()
	}
	for i := 0; i < 30; i++ {
		if ln, err := net.Listen("tcp", uiPort); err == nil {
			ln.Close()
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
}

func instanceFile(cfgPath string) string { return filepath.Join(filepath.Dir(cfgPath), "instance.url") }

// runningInstance returns the window URL and version of an already running GameBridge, if any.
// Versions before 0.4 report no version.
func runningInstance(cfgPath string) (url, ver string, ok bool) {
	b, err := os.ReadFile(instanceFile(cfgPath))
	if err != nil {
		return "", "", false
	}
	url = strings.TrimSpace(string(b))
	tok := url[strings.LastIndex(url, "=")+1:]
	req, _ := http.NewRequest("GET", strings.Replace(url, "/?t="+tok, "/api/ping", 1), nil)
	if req == nil {
		return "", "", false
	}
	req.Header.Set("X-GB-Token", tok)
	resp, err := (&http.Client{Timeout: 2 * time.Second, Transport: &http.Transport{Proxy: nil}}).Do(req)
	if err != nil {
		return "", "", false
	}
	defer resp.Body.Close()
	var p struct{ Version string }
	json.NewDecoder(resp.Body).Decode(&p)
	return url, p.Version, resp.StatusCode == 200
}
