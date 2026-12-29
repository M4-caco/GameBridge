//go:build windows

package main

const canShutdown = true

// powerOff asks Windows to shut down in 20 s: the wait lets the phone's "quit game" reach the game first,
// and a delay also makes Windows close whatever is still open.
func powerOff() error {
	return hiddenCmd("shutdown", "/s", "/t", "20", "/c", "PRO2SIR: desligando a pedido do celular").Run()
}
