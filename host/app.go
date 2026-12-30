package main

import (
	"bytes"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"io/fs"
	"log"
	"maps"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	qrcode "github.com/skip2/go-qrcode"

	"github.com/gamebridge/host/gamestream"
)

// App is the shared state behind the tray icon and the window UI.
type App struct {
	path string

	mu         sync.Mutex
	cfg        Config
	mapStop    chan struct{}
	mapStatus  string
	pair       PairInfo
	sun        *Sunshine // client for the saved login; kept because a new one has to log in again
	sunFor     [3]string // URL, user and encrypted password sun was made for
	web        *Web      // playing from the page
	playing    playingCache
	guestIn    atomic.Bool // a guest came to play: the monitors stay on whatever the owner chose for himself
	tuneLater  atomic.Bool // settings wait for the game that is open to close
	livePIN    string      // newest QR or code: the service can't tell whose request is waiting, so only this one is answered
	poweredOff atomic.Bool // the phone asked to shut the PC down
	away       awayWatch   // a game left open with nobody playing
}

// useOnlyPIN makes pin the only one being answered and returns the check for its approver.
func (a *App) useOnlyPIN(pin string) (live func() bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.livePIN = pin
	return func() bool { a.mu.Lock(); defer a.mu.Unlock(); return a.livePIN == pin }
}

type PairInfo struct {
	QR      string    `json:"qr"` // data: URI of the PNG
	PIN     string    `json:"pin"`
	IP      string    `json:"ip"`
	Until   time.Time `json:"until"`
	State   string    `json:"state"` // waiting | paired | expired | error
	Message string    `json:"message"`
}

func NewApp(path string) (*App, error) {
	c, err := LoadConfig(path)
	if err != nil {
		return nil, err
	}
	a := &App{path: path, cfg: c}
	a.web = NewWeb(a)
	return a, nil
}

func (a *App) Cfg() Config { a.mu.Lock(); defer a.mu.Unlock(); return a.cfg }

// update applies f to the config and saves it.
func (a *App) update(f func(*Config)) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	// the copies Cfg gave out share these, and a sync may be reading one right now: change new ones
	c := &a.cfg
	c.Games, c.CustomGames, c.Emulators = maps.Clone(c.Games), slices.Clone(c.CustomGames), slices.Clone(c.Emulators)
	f(c)
	return SaveConfig(a.path, a.cfg)
}

// session returns the streaming service's client, with an empty password when none is saved yet.
func (a *App) session() (*Sunshine, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	key := [3]string{a.cfg.SunshineURL, a.cfg.SunshineUser, a.cfg.SunshinePassword}
	if a.sun != nil && a.sunFor == key {
		return a.sun, nil
	}
	pass, perr := unprotect(key[2])
	s, err := NewSunshine(key[0], key[1], pass)
	if err == nil && perr == nil {
		a.sun, a.sunFor = s, key
	}
	return s, err
}

// client is session for actions that need the saved login.
func (a *App) client() (*Sunshine, error) {
	s, err := a.session()
	if err == nil && s.pass == "" {
		return nil, errNeedLogin
	}
	return s, err
}

var errNeedLogin = errors.New("entre com o usuário e a senha do serviço de transmissão")

// Login checks the credentials against Sunshine before storing them (DPAPI-encrypted).
func (a *App) Login(user, pass string) error {
	user = strings.TrimSpace(user)
	if user == "" || pass == "" {
		return errors.New("preencha usuário e senha")
	}
	s, err := NewSunshine(a.Cfg().SunshineURL, user, pass)
	if err != nil {
		return err
	}
	if err := s.Ping(); err != nil {
		if strings.Contains(err.Error(), "401") {
			return errors.New("usuário ou senha incorretos")
		}
		return errors.New("não consegui falar com o serviço de transmissão; ele está instalado e ligado?")
	}
	enc, err := protect(pass)
	if err != nil {
		return err
	}
	return a.update(func(c *Config) { c.SunshineUser, c.SunshinePassword = user, enc })
}

