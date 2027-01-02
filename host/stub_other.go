//go:build !windows

package main

import (
	"errors"
	"os/exec"
	"time"
)

// Non-Windows stubs so the platform-neutral logic builds and tests anywhere.
var errWinOnly = errors.New("PRO2SIR (PC) roda apenas no Windows")

func runTray(string, bool) error       { return errWinOnly }
func testPad()                         {}
func steamRoot() string                { return "" }
func epicManifestDir() string          { return "" }
func openURL(string)                   {}
func protect(string) (string, error)   { return "", errWinOnly }
func unprotect(string) (string, error) { return "", errWinOnly }

func readPad() (Pad, int, bool)                                          { return Pad{}, -1, false }
func readPads() (Pad, int)                                               { return Pad{}, 0 }
func foregroundExe() string                                              { return "" }
func foregroundDialog() string                                           { return "" }
func foregroundPID() uint32                                              { return 0 }
func runDialogPad()                                                      {}
func userIdle() time.Duration                                            { return time.Hour }
func focusWindow(uintptr) error                                          { return errWinOnly }
func minimized(uintptr) bool                                             { return false }
func physicalPixels() func()                                             { return func() {} }
func displays() []display                                                { return nil }
func windowsOpen() []window                                              { return nil }
func (g *openGame) finish() error                                        { return nil }
func running(uint32) bool                                                { return false }
func moveWindow(uintptr, rect, bool) error                               { return errWinOnly }
func makePrimary(string)                                                 {}
func liveMonitors(bool)                                                  {}
func (g *openGame) running() []uint32                                    { return nil }
func displayCount() int                                                  { return 0 }
func runMapper(stop <-chan struct{}, cfg func() Config, st func(string)) { <-stop }
func pickExe() (string, bool)                                            { return "", false }
func brandWindow(string)                                                 {}
func brandProcess(uint32, string, <-chan struct{})                       {}
func openAppWindow(string)                                               {}
func openEdge(string, string)                                            {}
func sunshineService() (bool, bool)                                      { return false, false }
func startSunshine() error                                               { return errWinOnly }
func installHostParts(map[string]bool) error                             { return errWinOnly }
func runParts([]string) error                                            { return errWinOnly }
func serviceDir() string                                                 { return "" }
func checkParts() pcParts                                                { return pcParts{} }
func hideWindow(*exec.Cmd)                                               {}
func stableIPv6() string                                                 { return "" }
func installedApps() []InstalledApp                                      { return nil }
func virtualAudioDevices() (bool, bool)                                  { return false, false }
func applyNight(Night, bool) error                                       { return nil }
func findOpenRGB() string                                                { return "" }
func setAutostart(bool) error                                            { return errWinOnly }
func isAutostart() bool                                                  { return false }
func pickFolder(string) (string, bool)                                   { return "", false }
func allowSunshineInFirewall() error                                     { return errWinOnly }
func allowSite() error                                                   { return nil }
func addSiteRule() error                                                 { return errWinOnly }
func startDetached(string, ...string) error                              { return errWinOnly }
func sampleMetrics() Metrics                                             { return Metrics{GPUTemp: -1, GPUUse: -1, CPUUse: -1, CPUTemp: -1} }
func installSelf(installOptions) error                                   { return errWinOnly }
func uninstall() error                                                   { return errWinOnly }
func openSetupWindow(string)                                             {}
