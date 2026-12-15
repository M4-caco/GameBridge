//go:build !windows

package main

import "errors"

// Non-Windows stubs so the platform-neutral logic builds and tests anywhere.
var errWinOnly = errors.New("GameBridge Host roda apenas no Windows")

func runTray(string) error             { return errWinOnly }
func testPad()                         {}
func steamRoot() string                { return "" }
func epicManifestDir() string          { return "" }
func openURL(string)                   {}
func protect(string) (string, error)   { return "", errWinOnly }
func unprotect(string) (string, error) { return "", errWinOnly }

func readPad() (Pad, int, bool)                                          { return Pad{}, -1, false }
func foregroundExe() string                                              { return "" }
func runMapper(stop <-chan struct{}, cfg func() Config, st func(string)) { <-stop }
func pickExe() (string, bool)                                            { return "", false }
func openAppWindow(string)                                               {}
func sunshineService() (bool, bool)                                      { return false, false }
func startSunshine() error                                               { return errWinOnly }
func installSunshine() error                                             { return errWinOnly }
func pickImage() (string, bool)                                          { return "", false }
func installedApps() []InstalledApp                                      { return nil }
