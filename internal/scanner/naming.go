package scanner

import (
	"fmt"
	"net/url"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

var videoExtensions = wordSet("mkv mp4 m4v mov avi wmv asf flv f4v webm ts m2ts mts mpg mpeg vob 3gp ogv rm rmvb divx strm")
var subtitleExtensions = wordSet("srt ass ssa vtt")
var imageExtensions = wordSet("jpg jpeg png webp")
var temporaryExtensions = wordSet("part tmp !qb crdownload download aria2")
var sampleRE = regexp.MustCompile(`(?i)(^|[^a-z0-9])sample([^a-z0-9]|$)`)
var windowsAbsoluteRE = regexp.MustCompile(`^[A-Za-z]:[\\/]`)
var digitsRE = regexp.MustCompile(`[0-9]+`)
var ignoredDirectories = wordSet("@eadir #recycle $recycle.bin lost+found extras extra featurettes interviews scenes shorts trailers samples sample other backdrops theme-music 花絮 特典 预告 预告片 bdmv video_ts")
var technical = regexp.MustCompile(`(?i)(2160p|1080p|1080i|720p|576p|480p|4k|uhd|8k|bluray|blu-ray|bdrip|brrip|bdremux|remux|web-dl|webdl|webrip|web|hdtv|dvdrip|dvd|hdrip|hdcam|cam|x264|x265|h264|h265|h\.264|h\.265|hevc|avc|av1|xvid|divx|10bit|hdr10\+|hdr10|hdr|dv|dovi|sdr|dts-hd|dts|truehd|atmos|ddp|dd5\.1|aac|ac3|eac3|flac|proper|repack|extended|unrated|directors cut|remastered|imax|3d)`)
var yearRE = regexp.MustCompile(`[0-9]{4}`)
var partRE = regexp.MustCompile(`(?i)[ ._\-](?:cd|disc|disk|part|pt)\s*([0-9]+)(?:$|[ ._\-\[])`)
var leadingBracket = regexp.MustCompile(`^\s*\[[^\]]*\]\s*`)
var trailingBracket = regexp.MustCompile(`\s*\[([^\]]*)\]\s*$`)
var versionHintEN = regexp.MustCompile(`(?i)(?:^|[^a-z0-9])(?:director'?s\s*cut|theatrical|uncut|uncensored|special\s*edition|collector'?s\s*edition|final\s*cut|ultimate\s*cut|open\s*matte|criterion|dolby[\s._-]*vision|fhd|sd|2k|1440p|4320p|60fps|120fps|raw)(?:$|[^a-z0-9])`)
var versionHintZH = regexp.MustCompile(`(?:未删减|无删减|导演剪辑|蓝光|原盘|杜比视界|高码|中字|双语|无水印|国语|粤语|\S版$)`)
var acronymRE = regexp.MustCompile(`(?:[A-Za-z]\.){2,}`)
var decimalRE = regexp.MustCompile(`[0-9]+\.[0-9]+`)
var bracketGroupRE = regexp.MustCompile(`\[([^\]]+)\]`)
var animeDashEpisodeRE = regexp.MustCompile(` - ([0-9]{1,3})(?:\s+\[|$)`)

var chineseDigits = map[rune]int{
	'一': 1, '二': 2, '两': 2, '三': 3, '四': 4, '五': 5, '六': 6, '七': 7, '八': 8, '九': 9,
}

func wordSet(s string) map[string]bool {
	m := map[string]bool{}
	for _, w := range strings.Fields(s) {
		m[w] = true
	}
	return m
}
func ext(path string) string { return strings.ToLower(strings.TrimPrefix(filepath.Ext(path), ".")) }
func stem(path string) string {
	name := filepath.Base(path)
	e := ext(name)
	if videoExtensions[e] || subtitleExtensions[e] || imageExtensions[e] || e == "nfo" {
		return strings.TrimSuffix(name, filepath.Ext(name))
	}
	return name
}

// IsVideo includes STRM because its name follows the same recognition rules.
func IsVideo(path string) bool { return videoExtensions[ext(path)] }

// IsSubtitle identifies supported external text subtitles.
func IsSubtitle(path string) bool { return subtitleExtensions[ext(path)] }

// IsImage identifies supported local image candidates.
func IsImage(path string) bool { return imageExtensions[ext(path)] }

// IgnoreDirectory skips hidden, system, optical-disc and bonus directories.
func IgnoreDirectory(name string) bool {
	n := strings.ToLower(name)
	return strings.HasPrefix(n, ".") || ignoredDirectories[n] || n == "system volume information" || n == "behind the scenes" || n == "deleted scenes"
}

// IgnoreFile suppresses unfinished, empty or bonus video entries.
func IgnoreFile(name string, size int64) bool {
	if strings.HasPrefix(name, ".") {
		return true
	}
	if temporaryExtensions[ext(name)] {
		return true
	}
	if !IsVideo(name) {
		return false
	}
	if size == 0 && ext(name) != "strm" {
		return true
	}
	n := strings.ToLower(stem(name))
	for _, suffix := range []string{"-trailer", ".trailer", "_trailer", "-sample", ".sample", "-behindthescenes", "-deleted", "-featurette", "-interview", "-scene", "-short", "-other"} {
		if strings.HasSuffix(n, suffix) {
			return true
		}
	}
	return size < 300*1024*1024 && sampleRE.MatchString(n)
}

// Name is the common filename/folder parser output.
type Name struct {
	Title        string
	Year         int
	VersionLabel string
	PartNumber   int
}

func independent(s string, start, end int) bool {
	if start > 0 {
		r, _ := utf8.DecodeLastRuneInString(s[:start])
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			return false
		}
	}
	if end < len(s) {
		r, _ := utf8.DecodeRuneInString(s[end:])
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			return false
		}
	}
	return true
}
func stripTech(s string) string {
	for _, m := range technical.FindAllStringIndex(s, -1) {
		if independent(s, m[0], m[1]) {
			return s[:m[0]]
		}
	}
	return s
}
func trimGroups(s string) string {
	for leadingBracket.MatchString(s) {
		s = leadingBracket.ReplaceAllString(s, "")
	}
	for trailingBracket.MatchString(s) {
		s = trailingBracket.ReplaceAllString(s, "")
	}
	return s
}
func readable(s string) string {
	spans := append(acronymRE.FindAllStringIndex(s, -1), decimalRE.FindAllStringIndex(s, -1)...)
	var b strings.Builder
	for i, r := range s {
		protected := false
		for _, p := range spans {
			if i >= p[0] && i < p[1] {
				protected = true
				break
			}
		}
		if r == '_' || (r == '.' && !protected) {
			r = ' '
		}
		b.WriteRune(r)
	}
	return strings.Trim(strings.Join(strings.Fields(b.String()), " "), " -[]")
}
func titleText(s string) string { return readable(trimGroups(stripTech(strings.TrimSpace(s)))) }