// SunshineState is one of: ok, login, setup (no account yet), missing (not installed),
// stopped (service off), starting (service on, not answering yet).
func (a *App) SunshineState() (state, msg string) {
	saved := a.Cfg().SunshinePassword
	s, err := a.session() // even without a password: Sunshine still tells us setup vs login
	if err != nil {
		return "starting", err.Error()
	}
	err = s.Ping()
	var netErr net.Error
	switch {
	case err == nil:
		return "ok", "serviço de transmissão conectado"
	case errors.Is(err, errNoAccount):
		// Fresh install: PRO2SIR creates the login itself (random password, kept encrypted), so the user
		// never sees it. The phone pairs by QR; this login only protects the PC's local admin panel.
		autoAccount.Lock()
		defer autoAccount.Unlock()
		if a.Cfg().SunshinePassword != saved || a.CreateAccount("pro2sir", randomSecret(), "") == nil { // saved: another poll just did it
			return "ok", "serviço de transmissão conectado"
		}
		return "setup", "crie o usuário do serviço de transmissão"
	case strings.Contains(err.Error(), "401"):
		if s.pass == "" {
			return "login", "entre com o usuário e a senha do serviço de transmissão"
		}
		return "login", "a senha do serviço de transmissão mudou; entre de novo"
	case errors.As(err, &netErr) || strings.Contains(err.Error(), "refused"):
		switch installed, running := sunshineService(); {
		case !installed:
			return "missing", "o serviço de transmissão não está instalado"
		case !running:
			return "stopped", "o serviço de transmissão está desligado"
		}
	}
	return "starting", "o serviço de transmissão está iniciando"
}

// CreateAccount creates the first Sunshine login, then stores it like a normal login.
func (a *App) CreateAccount(user, pass, confirm string) error {
	user = strings.TrimSpace(user)
	if user == "" || pass == "" {
		return errors.New("preencha usuário e senha")
	}
	if confirm == "" {
		confirm = pass // generated password: nothing typed to confirm
	}
	if pass != confirm {
		return errors.New("as senhas não são iguais")
	}
	if len(pass) < 6 {
		return errors.New("use uma senha com pelo menos 6 caracteres")
	}
	s, err := NewSunshine(a.Cfg().SunshineURL, "", "")
	if err != nil {
		return err
	}
	if err := s.CreateAccount(user, pass); err != nil {
		return err
	}
	return a.Login(user, pass)
}

func (a *App) Sync() (string, error) {
	s, err := a.client()
	if err != nil {
		return "", err
	}
	c := a.Cfg()
	c.KeepMonitors = c.KeepMonitors || a.guestIn.Load()
	return syncNow(a.path, c, s)
}

func (a *App) SetMapping(on bool) error {
	if err := a.update(func(c *Config) { c.MappingEnabled = on }); err != nil {
		return err
	}
	a.applyMapping(on)
	return nil
}

// applyMapping starts/stops the mapper without touching the saved preference.
func (a *App) applyMapping(on bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if on && a.mapStop == nil {
		a.mapStop = make(chan struct{})
		go runMapper(a.mapStop, a.Cfg, func(s string) { a.mu.Lock(); a.mapStatus = s; a.mu.Unlock() })
	} else if !on && a.mapStop != nil {
		close(a.mapStop)
		a.mapStop = nil
		a.mapStatus = ""
	}
}

func (a *App) MapStatus() string { a.mu.Lock(); defer a.mu.Unlock(); return a.mapStatus }

func (a *App) AddGame(name, exe string) error {
	name, exe = strings.TrimSpace(name), strings.TrimSpace(exe)
	if exe == "" {
		return errors.New("escolha o executável do jogo")
	}
	if !strings.EqualFold(filepath.Ext(exe), ".exe") {
		return errors.New("o arquivo precisa ser um .exe")
	}
	if _, err := os.Stat(exe); err != nil {
		return errors.New("arquivo não encontrado")
	}
	if name == "" {
		name = strings.TrimSuffix(filepath.Base(exe), filepath.Ext(exe))
	}
	return a.update(func(c *Config) {
		for _, g := range c.CustomGames {
			if strings.EqualFold(g.Exe, exe) {
				return
			}
		}
		c.CustomGames = append(c.CustomGames, CustomGame{Name: name, Exe: exe})
	})
}

func (a *App) RemoveGame(exe string) error {
	return a.update(func(c *Config) {
		out := c.CustomGames[:0]
		for _, g := range c.CustomGames {
			if !strings.EqualFold(g.Exe, exe) {
				out = append(out, g)
			}
		}
		c.CustomGames = out
	})
}

// setMeta changes what the user chose for a game; a game with nothing chosen leaves the config.
func (a *App) setMeta(key string, f func(*GameMeta)) error {
	return a.update(func(c *Config) {
		if c.Games == nil {
			c.Games = map[string]GameMeta{}
		}
		m := c.Games[key]
		f(&m)
		if m == (GameMeta{}) {
			delete(c.Games, key)
		} else {
			c.Games[key] = m
		}
	})
}

// SetHidden hides or shows a game in the library and on the phone.
func (a *App) SetHidden(key string, hidden bool) error {
	return a.setMeta(key, func(m *GameMeta) { m.Hidden = hidden })
}

