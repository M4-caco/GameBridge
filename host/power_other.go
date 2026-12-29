//go:build !windows

package main

const canShutdown = false

func powerOff() error { return errWinOnly }
