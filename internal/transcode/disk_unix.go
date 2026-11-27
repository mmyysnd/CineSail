//go:build !windows

package transcode

import "os"

func pendingFile(error) bool { return false }

func openSegment(path string) (*os.File, error) { return os.Open(path) }
