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
	accepted, err := s.sendPIN(strings.TrimSpace(pin), guestPrefix+name)
	if err != nil {
		return err
	}
	if !accepted {
		return errors.New("o PIN não bateu ou o pedido expirou: no outro PC, clique de novo no seu PC no Moonlight para gerar outro PIN")
	}
	return s.TrustClients()
}

// devices is every paired device, guests or not.
func (s *Sunshine) devices() ([]Guest, error) {
	var r struct {
		Clients []Guest `json:"named_certs"`
	}
	err := s.do("GET", "/api/clients/list", nil, &r)
	return r.Clients, err
}

func (s *Sunshine) Guests() ([]Guest, error) {
	list, err := s.devices()
	if err != nil {
		return nil, err
	}
	out := []Guest{}
	for _, c := range list {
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
