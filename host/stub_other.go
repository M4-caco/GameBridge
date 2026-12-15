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
