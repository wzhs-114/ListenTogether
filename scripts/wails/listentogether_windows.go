//go:build windows

// Built as an extra file of the pinned Wails Windows frontend via go -overlay.
// No Wails source or module-cache file is changed. Wails v2 does not expose the
// controller through its public runtime. Only native Go receives this callback.
package windows

import "github.com/wailsapp/go-webview2/pkg/edge"

func (f *Frontend) WithListenTogetherView(ready func(uintptr, *edge.Chromium)) {
	f.mainWindow.Invoke(func() {
		ready(f.mainWindow.Handle(), f.chromium)
	})
}
