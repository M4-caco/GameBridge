package main

import (
	"strings"
	"testing"
)

func TestExplain(t *testing.T) {
	for raw, want := range map[string]string{
		"Steam: vdf: chave \"apps\" sem valor":                     "Steam",
		"version.txt: HTTP 503":                                    "atualização",
		"o serviço de transmissão recusou usuário/senha (401)":     "recusou o usuário",
		"Get \"https://x\": dial tcp: lookup x: no such host":      "conectar",
		"o download parou no meio: unexpected EOF":                 "caiu",
		"OpenRGB --profile Black: exit status 1 perfil não existe": "OpenRGB",
		"http: request body too large":                             "grande demais",
	} {
		msg, detail := explain(raw)
		if detail != raw || !strings.Contains(msg, want) {
			t.Errorf("%q: %q / %q", raw, msg, detail)
		}
	}
	if msg, detail := explain("usuário ou senha incorretos"); msg != "usuário ou senha incorretos" || detail != "" {
		t.Errorf("our own text changed: %q %q", msg, detail)
	}
	if msgs, detail := explainAll([]string{"Steam: vdf: a", "Steam: vdf: b", "Jogo: executável não encontrado (C:\\j.exe)"}); len(msgs) != 2 || detail != "Steam: vdf: a\nSteam: vdf: b" {
		t.Errorf("explainAll: %q %q", msgs, detail)
	}
}
