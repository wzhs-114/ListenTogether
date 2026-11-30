//go:build split_runtime

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSplitRuntimeRequiresFilesNextToTheLauncher(t *testing.T) {
	bin := filepath.Join(t.TempDir(), "bin")
	for _, name := range requiredRuntime {
		p := filepath.Join(bin, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(name), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := prepareRuntime(bin, nil); err != nil {
		t.Fatal(err)
	}
	modules := filepath.Join(bin, "jre", "lib", "modules")
	if err := os.Truncate(modules, 0); err != nil {
		t.Fatal(err)
	}
	if err := prepareRuntime(bin, nil); err == nil ||
		!strings.Contains(err.Error(), "bin/jre/lib/modules") || !strings.Contains(err.Error(), "完整解压") {
		t.Fatalf("wanted a recoverable partial-install error, got %v", err)
	}
	if err := os.Remove(modules); err != nil {
		t.Fatal(err)
	}
	if err := prepareRuntime(bin, nil); err == nil {
		t.Fatal("missing runtime must not be treated as prepared")
	}
	if _, err := os.Stat(modules); !os.IsNotExist(err) {
		t.Fatal("the thin launcher must not create its own copy")
	}
}
