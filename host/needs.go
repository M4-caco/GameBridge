package main

import (
	"fmt"
	"strings"
)

// Everything PRO2SIR needs on this PC. Fix says who solves a missing item: "install" (our button, all at once)
// or "windows" (Windows Update, which also brings graphics drivers).
type Need struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Desc string `json:"desc"`
	OK   bool   `json:"ok"`
	Fix  string `json:"fix"`
}

// pcParts is what checkParts finds on this PC.
type pcParts struct {
	Service, VirtualDisplay, Gamepad, Audio bool
	WindowsBuild                            uint32
	GPUs                                    []gpuDriver
}

type gpuDriver struct{ Name, Provider, Date string } // Date as Windows writes it: M-D-YYYY

// minWindowsBuild is Windows 10 22H2, its last version. Older ones lack updates the virtual display relies on.
const minWindowsBuild = 19045

func windowsName(build uint32) string {
	if build >= 22000 {
		return fmt.Sprintf("Windows 11 (compilação %d)", build)
	}
	return fmt.Sprintf("Windows 10 (compilação %d)", build)
}

// realGPU picks the maker's graphics driver; Windows' generic one can't encode or decode video.
func realGPU(list []gpuDriver) (gpuDriver, bool) {
	for _, g := range list {
		p := strings.ToLower(g.Provider)
		for _, maker := range []string{"nvidia", "advanced micro", "amd", "intel", "qualcomm"} {
			if strings.HasPrefix(p, maker) {
				return g, true
			}
		}
	}
	return gpuDriver{}, false
}

// needs lists what this PC should have: a PC that only plays on another one doesn't need the host parts.
func needs(guestOnly bool, p pcParts) []Need {
	win := Need{"windows", "Windows", windowsName(p.WindowsBuild) + ". Atualizado o bastante.", p.WindowsBuild >= minWindowsBuild, "windows"}
	if !win.OK {
		win.Desc = windowsName(p.WindowsBuild) + ". Versão antiga: atualize para o PRO2SIR funcionar direito."
	}
	g, ok := realGPU(p.GPUs)
	gpu := Need{"gpu", "Driver da placa de vídeo", "O Windows está com um driver genérico, que não serve para jogar. O Windows Update costuma trazer o certo.", ok, "windows"}
	if ok {
		gpu.Desc = g.Name
		if d := strings.Split(g.Date, "-"); len(d) == 3 {
			gpu.Desc += fmt.Sprintf(", driver de %02s/%s", d[0], d[2])
		}
	}
	remote := Need{"remote", "Jogar em outro PC", "Abre os jogos do outro PC neste aqui (Moonlight, gratuito).", moonlightReady(), "install"}
	if guestOnly {
		return []Need{remote, gpu, win}
	}
	return []Need{
		{"service", "Serviço de transmissão", "Envia a imagem dos jogos.", p.Service, "install"},
		{"display", "Tela virtual", "A tela separada onde os jogos abrem.", p.VirtualDisplay, "install"},
		{"gamepad", "Controle virtual", "Faz o controle de quem joga aparecer como controle de Xbox no PC.", p.Gamepad, "install"},
		{"audio", "Alto-falante virtual", "Faz o som sair só em quem está jogando, e não no PC. Precisa reiniciar o PC uma vez.", p.Audio, "install"},
		remote, gpu, win,
	}
}

// installNeeds installs what is missing. The host parts run in one Windows window with one permission prompt.
func installNeeds(guestOnly bool) error {
	defer setStep("")
	missing := map[string]bool{}
	host := false
	for _, n := range needs(guestOnly, checkParts()) {
		if !n.OK && n.Fix == "install" {
			missing[n.ID] = true
			host = host || n.ID != "remote"
		}
	}
	if host {
		if err := installHostParts(missing); err != nil {
			return err
		}
	}
	return ensureMoonlight()
}
