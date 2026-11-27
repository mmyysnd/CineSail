//go:build !linux

package media

import "os/exec"

func watchParent(*exec.Cmd) {}
