//go:build !linux && !windows && !darwin

package auth

func detectLowMemory() bool { return false }
