package scanner

import (
	"strings"
	"unicode"
)

func isVersionSeparator(r rune) bool {
	return unicode.IsSpace(r) || r == '.' || r == '_' || r == '-'
}

func prefixBoundary(prefix []rune, labels [][]rune) int {
	if len(prefix) == 0 {
		return 0
	}
	atEnd := true
	for _, r := range labels {
		if len(r) > len(prefix) && !isVersionSeparator(r[len(prefix)]) {
			atEnd = false
			break
		}
	}
	if atEnd {
		return len(prefix)
	}
	for i := len(prefix) - 1; i >= 0; i-- {
		if isVersionSeparator(prefix[i]) {
			return i + 1
		}
	}
	return 0
}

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
	runes := make([][]rune, len(labels))
	for i, label := range labels {
		runes[i] = []rune(label)
	}
	prefix := runes[0]
	for _, r := range runes[1:] {
		n := 0
		for n < len(prefix) && n < len(r) && unicode.ToLower(prefix[n]) == unicode.ToLower(r[n]) {
			n++
		}
		prefix = prefix[:n]
	}
	boundary := prefixBoundary(prefix, runes)
	if boundary == 0 {
		return labels
	}
	for i, r := range runes {
		if suffix := strings.Trim(string(r[boundary:]), " ._-"); suffix != "" {
			labels[i] = suffix
		}
	}
	return labels
}
