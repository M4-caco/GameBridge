package main

import (
	"fmt"
	"log"
	"strings"
	"time"
)

// permAll is the host's "all permissions" bit set (inputs | operations | list, view, launch).
// Phones paired after the first one only get "view + list", so launching a game answers 403.
const permAll = 0x1F<<8 | 0x1F<<16 | 0x7<<24

// permGuest: list, view and launch games with a controller only. No keyboard or mouse (so no way out of the game
// to the desktop), no clipboard, files or commands.
const permGuest = 1<<8 | 0x7<<24

// guestPrefix marks devices paired as guests (another person's PC running Moonlight); see PairGuest.
const guestPrefix = "Convidado: "

func isGuest(name string) bool { return strings.HasPrefix(name, guestPrefix) }

// TrustClients gives every paired phone full permissions (guests get permGuest) and makes every device
// always stream on a virtual display.
func (s *Sunshine) TrustClients() error {
	var r struct {
		Clients []map[string]any `json:"named_certs"`
	}
	if err := s.do("GET", "/api/clients/list", nil, &r); err != nil {
		return err
	}
	for _, c := range r.Clients {
		want := permAll
		if name, _ := c["name"].(string); isGuest(name) {
			want = permGuest
		}
		perm, _ := c["perm"].(float64)
		if int(perm) == want && c["always_use_virtual_display"] == true {
			continue
		}
		c["perm"] = want
		c["always_use_virtual_display"] = true
		if err := s.do("POST", "/api/clients/update", c, nil); err != nil {
			return fmt.Errorf("%v: %w", c["name"], err)
		}
	}
	return nil
}

// trustAfterPairing calls TrustClients after each wait (in seconds): a device finishes pairing, and only then shows
// up in the list, a moment after its PIN is accepted.
func (s *Sunshine) trustAfterPairing(who string, waits ...time.Duration) {
	for _, wait := range waits {
		time.Sleep(wait * time.Second)
		if err := s.TrustClients(); err != nil {
			log.Printf("permissões do %s: %v", who, err)
		}
	}
}
