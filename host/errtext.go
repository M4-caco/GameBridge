package main

import (
	"regexp"
	"slices"
	"strings"
)

// errTexts turns raw errors (HTTP codes, the Go network stack, parsers) into what to do, in Portuguese.
// The first match wins; anything that matches none is already ours and goes through as it is.
var errTexts = []struct {
	re  *regexp.Regexp
	say string
}{
	{regexp.MustCompile(`vdf:`), "Não deu para ler a lista de jogos da Steam. Abra a Steam uma vez e clique em Atualizar."},
	{regexp.MustCompile(`OpenRGB --profile`), "O OpenRGB não trocou as luzes. Confira se o nome do perfil é igual ao que você criou no OpenRGB."},
	{regexp.MustCompile(`\(401\)|^401$|(?i)unauthorized`), "O serviço de transmissão recusou o usuário e a senha. Entre de novo com os dados dele."},
	{regexp.MustCompile(`(version\.txt|PRO2SIR-Setup\.exe): HTTP \d+`), "Não deu para baixar a atualização agora. Tente de novo em alguns minutos."},
	{regexp.MustCompile(`download: HTTP \d+`), "Não deu para baixar o que falta agora. Tente de novo em alguns minutos."},
	{regexp.MustCompile(`\bHTTP \d{3}\b`), "O servidor respondeu com um erro. Tente de novo em alguns minutos."},
	{regexp.MustCompile(`(?i)request body too large`), "O pedido é grande demais. Se for uma imagem, use uma menor."},
	{regexp.MustCompile(`(?i)canceled by the user`), "O Windows não recebeu a permissão. Tente de novo e aceite o aviso do Windows."},
	{regexp.MustCompile(`(?i)timeout|deadline exceeded|timed out`), "Demorou demais para responder. Confira a internet e tente de novo."},
	{regexp.MustCompile(`(?i)no such host|network is unreachable|connection refused|actively refused|dial tcp|connectex`), "Não deu para conectar. Confira a internet, ou se o outro lado está ligado, e tente de novo."},
	{regexp.MustCompile(`(?i)connection reset|broken pipe|\bEOF\b`), "A conexão caiu no meio. Tente de novo."},
	{regexp.MustCompile(`(?i)invalid character|cannot unmarshal|^json:`), "Chegou uma resposta que o PRO2SIR não entendeu. Tente de novo; se continuar, reinicie o PRO2SIR."},
}

// explain returns the message for the window and, when it was rewritten, the raw text for "Detalhes".
func explain(raw string) (msg, detail string) {
	for _, t := range errTexts {
		if t.re.MatchString(raw) {
			return t.say, raw
		}
	}
	return raw, ""
}

// explainAll is explain for a list (the library's warnings), with the raw texts joined for "Detalhes".
func explainAll(raws []string) (msgs []string, detail string) {
	msgs = []string{}
	var details []string
	for _, r := range raws {
		m, d := explain(r)
		if d != "" {
			details = append(details, d)
		}
		if !slices.Contains(msgs, m) { // two broken Steam folders are one warning
			msgs = append(msgs, m)
		}
	}
	return msgs, strings.Join(details, "\n")
}
