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
	return s.PairPIN(pin, guestPrefix+name)
}

// PairPIN approves the device that is showing this PIN. Its name says what it may do: see TrustClients.
func (s *Sunshine) PairPIN(pin, name string) error {
	before, err := s.clientIDs()
	if err != nil {
		return err
	}
	accepted, err := s.sendPIN(strings.TrimSpace(pin), name)
	if err != nil {
		return err
	}
	if !accepted {
		return errors.New("nenhum aparelho está esperando esse número: no Moonlight, toque de novo neste PC e digite aqui o número novo")
	}
	if !s.newClient(before, s.acceptWait) { // a wrong PIN is accepted too: only the list tells
		// shortcut: only for the App Store's 9.0.2; a later one with its own uniqueid needs one more try after a wrong PIN
		clearPairing("localhost", sharedUID)
		return errors.New("o número não bateu: no Moonlight, toque de novo neste PC e digite aqui o número novo")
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
