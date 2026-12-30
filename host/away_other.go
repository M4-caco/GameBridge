//go:build !windows

package main

func noteStreamSink()       {}
func muteSpeakers() error   { return nil }
func unmuteSpeakers() error { return nil }
