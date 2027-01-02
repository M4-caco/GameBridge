package main

import (
	"crypto/rand"
	"crypto/subtle"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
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

// writeJSON answers with out, or with the error as {"error": "...", "detail": "..."} and status 400: the error in
// words with what to do, and the raw text, when it was rewritten, for "Detalhes".
func writeJSON(w http.ResponseWriter, out any, err error) {
	w.Header().Set("Content-Type", "application/json")
	if err != nil {
		w.WriteHeader(http.StatusBadRequest)
		msg, detail := explain(err.Error())
		e := map[string]string{"error": msg}
		if detail != "" {
			e["detail"] = detail
		}
		out = e
	}
	json.NewEncoder(w).Encode(out)
}

var done = map[string]bool{"ok": true} // the answer of actions with nothing else to say

// with makes a handler that decodes the request's JSON body into T.
func with[T any](h func(in T) (any, error)) func(*http.Request) (any, error) {
	return withUpTo(64<<10, h)
}

func withUpTo[T any](size int64, h func(in T) (any, error)) func(*http.Request) (any, error) {
	return func(r *http.Request) (any, error) {
		var in T
		if err := json.NewDecoder(http.MaxBytesReader(nil, r.Body, size)).Decode(&in); err != nil {
			return nil, err
		}
		return h(in)
	}
}

// act is with for actions that only answer ok or an error.
func act[T any](h func(in T) error) func(*http.Request) (any, error) {
	return with(func(in T) (any, error) { return done, h(in) })
}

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
		go brandWindow("PRO2SIR")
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
	mux.HandleFunc("GET /art", func(w http.ResponseWriter, r *http.Request) {
		if q := r.URL.Query(); u.ok(q.Get("t")) {
			w.Header().Set("Cache-Control", "no-cache")
			http.ServeFile(w, r, artFile(u.app.path, q.Get("kind"), q.Get("n")))
			return
		}
		http.Error(w, "acesso negado", http.StatusForbidden)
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
			writeJSON(w, out, err)
		})
	}

	api("GET /api/status", func(r *http.Request) (any, error) {
		st, msg := u.app.SunshineState()
		msg, msgDetail := explain(msg)
		pair := u.app.Pair()
		pair.Message, _ = explain(pair.Message)
		_, slot, pad := readPad()
		c := u.app.Cfg()
		return map[string]any{
			"sunshine": st, "sunshineMsg": msg, "sunshineDetail": msgDetail, "user": c.SunshineUser,
			"pad": pad, "padSlot": slot + 1, "foreground": foregroundExe(),
			"playing": u.app.Playing(), "open": u.app.OpenGame(), "away": u.app.Away(), "awayMin": c.AwayCloseMin, "mapping": c.MappingEnabled, "mapStatus": u.app.MapStatus(), "pair": pair,
			"profiles": c.Profiles, "emulators": c.Emulators, "emuPads": emuPads(c.Emulators), "autostart": isAutostart(),
			"streamBlocked": sunshineStreamBlocked(), "audioMissing": audioMissing.Load(), "version": version, "cpuTempOK": currentMetrics().CPUTemp >= 0,
			"night": c.Night, "openrgb": c.Night.OpenRGBExe != "" || openRGBFound(), "keepMonitors": c.KeepMonitors, "guestOnly": c.GuestOnly, "remote": currentRemote(),
		}, nil
	})
	api("GET /api/apk", func(r *http.Request) (any, error) { return linkQR(updateBase + "PRO2SIR.apk") }) // the same file the app updates itself from (GbUpdater.BASE)
	api("GET /api/ping", func(r *http.Request) (any, error) { return map[string]any{"ok": true, "version": version}, nil })
	api("GET /api/pad", func(r *http.Request) (any, error) {
		p, n := readPads()
		return map[string]any{"pads": n, "on": p.pressed()}, nil
	})
	api("POST /api/quit", func(r *http.Request) (any, error) {
		if u.onQuit != nil {
			go func() { time.Sleep(200 * time.Millisecond); u.onQuit() }() // answer first, then exit
		}
		return done, nil
	})
	api("POST /api/login", act(func(in struct{ User, Pass string }) error { return u.app.Login(in.User, in.Pass) }))
	api("POST /api/setup", act(func(in struct{ User, Pass, Confirm string }) error {
		return u.app.CreateAccount(in.User, in.Pass, in.Confirm)
	}))
	api("POST /api/firewall", func(r *http.Request) (any, error) { return done, allowSunshineInFirewall() })
	api("POST /api/update", func(r *http.Request) (any, error) {
		started, latest, err := updateNow(func() {
			if u.onQuit != nil {
				u.onQuit()
			}
		})
		return map[string]any{"started": started, "latest": latest, "current": buildOf(version)}, err
	})
	api("POST /api/audio/install", func(r *http.Request) (any, error) {
		return done, installHostParts(map[string]bool{"audio": true})
	})
	api("POST /api/cpu/install", func(r *http.Request) (any, error) {
		return done, installHostParts(map[string]bool{"cpu": true})
	})
	api("POST /api/night", act(func(in struct{ On bool }) error { return applyNight(u.app.Cfg().Night, in.On) }))
	api("POST /api/invite", with(func(in struct{ Name string }) (any, error) {
		code, err := u.app.CreateInvite(in.Name)
		return map[string]string{"code": code}, err
	}))
	api("POST /api/guest/connect", with(func(in struct{ Code string }) (any, error) {
		for _, word := range strings.Fields(in.Code) { // an invite to the page works here too
			if strings.HasPrefix(word, siteURL+"#") && !strings.ContainsAny(word, "\"<>") {
				openEdge(word, "1280,760")
				return map[string]string{"name": ""}, nil
			}
		}
		name, err := u.app.GuestConnect(in.Code)
		return map[string]string{"name": name}, err
	}))
	api("GET /api/guest/state", func(r *http.Request) (any, error) { return map[string]string{"step": step()}, nil })
	api("GET /api/needs", func(r *http.Request) (any, error) { return needs(u.app.Cfg().GuestOnly, checkParts()), nil })
	api("POST /api/needs", func(r *http.Request) (any, error) { return done, installNeeds(u.app.Cfg().GuestOnly) })
	api("POST /api/role", act(func(in struct{ Guest bool }) error { return u.app.update(func(c *Config) { c.GuestOnly = in.Guest }) }))
	api("GET /api/guest/games", func(r *http.Request) (any, error) {
		c := u.app.Cfg()
		if len(c.GuestAddrs) == 0 {
			return map[string]any{"host": "", "games": []string{}}, nil
		}
		games, err := u.app.GuestGames()
		return map[string]any{"host": c.GuestHostName, "games": games}, err
	})
	api("POST /api/guest/play", act(func(in struct{ Game string }) error { return u.app.GuestPlay(in.Game) }))
	api("GET /api/guests", func(r *http.Request) (any, error) {
		s, err := u.app.client()
		if err != nil {
			return nil, err
		}
		return s.Guests()
	})
	api("GET /api/devices", func(r *http.Request) (any, error) { // everyone with access; without the service, the page's devices only
		list, err := u.app.Devices()
		out := map[string]any{"devices": list}
		if err != nil {
			out["error"], out["detail"] = explain(err.Error())
		}
		return out, nil
	})
	api("POST /api/guests/remove", with(func(in struct{ UUID string }) (any, error) {
		if phone, err := u.app.web.ForgetDevice(in.UUID); phone {
			return done, err
		}
		s, err := u.app.client()
		if err != nil {
			return nil, err
		}
		return done, s.RemoveGuest(in.UUID)
	}))
	api("POST /api/web/away", act(func(in struct{ On bool }) error { return u.app.update(func(c *Config) { c.WebHomeOnly = !in.On }) }))
	api("POST /api/screens", act(func(in struct{ Keep bool }) error { return u.app.SetKeepMonitors(in.Keep) }))
	api("POST /api/night/config", act(func(in struct {
		Auto             bool
		Profile, Restore string
	}) error {
		return u.app.SetNight(in.Auto, in.Profile, in.Restore)
	}))
	api("POST /api/night/openrgb", func(r *http.Request) (any, error) {
		p, ok := pickExe()
		if !ok {
			return map[string]string{}, nil
		}
		return map[string]string{"path": p}, u.app.update(func(c *Config) { c.Night.OpenRGBExe = p })
	})
	api("POST /api/autostart", act(func(in struct{ On bool }) error { return setAutostart(in.On) }))
	api("POST /api/sunshine/install", func(r *http.Request) (any, error) {
		return done, installHostParts(map[string]bool{"service": true})
	})
	api("POST /api/sunshine/start", func(r *http.Request) (any, error) { return done, startSunshine() })
	api("GET /api/games", func(r *http.Request) (any, error) {
		c := u.app.Cfg()
		games, errs := scanAll(c)
		inSun := map[string]bool{}
		if s, err := u.app.client(); err == nil {
			apps, _ := s.apps()
			for _, a := range apps {
				name, _ := a["name"].(string)
				inSun[name] = true
			}
		}
		type item struct {
			Name, Source, Exe, Key string
			OnPhone, Hidden        bool
			Cover, Hero, Logo      int64    // file mtimes, 0 = none (also busts the <img> cache)
			Own                    []string // the ones the owner chose
		}
		out, names := []item{}, []string{}
		for _, g := range games {
			it := item{Name: g.Name, Source: g.Source, Exe: map[bool]string{true: g.ID}[g.Source == "Custom"], Key: g.Key(), OnPhone: inSun[g.Name], Hidden: c.Games[g.Key()].Hidden}
			if st, err := os.Stat(coverPath(u.app.path, g.Key())); err == nil {
				it.Cover = st.ModTime().UnixMilli()
			}
			it.Hero, it.Logo = stamp(artFile(u.app.path, "hero", g.Name)), stamp(artFile(u.app.path, "logo", g.Name))
			for kind, p := range map[string]string{"cover": coverPath(u.app.path, g.Key()) + ownCoverMark, "hero": ownArt(u.app.path, "hero", g.Name), "logo": ownArt(u.app.path, "logo", g.Name)} {
				if fileExists(p) {
					it.Own = append(it.Own, kind)
				}
			}
			names = append(names, g.Name)
			out = append(out, it)
		}
		go ensureArt(u.app.path, names)
		raw := []string{}
		for _, e := range errs {
			raw = append(raw, e.Error())
		}
		warn, detail := explainAll(raw)
		return map[string]any{"games": out, "warnings": warn, "warningDetail": detail}, nil
	})
	api("POST /api/sync", func(r *http.Request) (any, error) {
		msg, err := u.app.Sync()
		return map[string]string{"message": msg}, err
	})
	api("POST /api/pair", func(r *http.Request) (any, error) { return u.app.StartPair() })
	api("GET /api/web", func(r *http.Request) (any, error) { return u.app.web.State(), nil })
	api("GET /api/web/icon", func(r *http.Request) (any, error) { return linkQR(iconPage) })
	api("POST /api/web/link", with(func(in struct { // Owner has to be asked for: anything else is a guest
		Owner bool
		Name  string
	}) (any, error) {
		return u.app.web.CreateWebLink(!in.Owner, in.Name)
	}))
	api("POST /api/web/watch", func(r *http.Request) (any, error) {
		url, err := u.app.web.WatchURL()
		if err == nil {
			openEdge(url, "1280,760")
		}
		return done, err
	})
	api("POST /api/playing/end", act(func(struct{}) error { return u.app.EndPlaying() }))
	api("POST /api/away/keep", act(func(struct{}) error { u.app.KeepOpen(); return nil }))
	api("POST /api/away", act(func(in struct{ Min int }) error {
		if in.Min < -1 || in.Min > 240 {
			return errors.New("tempo inválido")
		}
		return u.app.update(func(c *Config) { c.AwayCloseMin = in.Min })
	}))
	api("POST /api/web/cancel", act(func(in struct{ ID string }) error { return u.app.web.CancelLink(in.ID) }))
	api("POST /api/web/remove", act(func(in struct{ ID string }) error {
		_, err := u.app.web.ForgetDevice(in.ID)
		return err
	}))
	api("POST /api/mapping", act(func(in struct{ On bool }) error { return u.app.SetMapping(in.On) }))
	api("POST /api/pick-exe", func(r *http.Request) (any, error) {
		p, ok := pickExe()
		return map[string]any{"path": p, "picked": ok}, nil
	})
	api("POST /api/games/add", with(func(in struct{ Name, Exe string }) (any, error) {
		if err := u.app.AddGame(in.Name, in.Exe); err != nil {
			return nil, err
		}
		u.app.Sync() // show up on the phone right away; failures surface on the next status poll
		return done, nil
	}))
	api("POST /api/games/hide", act(func(in struct {
		Key    string
		Hidden bool
	}) error {
		return u.thenSync(u.app.SetHidden(in.Key, in.Hidden))
	}))
	api("POST /api/games/art", withUpTo(8<<20, func(in struct { // without a picture: back to the automatic one
		Key, Name, Kind string
		Image           []byte
	}) (any, error) {
		if in.Kind == "cover" {
			return done, u.thenSync(u.app.SetCover(in.Key, in.Image))
		}
		return done, setArt(u.app.path, in.Kind, in.Name, in.Image, time.Now())
	}))
	api("POST /api/games/rename", act(func(in struct{ Key, Title string }) error { return u.thenSync(u.app.SetTitle(in.Key, in.Title)) }))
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
	api("POST /api/emulators/update", act(func(in struct {
		I    int
		Args string
	}) error {
		return u.app.UpdateEmulator(in.I, in.Args)
	}))
	api("POST /api/emulators/pad", act(func(in struct {
		I      int
		Layout string
	}) error {
		return u.app.SetEmulatorPad(in.I, in.Layout)
	}))
	api("POST /api/emulators/remove", act(func(in struct{ I int }) error { return u.app.RemoveEmulator(in.I) }))
	api("POST /api/games/remove", act(func(in struct{ Exe string }) error { return u.app.RemoveGame(in.Exe) }))
	api("POST /api/open", with(func(in struct{ What string }) (any, error) {
		switch in.What {
		case "sunshine-download":
			openURL("https://github.com/ClassicOldSong/Apollo/releases/latest")
		case "windowsupdate":
			openURL("ms-settings:windowsupdate")
		case "vbcable":
			openURL("https://vb-audio.com/Cable/")
		case "config":
			openURL(filepath.Dir(u.app.path))
		default:
			return nil, fmt.Errorf("destino desconhecido")
		}
		return done, nil
	}))

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Host != u.addr {
			http.Error(w, "host inválido", http.StatusForbidden)
			return
		}
		mux.ServeHTTP(w, r)
	})
}

