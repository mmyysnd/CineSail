package scanner

import (
	"strings"
	"unicode"
)

// VersionFallbackLabels removes the common filename prefix at a word boundary.
// A lone or indistinguishable stem keeps its complete name for a useful fallback.
func VersionFallbackLabels(paths []string) []string {
	labels := make([]string, len(paths))
	for i, p := range paths {
		labels[i] = stem(p)
	}
	if len(labels) < 2 {
		return labels
	}
	prefix := []rune(labels[0])
	for _, label := range labels[1:] {
		r := []rune(label)
		n := 0
		for n < len(prefix) && n < len(r) && unicode.ToLower(prefix[n]) == unicode.ToLower(r[n]) {
			n++
		}
		prefix = prefix[:n]
	}
	boundary := 0
	for i, r := range prefix {
		if unicode.IsSpace(r) || r == '.' || r == '_' || r == '-' {
			boundary = i + 1
		}
	}
	if boundary == 0 {
		return labels
	}
	for i, label := range labels {
		r := []rune(label)
		suffix := strings.Trim(string(r[boundary:]), " ._-")
		if suffix != "" {
			labels[i] = suffix
		}
	}
	return labels
}