func unwrapVersionBrackets(s string) (string, bool) {
	rest := strings.TrimSpace(s)
	if !strings.HasPrefix(rest, "[") || !strings.HasSuffix(rest, "]") {
		return s, false
	}
	var parts []string
	for rest != "" {
		if !strings.HasPrefix(rest, "[") {
			return s, false
		}
		end := strings.IndexByte(rest, ']')
		if end <= 0 {
			return s, false
		}
		if inner := strings.TrimSpace(rest[1:end]); inner != "" {
			parts = append(parts, inner)
		}
		rest = strings.TrimSpace(rest[end+1:])
	}
	if len(parts) == 0 {
		return "", false
	}
	return strings.Join(parts, " "), true
}

func isExplicitDashVersion(tail string) (string, bool) {
	tail = strings.TrimSpace(tail)
	if tail == "" {
		return "", false
	}
	if unwrapped, ok := unwrapVersionBrackets(tail); ok {
		return unwrapped, true
	}
	core := strings.TrimSpace(trimGroups(tail))
	if core == "" {
		return "", false
	}
	if stripTech(core) != core || versionHintEN.MatchString(core) || versionHintZH.MatchString(core) {
		return tail, true
	}
	return "", false
}

func parseExplicitLabel(raw string) string {
	raw = strings.TrimSpace(raw)
	if unwrapped, ok := unwrapVersionBrackets(raw); ok {
		return unwrapped
	}
	return raw
}

