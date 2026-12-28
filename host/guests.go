package main

import "strings"

type Guest struct {
	Name string `json:"name"`
	UUID string `json:"uuid"`
	On   bool   `json:"connected"` // playing right now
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
