//go:build !windows

package main

func watchPlayerAudioSessions() func() { return func() {} }
