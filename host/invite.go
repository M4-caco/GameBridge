package main

import (
	"encoding/base64"
	"encoding/csv"
	"encoding/json"
	"errors"
	"log"
	"os"
	"regexp"
	"strings"
	"time"
)

// Steam-like library sharing between two PCs: this PC (with the games) creates an invite; the other PC pastes it
// in PRO2SIR, which downloads Moonlight there, pairs as a guest (games only, controller only) and lists the games.

type Invite struct {
	Name  string   `json:"n"` // this PC's name, shown on the other PC
	Addrs []string `json:"a"` // where to reach it: LAN, IPv6, public IPv4
	Pin   string   `json:"p"` // one-time pairing PIN
}

const invitePrefix = "PRO2SIR-"

func encodeInvite(i Invite) string {
	b, _ := json.Marshal(i)
	return invitePrefix + base64.RawURLEncoding.EncodeToString(b)
}

var pinRe = regexp.MustCompile(`^\d{4}$`)

func decodeInvite(code string) (Invite, error) {
	var i Invite
	code = strings.Join(strings.Fields(code), "") // pasted from a chat app: may wrap
	b, err := base64.RawURLEncoding.DecodeString(strings.TrimPrefix(code, invitePrefix))
	if err != nil || json.Unmarshal(b, &i) != nil || !pinRe.MatchString(i.Pin) || len(i.Addrs) == 0 {
		return Invite{}, errors.New("convite inválido: copie o convite inteiro, começando por " + invitePrefix)
	}
	return i, nil
}

// inviteAddrs: the LAN address first (quickest when both PCs are home), then the ones that work from outside.
func inviteAddrs(lan string, r Remote) []string {
	var out []string
	for _, a := range []string{lan, r.IPv6, r.Usable()} {
		if a != "" {
			out = append(out, a)
		}
	}
	return out
}

// CreateInvite makes an invite valid for 10 minutes and approves the guest's pairing in the background.
func (a *App) CreateInvite(guest string) (string, error) {
	s, err := a.client()
	if err != nil {
		return "", err
	}
	guest = strings.TrimSpace(guest)
	if guest == "" {
		guest = "PC"
	}
	ip, _ := localIP()
	addrs := inviteAddrs(ip, currentRemote())
	if len(addrs) == 0 {
		return "", errors.New("não achei o endereço deste PC na rede")
	}
	host, _ := os.Hostname()
	inv := Invite{Name: host, Addrs: addrs, Pin: newPIN()}
	go func() {
		got, err := s.ApprovePairings(inv.Pin, guestPrefix+guest, time.Now().Add(10*time.Minute), time.Second)
		if err != nil || len(got) == 0 {
			return
		}
		for _, wait := range []time.Duration{3, 10, 30} { // the guest finishes pairing a moment after the PIN
			time.Sleep(wait * time.Second)
			if err := s.TrustClients(); err != nil {
				log.Printf("permissões do convidado: %v", err)
			}
		}
	}()
	return encodeInvite(inv), nil
}

// parseMoonlightList reads `Moonlight list <host> --csv` (header line first) into visible game names.
func parseMoonlightList(out string) []string {
	r := csv.NewReader(strings.NewReader(out))
	r.LazyQuotes, r.TrimLeadingSpace, r.FieldsPerRecord = true, true, -1
	recs, _ := r.ReadAll()
	var names []string
	for i, rec := range recs {
		if i == 0 && len(rec) > 0 && rec[0] == "Name" {
			continue
		}
		if len(rec) >= 5 && rec[4] == "true" { // hidden
			continue
		}
		if len(rec) > 0 && rec[0] != "" {
			names = append(names, rec[0])
		}
	}
	return names
}

// moonlightHost writes an address the way Moonlight expects it (IPv6 in brackets).
func moonlightHost(addr string) string {
	if strings.Contains(addr, ":") && !strings.HasPrefix(addr, "[") {
		return "[" + addr + "]"
	}
	return addr
}
