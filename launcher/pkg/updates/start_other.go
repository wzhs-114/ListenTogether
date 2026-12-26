//go:build !windows

package updates

func startVerified(path, hash string) error { return invalid }