// SetTitle renames a game (empty title restores the detected name).
func (a *App) SetTitle(key, title string) error {
	title = strings.TrimSpace(title)
	if len(title) > 100 {
		return errors.New("nome longo demais")
	}
	name := func() string {
		games, _ := scanAll(a.Cfg())
		for _, g := range games {
			if g.Key() == key {
				return g.Name
			}
		}
		return ""
	}
	was := name()
	if err := a.setMeta(key, func(m *GameMeta) { m.Title = title }); err != nil {
		return err
	}
	if now := name(); was != "" && now != "" && now != was {
		moveArt(a.path, was, now)
	}
	return nil
}

// knownEmulators are Switch emulator executables found when the user picks a whole folder.
var knownEmulators = []string{"fritchii.exe", "lichii.exe", "ryujinx.exe", "yuzu.exe", "eden.exe", "citron.exe", "sudachi.exe", "suyu.exe"}

// FindEmulatorSetup looks inside a folder (up to 4 levels) for a known emulator and the folder holding the most games.
func FindEmulatorSetup(root string) (exe, games string, err error) {
	count := map[string]int{}
	rank := len(knownEmulators)
	filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		depth := strings.Count(strings.TrimPrefix(p, root), string(filepath.Separator))
		if d.IsDir() {
			if depth > 4 || strings.EqualFold(d.Name(), "update-old") {
				return filepath.SkipDir
			}
			if isGameTree(p) {
				count[filepath.Dir(p)]++
				return filepath.SkipDir
			}
			return nil
		}
		name := strings.ToLower(d.Name())
		for i, k := range knownEmulators {
			if name == k && i < rank {
				exe, rank = p, i
			}
		}
		if romExts[strings.ToLower(filepath.Ext(name))] {
			count[filepath.Dir(p)]++
		}
		return nil
	})
	best := 0
	for dir, n := range count {
		if n > best || (n == best && dir < games) {
			games, best = dir, n
		}
	}
	switch {
	case exe == "":
		return "", "", errors.New("não achei um emulador de Switch nessa pasta (procurei fritchii.exe, ryujinx.exe, yuzu.exe e outros)")
	case games == "":
		return "", "", errors.New("achei o emulador, mas nenhum jogo (.nup, .nsp, .xci) nessa pasta")
	}
	return exe, games, nil
}

// AddEmulatorFolder sets up an emulator from one folder that holds both the emulator and the games.
func (a *App) AddEmulatorFolder(root string) (Emulator, error) {
	exe, games, err := FindEmulatorSetup(root)
	if err != nil {
		return Emulator{}, err
	}
	if err := a.addEmulator(exe, games); err != nil {
		return Emulator{}, err
	}
	c := a.Cfg()
	return c.Emulators[len(c.Emulators)-1], nil
}

// AddEmulator registers an emulator; rom is any game file inside its games folder.
func (a *App) AddEmulator(exe, rom string) error {
	if !strings.EqualFold(filepath.Ext(exe), ".exe") || !fileExists(exe) {
		return errors.New("escolha o .exe do emulador")
	}
	if !romExts[strings.ToLower(filepath.Ext(rom))] {
		return errors.New("escolha um jogo .nup, .nsp, .xci ou .nro da pasta de jogos")
	}
	return a.addEmulator(exe, filepath.Dir(rom))
}

func (a *App) addEmulator(exe, folder string) error {
	e := Emulator{Name: strings.TrimSuffix(filepath.Base(exe), filepath.Ext(exe)), Exe: exe, Folder: folder, Args: `-f -g "{rom}"`}
	switch low := strings.ToLower(e.Name); {
	case strings.Contains(low, "ryujinx"):
		e.Args = `--fullscreen "{rom}"` // Ryujinx takes the file without -g
	case strings.Contains(low, "fritchii") || strings.Contains(low, "lichii"):
		e.Args = `--fullscreen --game "{rom}"` // options listed in fritchii.exe
		if low == "lichii" {                   // the launcher stub; the emulator itself takes the arguments
			if f := filepath.Join(filepath.Dir(exe), "fritchii.exe"); fileExists(f) {
				e.Exe, e.Name = f, "fritchii"
			}
		}
	}
	return a.update(func(c *Config) { c.Emulators = append(c.Emulators, e) })
}

func (a *App) UpdateEmulator(i int, args string) error {
	if !strings.Contains(args, "{rom}") {
		return errors.New("o comando precisa ter {rom}, que vira o caminho do jogo")
	}
	return a.update(func(c *Config) {
		if i >= 0 && i < len(c.Emulators) {
			c.Emulators[i].Args = args
		}
	})
}

func (a *App) RemoveEmulator(i int) error {
	return a.update(func(c *Config) {
		if i >= 0 && i < len(c.Emulators) {
			c.Emulators = append(c.Emulators[:i], c.Emulators[i+1:]...)
		}
	})
}

