package main

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"launcher/pkg/config"
	"launcher/pkg/gateway"
	"launcher/pkg/personal"
	"launcher/pkg/profile"
	"launcher/pkg/secretbox"
)

const scanBudget = 800 * time.Millisecond
const maxScanDirs = 800
const maxRecordBytes = 2 << 20

var recordNames = [...]string{profile.Config, profile.Personal, profile.Nickname, profile.Ports, profile.Volume}

type legacyBundle struct {
	dir            string
	files          map[string][]byte
	cfg            *config.AppConfig
	ports          map[string]int
	substantial    bool
	personalLocked bool
	lastUsed       time.Time
}

// Read only the application records, never .bak, executable contents or
// other data. Check the bytes once and retain the validated snapshot for import.
func readLegacy(dir string) *legacyBundle {
	b := readVaultRecords(dir, readRecord)
	if b.cfg == nil && b.files[profile.Personal] == nil && b.files[profile.Nickname] == nil && b.files[profile.Volume] == nil {
		return nil
	}
	return b
}

func readVaultRecords(dir string, read func(string) ([]byte, os.FileInfo)) *legacyBundle {
	b := &legacyBundle{dir: dir, files: make(map[string][]byte)}
	for _, name := range recordNames {
		data, st := read(filepath.Join(dir, name))
		if st == nil {
			continue
		}
		obj := bytes.TrimSpace(data)
		if len(obj) == 0 || obj[0] != '{' {
			continue
		}
		switch name {
		case profile.Config:
			cfg, err := config.Decode(data) // same decoder and defaults as config.Read
			if err != nil && !errors.Is(err, secretbox.ErrUnseal) {
				continue
			}
			b.cfg = cfg
			b.substantial = cfg.NeteaseCookie != "" || cfg.BiliCookie != "" || cfg.AdminPassword != ""
		case profile.Personal:
			has, err := personal.HasCredential(data)
			if errors.Is(err, secretbox.ErrUnseal) {
				b.personalLocked = true
			} else if err != nil {
				continue
			}
			b.substantial = b.substantial || has
		case profile.Nickname:
			nick, err := gateway.DecodeNickname(data)
			if err != nil {
				continue
			}
			b.substantial = b.substantial || nick != ""
		case profile.Ports:
			ports, err := gateway.DecodeImportedPorts(data)
			if err != nil {
				continue
			}
			b.ports = ports
		case profile.Volume:
			if _, err := profile.DecodeVolume(data); err != nil {
				continue
			}
			b.substantial = true
		}
		if (name == profile.Config || name == profile.Personal) && st.ModTime().After(b.lastUsed) {
			b.lastUsed = st.ModTime()
		}
		b.files[name] = data
	}
	return b
}

func ordinary(st os.FileInfo) bool { return st.Mode()&os.ModeSymlink == 0 && !reparsePoint(st) }

func readRecord(path string) ([]byte, os.FileInfo) {
	st, err := os.Lstat(path)
	if err != nil || !ordinary(st) || !st.Mode().IsRegular() || st.Size() > maxRecordBytes {
		return nil, nil
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, nil
	}
	defer f.Close()
	opened, err := f.Stat()
	if err != nil || !os.SameFile(st, opened) {
		return nil, nil
	}
	data, err := io.ReadAll(io.LimitReader(f, maxRecordBytes+1))
	if err != nil || len(data) > maxRecordBytes {
		return nil, nil
	}
	return data, st
}

func skipLegacyDir(name string) bool {
	name = strings.ToLower(name)
	switch name {
	case "node_modules", "target", "build", "windows", "appdata", "programdata", "users":
		return true
	}
	return strings.HasPrefix(name, ".") || strings.HasPrefix(name, "$") || strings.HasPrefix(name, "qa-") || strings.Contains(name, "smoke") ||
		strings.HasPrefix(name, "musicparty-backup-") || strings.HasPrefix(name, "listentogether-backup-") || strings.HasPrefix(name, "pre-")
}

// Check root ancestors too: a directly specified root (or a bin selection)
// can itself sit below a junction. Descendants are then checked as encountered.
func safeDirectory(dir string) bool {
	if !filepath.IsAbs(dir) {
		return false
	}
	for p := dir; ; p = filepath.Dir(p) {
		st, err := os.Lstat(p)
		if err != nil || !st.IsDir() || !ordinary(st) {
			return false
		}
		if filepath.Dir(p) == p {
			return true
		}
	}
}

type scanRoot struct {
	dir   string
	depth int
}