func (u *UI) ok(t string) bool { return subtle.ConstantTimeCompare([]byte(t), []byte(u.token)) == 1 }

// thenSync updates the phone in the background after a change that worked.
func (u *UI) thenSync(err error) error {
	if err == nil {
		go u.app.Sync()
	}
	return err
}

// Serve runs the UI and records where it lives so a second launch can just reopen the window.
func (u *UI) Serve(ln net.Listener) error {
	_ = os.WriteFile(instanceFile(u.app.path), []byte(u.URL()), 0o600)
	srv := &http.Server{Handler: u.Handler(), ReadHeaderTimeout: 5 * time.Second}
	return srv.Serve(ln)
}

// callInstance calls the API of the running instance whose window URL is url.
func callInstance(method, url, path string) (*http.Response, error) {
	tok := url[strings.LastIndex(url, "=")+1:]
	req, err := http.NewRequest(method, strings.Replace(url, "/?t="+tok, path, 1), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("X-GB-Token", tok)
	return (&http.Client{Timeout: 2 * time.Second, Transport: &http.Transport{Proxy: nil}}).Do(req)
}

// askToQuit asks a running instance (v0.6+) to close and waits until its UI port is free.
func askToQuit(url string) {
	if resp, err := callInstance("POST", url, "/api/quit"); err == nil {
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
	resp, err := callInstance("GET", url, "/api/ping")
	if err != nil {
		return "", "", false
	}
	defer resp.Body.Close()
	var p struct{ Version string }
	json.NewDecoder(resp.Body).Decode(&p)
	return url, p.Version, resp.StatusCode == 200
}
