package main

// Everything PRO2SIR needs on this PC, installable from one button (and by the installer).
type Need struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Desc string `json:"desc"`
	OK   bool   `json:"ok"`
}

// needs lists what this PC should have: a PC that only plays on another one doesn't need the host parts.
func needs(guestOnly bool) []Need {
	remote := Need{"remote", "Jogar em outro PC", "Abre os jogos do outro PC neste aqui (Moonlight, gratuito).", moonlightReady()}
	if guestOnly {
		return []Need{remote}
	}
	installed, _ := sunshineService()
	steam, cable := virtualAudioDevices()
	return []Need{
		{"service", "Serviço de transmissão", "Envia a imagem dos jogos, numa tela virtual separada da sua.", installed},
		{"audio", "Alto-falante virtual", "Faz o som sair só em quem está jogando, e não no PC. Precisa reiniciar o PC uma vez.", steam || cable},
		remote,
	}
}

// installNeeds installs what is missing. The host parts run in one Windows window with one permission prompt.
func installNeeds(guestOnly bool) error {
	defer setStep("")
	missing := map[string]bool{}
	for _, n := range needs(guestOnly) {
		missing[n.ID] = !n.OK
	}
	if missing["service"] || missing["audio"] {
		if err := installHostParts(missing["service"], missing["audio"]); err != nil {
			return err
		}
	}
	return ensureMoonlight()
}