func legacyRoots(base string) []scanRoot {
	var roots []scanRoot
	if value := os.Getenv("MUSICPARTY_LEGACY_SCAN_ROOTS"); value != "" {
		for _, dir := range filepath.SplitList(value) {
			if filepath.IsAbs(dir) {
				roots = append(roots, scanRoot{filepath.Clean(dir), 3})
			}
		}
		return roots
	}
	// With an explicit profile, tests/QA still need explicit scan roots.
	if profile.Isolated() {
		return nil
	}
	return installRoots(base, userScanFolders())
}

func installRoots(base string, userFolders []string) []scanRoot {
	var roots []scanRoot
	parent := filepath.Dir(base)
	add := func(dir string, depth int) {
		if !filepath.IsAbs(dir) {
			return
		}
		for p := dir; filepath.Dir(p) != p; p = filepath.Dir(p) {
			name := filepath.Base(p)
			// Do not enumerate the Users container itself; ordinary installs
			// and known folders below the current user's home are valid roots.
			if skipLegacyDir(name) && !(p != dir && strings.EqualFold(name, "users")) {
				return
			}
		}
		roots = append(roots, scanRoot{dir, depth})
	}
	add(base, 0)
	add(parent, 2)
	add(filepath.Dir(parent), 2)
	for _, dir := range userFolders {
		add(dir, 3)
	}
	return roots
}

// The worker only reads. Even a blocked filesystem call cannot hold startup
// beyond the budget or write a late result after the user has saved/logged out.
func discoverLegacy(base, vault string) *legacyBundle {
	ctx, cancel := context.WithTimeout(context.Background(), scanBudget)
	defer cancel()
	results := make(chan *legacyBundle)
	go func() {
		defer close(results)
		var best *legacyBundle
		visit := func(dir string) {
			b := readLegacy(dir)
			if b != nil && (best == nil || b.substantial && !best.substantial || b.substantial == best.substantial && b.lastUsed.After(best.lastUsed)) {
				best = b
				select {
				case results <- b:
				case <-ctx.Done():
				}
			}
		}
		walkLegacy(ctx, legacyRoots(base), base, vault, visit)
	}()
	var best *legacyBundle
	for {
		select {
		case b, ok := <-results:
			if !ok {
				return best
			}
			best = b
		case <-ctx.Done():
			return best
		}
	}
}

func walkLegacy(ctx context.Context, roots []scanRoot, base, vault string, visit func(string)) {
	seen := make(map[string]int)
	var queue []scanRoot
	enqueue := func(root scanRoot) {
		if len(queue) >= maxScanDirs || skipLegacyDir(filepath.Base(root.dir)) || profile.SamePath(root.dir, vault) {
			return
		}
		key := filepath.Clean(root.dir)
		if filepath.Separator == '\\' {
			key = strings.ToLower(key)
		}
		if depth, ok := seen[key]; ok && depth >= root.depth {
			return
		}
		seen[key] = root.depth
		queue = append(queue, root)
	}
	// Finish the higher-priority root's BFS before enumerating the next.
	// A large Downloads directory must not consume the budget before the
	// old package right beside this executable is examined.
	for _, root := range roots {
		if ctx.Err() != nil || len(queue) >= maxScanDirs {
			return
		}
		if !localScanRoot(root.dir) || !safeDirectory(root.dir) {
			continue
		}
		start := len(queue)
		enqueue(root)
		for i := start; i < len(queue) && ctx.Err() == nil; i++ {
			scanLegacyDir(ctx, queue[i], base, len(queue) < maxScanDirs, enqueue, visit)
		}
	}
}

func scanLegacyDir(ctx context.Context, r scanRoot, base string, descend bool, enqueue func(scanRoot), visit func(string)) {
	f, err := os.Open(r.dir)
	if err != nil {
		return
	}
	defer f.Close()
	identity, marker := false, profile.SamePath(r.dir, base)
	visited := false
	for ctx.Err() == nil {
		entries, err := f.ReadDir(64)
		for _, e := range entries {
			name := strings.ToLower(e.Name())
			if e.IsDir() {
				if r.depth > 0 && descend && !skipLegacyDir(name) {
					if st, err := e.Info(); err == nil && ordinary(st) {
						enqueue(scanRoot{filepath.Join(r.dir, e.Name()), r.depth - 1})
					}
				}
				continue
			}
			switch {
			case name == profile.Config || name == profile.Personal || name == profile.Nickname || name == profile.Volume:
				identity = true
			case isLauncherExecutable(name) || name == "build-manifest.json" || name == "readme-integrated.md" || name == profile.Ports:
				if st, err := e.Info(); err == nil && st.Mode().IsRegular() && ordinary(st) {
					marker = true
				}
			}
		}
		if !visited && identity && marker && ctx.Err() == nil {
			visit(r.dir)
			visited = true
			if r.depth == 0 {
				return
			}
		}
		if err != nil {
			return
		}
	}
}
