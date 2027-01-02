package main

import (
	_ "embed"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"time"

	"fyne.io/systray"
)

//go:embed assets/icon.ico
var iconICO []byte

// runTray starts the window UI plus a small tray icon to reopen it. A second launch just reopens the window.
func runTray(path string, minimized bool) error {
	if url, ver, ok := runningInstance(path); ok {
		if ver == version {
			openAppWindow(url)
			return nil
		}
		askToQuit(url) // an older version is still in the tray: ask it to close (v0.6+; older ones must be closed from the tray)
	}
	logPath := filepath.Join(filepath.Dir(path), "gamebridge.log")
	os.Rename(logPath, filepath.Join(filepath.Dir(path), "gamebridge.old.log")) // an update restarts the program: the run before it stays readable
	if f, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600); err == nil {
		log.SetOutput(f) // one log per run, next to config.json
		log.Printf("PRO2SIR %s iniciado", version)
	}
	app, err := NewApp(path)
	if err != nil {
		return err
	}
	ui, ln, err := NewUI(app)
	if err != nil {
		return err
	}
	ui.onQuit = func() {
		app.away.release()
		app.applyMapping(false)
		app.web.Close()
		systray.Quit()
	}
	go ui.Serve(ln)
	app.applyMapping(app.Cfg().MappingEnabled)
	go func() { // library auto-detection: on start and every 10 minutes
		for {
			app.Sync()
			time.Sleep(10 * time.Minute)
		}
	}()
	go func() { // the service may be installed, or show its icon for the first time, at any moment
		for ; ; time.Sleep(time.Minute) {
			if here, _ := sunshineService(); here {
				muteService(true)
			}
		}
	}()
	go autoUpdate(ui.onQuit)
	go serveMetrics(app)
	go runDialogPad()
	go watchRemote()
	go app.web.Start()
	go app.watchAway()
	if !minimized {
		openAppWindow(ui.URL())
	}

	systray.Run(func() {
		systray.SetIcon(iconICO)
		systray.SetTitle("PRO2SIR")
		systray.SetTooltip("PRO2SIR " + version)
		systray.SetOnTapped(func() { openAppWindow(ui.URL()) }) // left click opens the window
		mOpen := systray.AddMenuItem("Abrir PRO2SIR", "")
		mEnd := systray.AddMenuItem("Nenhum jogo aberto", "")
		mEnd.Disable()
		systray.AddSeparator()
		mQuit := systray.AddMenuItem("Sair", "")
		go func() { // the close item names the open game, so one click ends the session from the PC
			shown := ""
			for ; ; time.Sleep(2 * time.Second) {
				if g := app.OpenGame(); g != shown {
					shown = g
					if g == "" {
						mEnd.SetTitle("Nenhum jogo aberto")
						mEnd.Disable()
					} else {
						if r := []rune(g); len(r) > 30 {
							g = string(r[:29]) + "…"
						}
						mEnd.SetTitle("Fechar " + g)
						mEnd.Enable()
					}
				}
			}
		}()
		go func() {
			for {
				select {
				case <-mOpen.ClickedCh:
					openAppWindow(ui.URL())
				case <-mEnd.ClickedCh:
					go func() {
						g := app.OpenGame()
						if g == "" || !messageBoxYesNo("Fechar "+g+"?", "O jogo fecha neste PC e a segunda tela some. O que não foi salvo dentro do jogo se perde.") {
							return
						}
						if err := app.EndPlaying(); err != nil {
							log.Printf("bandeja: não fechou o jogo: %v", err)
						}
					}()
				case <-mQuit.ClickedCh:
					app.away.release()
					app.applyMapping(false) // releases held keys, keeps the saved preference
					app.web.Close()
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