// SetCover replaces a game's cover; no picture = back to the automatic one, which the next sync gets.
func (a *App) SetCover(key string, img []byte) error {
	dst := coverPath(a.path, key)
	if len(img) == 0 {
		os.Remove(dst)
		os.Remove(dst + ownCoverMark)
	} else if err := saveCover(dst, bytes.NewReader(img)); err != nil {
		return err
	} else if err := os.WriteFile(dst+ownCoverMark, nil, 0o600); err != nil {
		return err
	}
	os.Remove(dst + noCoverMark)
	return nil
}

// StartPair creates a fresh QR + PIN and approves the phone in Sunshine in the background.
func (a *App) StartPair() (PairInfo, error) {
	s, err := a.client()
	if err != nil {
		return PairInfo{}, err
	}
	ip, err := localIP()
	if err != nil {
		return PairInfo{}, err
	}
	pin := newPIN()
	png, err := qrcode.Encode(pairLink(ip, pin, a.metricsToken()), qrcode.Medium, 512)
	if err != nil {
		return PairInfo{}, err
	}
	p := PairInfo{QR: "data:image/png;base64," + base64.StdEncoding.EncodeToString(png), PIN: pin, IP: ip,
		Until: time.Now().Add(2 * time.Minute), State: "waiting"}
	a.mu.Lock()
	a.pair = p
	a.mu.Unlock()
	live := a.useOnlyPIN(pin)
	go func() {
		got, err := s.ApprovePairings(pin, "PRO2SIR", p.Until, 500*time.Millisecond, live)
		a.mu.Lock()
		defer a.mu.Unlock()
		if a.pair.PIN != pin {
			return // a newer QR replaced this one
		}
		switch {
		case err != nil:
			a.pair.State, a.pair.Message = "error", err.Error()
		case len(got) == 0:
			a.pair.State = "expired"
		default:
			a.pair.State, a.pair.Message = "paired", got[0]
			go s.trustAfterPairing("celular", 3, 10, 30) // otherwise launching a game answers 403
		}
		a.pair.QR = "" // single-use
	}()
	return p, nil
}

func (a *App) Pair() PairInfo { a.mu.Lock(); defer a.mu.Unlock(); return a.pair }

// changeStream saves a change to the config and applies the stream settings to the host: now, or, as the service has to
// restart for them, once the game that is open closes. now is what can be done about it meanwhile.
func (a *App) changeStream(f func(*Config), now func()) error {
	if err := a.update(f); err != nil {
		return err
	}
	if !a.gameOpen() {
		_, err := a.tune()
		return err
	}
	now()
	if !a.tuneLater.Swap(true) {
		go func() {
			for a.gameOpen() {
				time.Sleep(5 * time.Second)
			}
			a.tuneLater.Store(false)
			if _, err := a.tune(); err != nil {
				log.Printf("ajustes da transmissão: %v", err)
			}
		}()
	}
	return nil
}

func (a *App) gameOpen() bool {
	if gamestream.Busy() {
		return true
	}
	s, err := a.client()
	if err != nil {
		return false
	}
	open, _ := s.openApp()
	return open != ""
}

// tune applies the stream settings to the host.
func (a *App) tune() (restarted bool, err error) {
	s, err := a.client()
	if err != nil {
		return false, err
	}
	c := a.Cfg()
	_, restarted, err = s.TuneStream(c.Night, c.KeepMonitors || a.guestIn.Load(), appliedPath(a.path))
	return restarted, err
}

// SetNight saves the night-mode choices and updates Sunshine's start/end commands right away.
func (a *App) SetNight(auto bool, profile, restore string) error {
	was := a.Cfg().Night.Auto
	return a.changeStream(func(c *Config) { c.Night.Auto, c.Night.Profile, c.Night.Restore = auto, profile, restore }, func() {
		if auto != was {
			if err := applyNight(a.Cfg().Night, auto); err != nil {
				log.Printf("modo noite: %v", err)
			}
		}
	})
}

// SetKeepMonitors chooses whether the PC's monitors stay on while streaming. In the middle of a game too.
func (a *App) SetKeepMonitors(keep bool) error {
	return a.changeStream(func(c *Config) { c.KeepMonitors = keep }, func() {
		if keep || !a.guestIn.Load() { // a guest never turns the owner's monitors off
			liveMonitors(keep)
		}
	})
}

var autoAccount sync.Mutex // status polls arrive in parallel; create the automatic login only once

// randomSecret is a 24-character password from crypto/rand.
func randomSecret() string {
	b := make([]byte, 18)
	rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

// metricsToken returns the secret the phone sends to read the PC's performance numbers, creating it once.
func (a *App) metricsToken() string {
	if t := a.Cfg().MetricsToken; t != "" {
		return t
	}
	t := randomSecret()
	a.update(func(c *Config) { c.MetricsToken = t })
	return t
}
