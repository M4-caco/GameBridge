package main

import (
	"errors"
	"strings"
)

type Guest struct {
	Name string `json:"name"`
	UUID string `json:"uuid"`
}

// PairGuest approves a device (e.g. Moonlight on someone else's PC) with the PIN it shows, as a guest.
func (s *Sunshine) PairGuest(pin, name string) error {
	name = strings.TrimSpace(name)
	if name == "" {
		name = "PC"
	}
	var r struct {
		Status bool `json:"status"`
	}
	if err := s.do("POST", "/api/pin", map[string]any{"pin": strings.TrimSpace(pin), "name": guestPrefix + name}, &r); err != nil {
		return err
	}
	if !r.Status {
		return errors.New("o PIN não bateu ou o pedido expirou: no outro PC, clique de novo no seu PC no Moonlight para gerar outro PIN")
	}
	return s.TrustClients()
}

func (s *Sunshine) Guests() ([]Guest, error) {
	var r struct {
		Clients []Guest `json:"named_certs"`
	}
	if err := s.do("GET", "/api/clients/list", nil, &r); err != nil {
		return nil, err
	}
	out := []Guest{}
	for _, c := range r.Clients {
		if isGuest(c.Name) {
			c.Name = strings.TrimPrefix(c.Name, guestPrefix)
			out = append(out, c)
		}
	}
	return out, nil
}

func (s *Sunshine) RemoveGuest(uuid string) error {
	return s.do("POST", "/api/clients/unpair", map[string]any{"uuid": uuid}, nil)
}
