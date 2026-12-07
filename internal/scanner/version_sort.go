package scanner

import (
	"cmp"
	"path/filepath"
	"regexp"
	"slices"

	"golang.org/x/text/collate"
	"golang.org/x/text/language"
)

// VersionSortKey 是版本列表固定排序所需的字段，仅依据文件名、版本标签与分段号，
// 不依赖探测或播放后才得到的分辨率与码率。
type VersionSortKey struct {
	ID         int64
	Path       string
	Label      string
	PartNumber int
}

type qualityTier struct {
	re   *regexp.Regexp
	tier int
}

var (
	resolutionTiers = []qualityTier{
		{regexp.MustCompile(`(?i)(?:^|[^a-z0-9])(?:8k|4320p)(?:$|[^a-z0-9])`), 6},
		{regexp.MustCompile(`(?i)(?:^|[^a-z0-9])(?:4k|2160p|uhd)(?:$|[^a-z0-9])`), 5},
		{regexp.MustCompile(`(?i)(?:^|[^a-z0-9])(?:2k|1440p)(?:$|[^a-z0-9])`), 4},
		{regexp.MustCompile(`(?i)(?:^|[^a-z0-9])(?:1080[pi]|fhd)(?:$|[^a-z0-9])`), 3},
		{regexp.MustCompile(`(?i)(?:^|[^a-z0-9])(?:720[pi])(?:$|[^a-z0-9])`), 2},
		{regexp.MustCompile(`(?i)(?:^|[^a-z0-9])(?:576[pi]|540p|480[pi]|360p|sd)(?:$|[^a-z0-9])`), 1},
	}
	hdrTiers = []qualityTier{
		{regexp.MustCompile(`(?i)(?:^|[^a-z0-9])(?:dv|dovi|dolby[\s._-]*vision)(?:$|[^a-z0-9])|杜比视界`), 3},
		{regexp.MustCompile(`(?i)(?:^|[^a-z0-9])(?:hdr10\+|hdr10plus)(?:$|[^a-z0-9])`), 2},
		{regexp.MustCompile(`(?i)(?:^|[^a-z0-9])(?:hdr10|hdr|hlg)(?:$|[^a-z0-9])`), 1},
	}
)

func matchTier(s string, tiers []qualityTier) int {
	for _, entry := range tiers {
		if entry.re.MatchString(s) {
			return entry.tier
		}
	}
	return 0
}

func declaredQualityTiers(label, path string) (int, int) {
	res := matchTier(label, resolutionTiers)
	hdr := matchTier(label, hdrTiers)
	if res == 0 || hdr == 0 {
		base := stem(path)
		if res == 0 {
			res = matchTier(base, resolutionTiers)
		}
		if hdr == 0 {
			hdr = matchTier(base, hdrTiers)
		}
	}
	return res, hdr
}

// SortVersions 按固定规则原地稳定排序版本切片。
func SortVersions[T any](items []T, key func(T) VersionSortKey) {
	if len(items) < 2 {
		return
	}
	c := NewVersionComparator()
	slices.SortStableFunc(items, func(a, b T) int {
		return c.Compare(key(a), key(b))
	})
}

// VersionComparator 按固定规则比较同一条目的两个版本，不依赖探测结果。
// 内部复用非并发安全的 Collator，单次排序创建一个实例即可。
type VersionComparator struct {
	natural *collate.Collator
	exact   *collate.Collator
}

// NewVersionComparator 创建一个用于多语言自然排序的版本比较器。
func NewVersionComparator() *VersionComparator {
	return &VersionComparator{
		natural: collate.New(language.Und, collate.Numeric, collate.IgnoreCase),
		exact:   collate.New(language.Und, collate.Numeric),
	}
}

func comparePartNumbers(a, b int) int {
	if (a > 0) != (b > 0) {
		if a > 0 {
			return -1
		}
		return 1
	}
	return cmp.Compare(a, b)
}

// Compare 按「分段号升序 → 声明清晰度档位与 DV/HDR 降序 → 通用自然排序」比较两个版本。
func (c *VersionComparator) Compare(a, b VersionSortKey) int {
	if d := comparePartNumbers(a.PartNumber, b.PartNumber); d != 0 {
		return d
	}
	aRes, aHDR := declaredQualityTiers(a.Label, a.Path)
	bRes, bHDR := declaredQualityTiers(b.Label, b.Path)
	if aRes != bRes {
		return cmp.Compare(bRes, aRes)
	}
	if aHDR != bHDR {
		return cmp.Compare(bHDR, aHDR)
	}
	if d := c.compareText(a.Label, b.Label); d != 0 {
		return d
	}
	if d := c.compareText(filepath.Base(a.Path), filepath.Base(b.Path)); d != 0 {
		return d
	}
	if d := cmp.Compare(a.Path, b.Path); d != 0 {
		return d
	}
	return cmp.Compare(a.ID, b.ID)
}

func (c *VersionComparator) compareText(a, b string) int {
	if a == b {
		return 0
	}
	if d := c.natural.CompareString(a, b); d != 0 {
		return d
	}
	if d := c.exact.CompareString(a, b); d != 0 {
		return d
	}
	return cmp.Compare(a, b)
}
