//go:build !windows

package main

import "context"

func openBiliLogin(context.Context, func()) (string, error) { return "", errBiliWindow }
func runBiliLoginChild() error                              { return errBiliWindow }
