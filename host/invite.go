package main

import (
	"encoding/base32"
	"encoding/binary"
	"errors"
	"fmt"
	"hash/crc32"
	"log"
	"net"
	"strings"
	"time"
)

// Steam-like library sharing between two PCs: this PC (with the games) creates a code; the other PC pastes it in
// PRO2SIR, which already has everything it needs in the code: where this PC is and the one-time pairing PIN.

type Invite struct {
	Addrs []string // where to reach the PC with the games: LAN, IPv6, public IPv4
	Pin   string   // one-time pairing PIN
}

const (
	invitePrefix = "PRO2SIR-"
	inviteValid  = 10 * time.Minute
)

// base32 (A-Z, 2-7): survives chat apps, which turn _x_ or *x* into formatting.
var inviteEnc = base32.StdEncoding.WithPadding(base32.NoPadding)

// encodeInvite packs: flags (1 byte: 1=LAN, 2=IPv6, 4=public IPv4), PIN (2), the addresses, checksum (2).
func encodeInvite(i Invite) string {
	var pin uint16
	fmt.Sscanf(i.Pin, "%d", &pin)
	b := []byte{0, byte(pin >> 8), byte(pin)}
	for _, a := range i.Addrs {
		ip := net.ParseIP(a)
		switch v4 := ip.To4(); {
		case ip == nil:
			continue
		case v4 == nil:
			b[0] |= 2
			b = append(b, ip.To16()...)
		case b[0] == 0 && (v4.IsPrivate() || v4.IsLinkLocalUnicast()):
			b[0] |= 1
			b = append(b, v4...)
		default:
			b[0] |= 4
			b = append(b, v4...)
		}
	}
	b = binary.BigEndian.AppendUint16(b, uint16(crc32.ChecksumIEEE(b)))
	return invitePrefix + inviteEnc.EncodeToString(b)
}

// decodeInvite finds the code anywhere in the pasted text (the whole chat message is fine).
func decodeInvite(text string) (Invite, error) {
	text = strings.ToUpper(strings.Join(strings.Fields(text), ""))
	for _, part := range strings.Split(text, invitePrefix)[1:] {
		if i, ok := decodeInviteBody(part); ok {
			return i, nil
		}
	}
	return Invite{}, errors.New("código inválido: copie a mensagem inteira que a outra pessoa mandou")
}

func decodeInviteBody(s string) (i Invite, ok bool) {
	if len(s) < 8 {
		return
	}
	head, err := inviteEnc.DecodeString(s[:8]) // 5 bytes: flags and PIN are in the first 3
	if err != nil || head[0] == 0 || head[0] > 7 {
		return
	}
	n := 3 + 2
	for bit, size := range map[byte]int{1: 4, 2: 16, 4: 4} {
		if head[0]&bit != 0 {
			n += size
		}
	}
	if l := inviteEnc.EncodedLen(n); len(s) >= l {
		s = s[:l] // whatever follows is the rest of the message
	}
	b, err := inviteEnc.DecodeString(s)
	if err != nil || len(b) != n || binary.BigEndian.Uint16(b[n-2:]) != uint16(crc32.ChecksumIEEE(b[:n-2])) {
		return
	}
	i.Pin = fmt.Sprintf("%04d", binary.BigEndian.Uint16(b[1:]))
	b = b[3 : n-2]
	for _, f := range []struct {
		bit  byte
		size int
	}{{1, 4}, {2, 16}, {4, 4}} {
		if head[0]&f.bit != 0 {
			i.Addrs = append(i.Addrs, net.IP(b[:f.size]).String())
			b = b[f.size:]
		}
	}
	return i, true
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

// CreateInvite makes a code valid for 10 minutes and approves the guest's pairing in the background.
func (a *App) CreateInvite(guest string) (string, error) {
	s, err := a.client()
	if err != nil {
		return "", err
	}
	if err := s.Ping(); err != nil {
		return "", err
	}
	guest = strings.TrimSpace(guest)
	if guest == "" {
		guest = "PC"
	}
	ip, _ := localIP()
	inv := Invite{Addrs: inviteAddrs(ip, currentRemote()), Pin: newPIN()}
	if len(inv.Addrs) == 0 {
		return "", errors.New("não achei o endereço deste PC na rede")
	}
	live := a.useOnlyPIN(inv.Pin)
	go func() {
		got, err := s.ApprovePairings(inv.Pin, guestPrefix+guest, time.Now().Add(inviteValid), time.Second, live)
		if err != nil || len(got) == 0 {
			return
		}
		for _, wait := range []time.Duration{1, 2, 10, 30} { // the guest finishes pairing a moment after the PIN
			time.Sleep(wait * time.Second)
			if err := s.TrustClients(); err != nil {
				log.Printf("permissões do convidado: %v", err)
			}
		}
	}()
	return encodeInvite(inv), nil
}