// CleanName extracts a title, plausible year, explicit version and split part.
func CleanName(input string) Name {
	original := stem(input)
	s := original
	n := Name{}
	if m := partRE.FindStringSubmatchIndex(s); m != nil {
		n.PartNumber, _ = strconv.Atoi(s[m[2]:m[3]])
		s = s[:m[0]]
	}
	var chosen []int
	chosenBracket := false
	for _, m := range yearRE.FindAllStringIndex(s, -1) {
		y, _ := strconv.Atoi(s[m[0]:m[1]])
		if y < 1900 || y > time.Now().Year()+1 || m[0] == 0 || !independent(s, m[0], m[1]) {
			continue
		}
		before := s[m[0]-1]
		after := byte(0)
		if m[1] < len(s) {
			after = s[m[1]]
		}
		bracket := (before == '(' && after == ')') || (before == '[' && after == ']')
		separated := (before == '.' || before == ' ') && (after == '.' || after == ' ' || after == 0)
		if !bracket && !separated {
			continue
		}
		if chosen == nil || bracket || !chosenBracket {
			chosen = m
			chosenBracket = bracket
		}
	}
	if chosen != nil {
		n.Year, _ = strconv.Atoi(s[chosen[0]:chosen[1]])
		cut := chosen[0]
		if chosenBracket {
			cut--
		}
		after := chosen[1]
		if chosenBracket {
			after++
		}
		tail := strings.TrimSpace(s[after:])
		if strings.HasPrefix(tail, "- ") {
			n.VersionLabel = parseExplicitLabel(strings.TrimPrefix(tail, "- "))
		} else if m := trailingBracket.FindStringSubmatch(tail); m != nil {
			n.VersionLabel = strings.TrimSpace(m[1])
		}
		s = s[:cut]
	} else {
		if pos := strings.LastIndex(s, " - "); pos > 0 {
			if label, ok := isExplicitDashVersion(s[pos+3:]); ok {
				n.VersionLabel = label
				s = s[:pos]
			}
		}
		if n.VersionLabel == "" {
			if m := trailingBracket.FindStringSubmatch(s); m != nil && strings.TrimSpace(stripTech(m[1])) != "" && strings.TrimSpace(s[:len(s)-len(m[0])]) != "" {
				n.VersionLabel = strings.TrimSpace(m[1])
				s = strings.TrimSuffix(s, m[0])
			}
		}
		s = stripTech(s)
	}
	n.Title = readable(trimGroups(s))
	if n.Title == "" {
		n.Title = original
	}
	return n
}

