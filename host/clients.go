package main

import "fmt"

// permAll is the host's "all permissions" bit set (inputs | operations | list, view, launch).
// Phones paired after the first one only get "view + list", so launching a game answers 403.
const permAll = 0x1F<<8 | 0x1F<<16 | 0x7<<24

// TrustClients gives every paired phone full permissions and makes it always stream on a virtual
// display. Only phones that paired with the PIN from our QR code are in this list.
func (s *Sunshine) TrustClients() error {
	var r struct {
		Clients []map[string]any `json:"named_certs"`
	}
	if err := s.do("GET", "/api/clients/list", nil, &r); err != nil {
		return err
	}
	for _, c := range r.Clients {
		perm, _ := c["perm"].(float64)
		if int(perm) == permAll && c["always_use_virtual_display"] == true {
			continue
		}
		c["perm"] = permAll
		c["always_use_virtual_display"] = true
		if err := s.do("POST", "/api/clients/update", c, nil); err != nil {
			return fmt.Errorf("%v: %w", c["name"], err)
		}
	}
	return nil
}
