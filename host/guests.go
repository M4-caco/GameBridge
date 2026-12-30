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

// Device is one line of "Quem acessa este PC": a phone with the app, a browser with the link, or a guest.
type Device struct {
	ID    string `json:"id"` // what /api/guests/remove takes
	Name  string `json:"name"`
	Kind  string `json:"kind"` // app, web, or guest (another PC with the PRO2SIR)
	Guest bool   `json:"guest"`
	On    bool   `json:"on"` // playing right now
}

// Devices lists everyone with access: the page's devices (each also a client of the service), then the service's
// other clients. Without the service it still returns the page's devices, with the error.
func (a *App) Devices() ([]Device, error) {
	out, web := []Device{}, map[string]bool{}
	for _, d := range a.Cfg().WebDevices {
		web[d.UUID] = true
		out = append(out, Device{d.ID, d.Name, "web", d.Guest, a.web.connected(d.ID)})
	}
	s, err := a.client()
	if err != nil {
		return out, err
	}
	list, err := s.devices()
	for _, d := range list {
		if web[d.UUID] {
			continue
		}
		kind := "app"
		if isGuest(d.Name) {
			kind, d.Name = "guest", strings.TrimPrefix(d.Name, guestPrefix)
		}
		out = append(out, Device{d.UUID, d.Name, kind, kind == "guest", d.On})
	}
	return out, err
}
