package main

import "errors"

func (w *Web) openStream(d WebDevice, p playRequest, s *webSession) (webStream, error) {
	return nil, errors.New("x")
}
func (w *Web) pairDevice(d *WebDevice) error            { return nil }
func (w *Web) listGames(d WebDevice) ([]webGame, error) { return nil, nil }
