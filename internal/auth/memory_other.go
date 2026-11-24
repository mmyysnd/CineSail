//go:build !linux && !windows && !darwin

package auth

func lowMemory() bool { return false }