// NormalizeTitle makes movie grouping independent of punctuation and full width.
func NormalizeTitle(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		if r >= 0xff01 && r <= 0xff5e {
			r -= 0xfee0
		}
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func chineseNumber(s string) int {
	s = strings.ReplaceAll(s, " ", "")
	if s == "" {
		return -1
	}
	if n, err := strconv.Atoi(s); err == nil {
		return n
	}
	if s == "零" || s == "〇" {
		return 0
	}
	total, lastUnit, pending := 0, 1000, -1
	sawZero := false
	for _, r := range s {
		switch r {
		case '零', '〇':
			if total == 0 || lastUnit != 100 || pending >= 0 || sawZero {
				return -1
			}
			sawZero = true
		case '百', '十':
			unit := 10
			if r == '百' {
				unit = 100
			}
			if unit >= lastUnit || sawZero {
				return -1
			}
			if pending < 0 {
				if unit != 10 {
					return -1
				}
				pending = 1
			}
			total += pending * unit
			lastUnit, pending = unit, -1
		default:
			d, ok := chineseDigits[r]
			if !ok || pending >= 0 {
				return -1
			}
			pending = d
		}
	}
	if sawZero && pending < 0 {
		return -1
	}
	if pending >= 0 {
		if lastUnit == 100 && !sawZero {
			total += pending * 10
		} else {
			total += pending
		}
	}
	return total
}

const chineseNumPattern = `[0-9零〇一二两三四五六七八九十百 ]+`

var seasonRE = regexp.MustCompile(`(?i)(?:season\s*|series\s*|\bs)([0-9]{1,3})\s*$`)
var seasonChineseRE = regexp.MustCompile(`第\s*(` + chineseNumPattern + `)\s*季\s*$`)

// ParseSeason returns -1 when a folder has no recognized season suffix.
func ParseSeason(name string) int {
	n := strings.ToLower(strings.TrimSpace(name))
	for _, s := range []string{"specials", "special", "sp", "特别篇", "特別篇", "番外"} {
		if n == s {
			return 0
		}
	}
	if m := seasonRE.FindStringSubmatch(n); m != nil {
		i, _ := strconv.Atoi(m[1])
		return i
	}
	if m := seasonChineseRE.FindStringSubmatch(n); m != nil {
		return chineseNumber(m[1])
	}
	return -1
}

// Episode is a parsed season/episode range; unknown numbers are -1 and 0.
type Episode struct {
	Season    int
	Number    int
	End       int
	Title     string
	ShowTitle string
}

var episodeREs = []*regexp.Regexp{
	regexp.MustCompile(`(?i)s([0-9]{1,3})e([0-9]{1,3})((?:-?e?[0-9]{1,3})*)`),
	regexp.MustCompile(`(?i)([0-9]{1,3})x([0-9]{1,3})(?:-([0-9]{1,3}))?`),
	regexp.MustCompile(`第\s*(` + chineseNumPattern + `)\s*季\s*第\s*(` + chineseNumPattern + `)\s*[集话回]`),
	regexp.MustCompile(`第\s*(` + chineseNumPattern + `)\s*[集话回]`),
	regexp.MustCompile(`(?i)(?:episode\s*|ep\.?\s*|\be)([0-9]{1,3})`),
	regexp.MustCompile(`\[([0-9]{1,3})\]`),
	regexp.MustCompile(`^([0-9]{1,3})(?:\s*-\s*|\.\s*|\s+|$)`),
	regexp.MustCompile(` - ([0-9]{1,3})(?:\s*-\s*|\s+|$)`),
}

func isIgnoredEpisodeNumber(n int) bool {
	return n == 720 || n == 480 || n == 264 || n == 265
}

// ParseEpisode applies the documented patterns in priority order.
func ParseEpisode(input string) Episode {
	s := stem(input)
	e := Episode{Season: -1}
	for idx, re := range episodeREs {
		matches := re.FindAllStringSubmatchIndex(s, -1)
		for _, m := range matches {
			number := 0
			season := -1
			end := 0
			switch idx {
			case 0, 1, 2:
				season = chineseNumber(s[m[2]:m[3]])
				number = chineseNumber(s[m[4]:m[5]])
				if idx == 0 && len(m) > 7 && m[6] >= 0 {
					for _, n := range digitsRE.FindAllString(s[m[6]:m[7]], -1) {
						end, _ = strconv.Atoi(n)
					}
				}
				if idx == 1 && len(m) > 7 && m[6] >= 0 {
					end, _ = strconv.Atoi(s[m[6]:m[7]])
				}
			default:
				number = chineseNumber(s[m[2]:m[3]])
			}
			if number <= 0 {
				continue
			}
			if idx >= 5 && isIgnoredEpisodeNumber(number) {
				continue
			}
			e.Season = season
			e.Number = number
			if end > number {
				e.End = end
			}
			before := s[:m[0]]
			after := s[m[1]:]
			e.ShowTitle = titleText(before)
			if idx == 5 {
				groups := bracketGroupRE.FindAllStringSubmatch(before, -1)
				if len(groups) > 1 {
					e.ShowTitle = groups[len(groups)-1][1]
				}
			}
			e.Title = titleText(strings.TrimLeft(after, " ._-"))
			return e
		}
	}
	// Animation releases often have a numeric dash before technical brackets.
	if m := animeDashEpisodeRE.FindStringSubmatchIndex(s); m != nil {
		n, _ := strconv.Atoi(s[m[2]:m[3]])
		if n > 0 && !isIgnoredEpisodeNumber(n) {
			e.Number = n
			e.ShowTitle = titleText(s[:m[0]])
		}
	}
	return e
}

func isAbsolutePath(path string) bool {
	return filepath.IsAbs(path) || strings.HasPrefix(path, "/") || windowsAbsoluteRE.MatchString(path) || strings.HasPrefix(path, `\\`)
}

func fileURLPath(u *url.URL) string {
	p := u.Path
	if u.Host != "" && u.Host != "localhost" {
		p = "//" + u.Host + p
	}
	if len(p) > 3 && p[0] == '/' && p[2] == ':' {
		p = p[1:]
	}
	return p
}

// ParseSTRM extracts the first effective UTF-8 line without contacting its target.
func ParseSTRM(data []byte) (string, string, error) {
	if len(data) > 16384 || !utf8.Valid(data) {
		return "", "", fmt.Errorf("invalid STRM text")
	}
	text := strings.TrimPrefix(string(data), "\ufeff")
	for _, line := range strings.Split(text, "\n") {
		target := strings.TrimSpace(line)
		if target == "" || strings.HasPrefix(target, "#") {
			continue
		}
		if isAbsolutePath(target) {
			return target, "local", nil
		}
		u, err := url.Parse(target)
		if err != nil {
			return "", "", fmt.Errorf("parse STRM target: %w", err)
		}
		switch strings.ToLower(u.Scheme) {
		case "file":
			p := fileURLPath(u)
			if p == "" {
				return "", "", fmt.Errorf("empty file target")
			}
			return p, "local", nil
		case "http", "https":
			if u.Host == "" {
				return "", "", fmt.Errorf("missing remote host")
			}
			kind := "http"
			if strings.HasSuffix(strings.ToLower(u.Path), ".m3u8") {
				kind = "hls"
			}
			return target, kind, nil
		case "rtmp", "rtmps", "rtsp", "rtsps", "rtp", "udp", "mms", "mmsh", "mmst":
			return target, "live", nil
		default:
			return target, "", nil
		}
	}
	return "", "", fmt.Errorf("empty STRM")
}
