package main

import (
	_ "embed"
	"fmt"
	"path/filepath"
	"sync"
	"time"

	"fyne.io/systray"
)

//go:embed assets/icon.ico
var iconICO []byte

func runTray(path string) error {
	var (
		mu      sync.Mutex
		cfg, _  = LoadConfig(path)
		stopMap chan struct{}
	)
	getCfg := func() Config { mu.Lock(); defer mu.Unlock(); return cfg }
	// ensureLogin returns a config with working Sunshine credentials, asking for them in a dialog if needed.
	var loginMu sync.Mutex
	ensureLogin := func(force bool) (Config, error) {
		loginMu.Lock() // one dialog at a time
		defer loginMu.Unlock()
		c := getCfg()
		if _, err := unprotect(c.SunshinePassword); err == nil && !force {
			return c, nil
		}
		c, err := loginSunshine(path, c)
		if err == nil {
			mu.Lock()
			cfg = c
			mu.Unlock()
		}
		return c, err
	}

	systray.Run(func() {
		systray.SetIcon(iconICO)
		systray.SetTitle("GameBridge")
		systray.SetTooltip("GameBridge Host " + version)

		mSun := systray.AddMenuItem("Sunshine: verificando…", "")
		mPad := systray.AddMenuItem("Controle virtual: verificando…", "")
		mGame := systray.AddMenuItem("Janela ativa: —", "")
		mMap := systray.AddMenuItem("Mapeamento: —", "")
		for _, m := range []*systray.MenuItem{mSun, mPad, mGame, mMap} {
			m.Disable()
		}
		systray.AddSeparator()
		mLogin := systray.AddMenuItem("Entrar no Sunshine (usuário e senha)", "")
		mPair := systray.AddMenuItem("Conectar celular (QR code)", "Mostra um QR code para o app GameBridge")
		mSync := systray.AddMenuItem("Sincronizar biblioteca com o Sunshine", "Steam, Epic e executáveis personalizados")
		mToggle := systray.AddMenuItemCheckbox("Mapeamento teclado/mouse", "Para jogos sem suporte a controle", cfg.MappingEnabled)
		mReload := systray.AddMenuItem("Recarregar configuração", "")
		mUI := systray.AddMenuItem("Abrir painel do Sunshine (pareamento, vídeo)", "")
		mCfg := systray.AddMenuItem("Abrir pasta de configuração", "")
		systray.AddSeparator()
		mQuit := systray.AddMenuItem("Sair", "")

		setMap := func(on bool) {
			if on && stopMap == nil {
				stopMap = make(chan struct{})
				go runMapper(stopMap, getCfg, func(s string) { mMap.SetTitle("Mapeamento: " + s) })
			} else if !on && stopMap != nil {
				close(stopMap)
				stopMap = nil
				mMap.SetTitle("Mapeamento: desligado")
			}
		}
		setMap(cfg.MappingEnabled)

		if getCfg().SunshinePassword == "" { // first run: ask right away instead of failing later
			go ensureLogin(false)
		}

		go func() { // library auto-detection: on start and every 10 minutes
			for {
				if c := getCfg(); c.SunshinePassword != "" {
					if msg, err := syncNow(c); err == nil {
						systray.SetTooltip("GameBridge " + version + "\n" + msg)
					}
				}
				time.Sleep(10 * time.Minute)
			}
		}()

		go func() { // status refresh
			for {
				c := getCfg()
				if pass, err := unprotect(c.SunshinePassword); err != nil {
					mSun.SetTitle("Sunshine: clique em \"Entrar no Sunshine\"")
				} else if s, err := NewSunshine(c.SunshineURL, c.SunshineUser, pass); err != nil {
					mSun.SetTitle("Sunshine: " + err.Error())
				} else if err := s.Ping(); err != nil {
					mSun.SetTitle("Sunshine: offline / " + err.Error())
				} else {
					mSun.SetTitle("Sunshine: conectado")
				}
				if _, slot, ok := readPad(); ok {
					mPad.SetTitle(fmt.Sprintf("Controle Xbox (XInput) ativo no slot %d", slot+1))
				} else {
					mPad.SetTitle("Controle virtual: nenhum (sem sessão Moonlight?)")
				}
				mGame.SetTitle("Janela ativa: " + foregroundExe())
				time.Sleep(2 * time.Second)
			}
		}()

		go func() {
			for {
				select {
				case <-mLogin.ClickedCh:
					go ensureLogin(true)
				case <-mPair.ClickedCh:
					go func() {
						c, err := ensureLogin(false)
						if err != nil {
							mPair.SetTitle("Conectar celular: " + err.Error())
							return
						}
						if err := startPairing(c, func(s string) { mPair.SetTitle("Conectar celular: " + s) }); err != nil {
							mPair.SetTitle("Conectar celular: erro - " + err.Error())
						}
					}()
				case <-mSync.ClickedCh:
					c, err := ensureLogin(false)
					if err != nil {
						systray.SetTooltip(err.Error())
						continue
					}
					msg, err := syncNow(c)
					if err != nil {
						msg += "\nerro: " + err.Error()
					}
					mSync.SetTooltip(msg)
					systray.SetTooltip(msg)
				case <-mToggle.ClickedCh:
					mu.Lock()
					cfg.MappingEnabled = !cfg.MappingEnabled
					on := cfg.MappingEnabled
					_ = SaveConfig(path, cfg)
					mu.Unlock()
					if on {
						mToggle.Check()
					} else {
						mToggle.Uncheck()
					}
					setMap(on)
				case <-mReload.ClickedCh:
					if c, err := LoadConfig(path); err == nil {
						mu.Lock()
						cfg = c
						mu.Unlock()
						setMap(false)
						setMap(c.MappingEnabled)
					} else {
						systray.SetTooltip("config inválida: " + err.Error())
					}
				case <-mUI.ClickedCh:
					openURL(getCfg().SunshineURL)
				case <-mCfg.ClickedCh:
					openURL(filepath.Dir(path))
				case <-mQuit.ClickedCh:
					setMap(false)
					systray.Quit()
					return
				}
			}
		}()
	}, func() {})
	return nil
}

// testPad prints the XInput state for 15 s so you can confirm the virtual Xbox pad reacts to the GameSir.
func testPad() {
	end := time.Now().Add(15 * time.Second)
	for time.Now().Before(end) {
		if p, slot, ok := readPad(); ok {
			fmt.Printf("\rslot %d  botões=%04x  LT=%3d RT=%3d  L=(%6d,%6d) R=(%6d,%6d)   ", slot+1, p.Buttons, p.LT, p.RT, p.LX, p.LY, p.RX, p.RY)
		} else {
			fmt.Print("\rnenhum controle XInput conectado                                   ")
		}
		time.Sleep(50 * time.Millisecond)
	}
	fmt.Println()
}
