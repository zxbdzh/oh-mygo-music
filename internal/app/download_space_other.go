//go:build !windows && !linux && !darwin

package app

func diskAvailable(string) (uint64, bool) { return 0, false }
