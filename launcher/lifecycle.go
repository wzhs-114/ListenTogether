package main

import (
	"fmt"
	"os"
	"time"
)

// Only callers with fixed lifecycle messages may use this file. Never persist
// child stdout, argv, HTTP URLs or credentials.
func (a *App) recordLifecycle(message string) {
	if a.lifecyclePath == "" {
		return
	}
	a.lifecycleMu.Lock()
	defer a.lifecycleMu.Unlock()
	if info, err := os.Stat(a.lifecyclePath); err == nil && info.Size() > 128*1024 {
		if err = os.Rename(a.lifecyclePath, a.lifecyclePath+".1"); err != nil {
			return
		}
	}
	f, err := os.OpenFile(a.lifecyclePath, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0600)
	if err != nil {
		return
	}
	defer f.Close()
	fmt.Fprintf(f, "%s %s\n", time.Now().Format(time.RFC3339Nano), message)
}
