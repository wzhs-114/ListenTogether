//go:build !windows

package main

func watchPlayerWindowRestore() func() { return func() {} }
