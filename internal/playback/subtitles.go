package playback

import (
	"bytes"
	"html"
	"io"
	"net/http"
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	"golang.org/x/text/encoding/charmap"
	"golang.org/x/text/encoding/simplifiedchinese"
	"golang.org/x/text/encoding/traditionalchinese"
	"golang.org/x/text/encoding/unicode"

	"github.com/mmyysnd/CineSail/internal/library"
	"github.com/mmyysnd/CineSail/internal/plugin"
)

// maxSubtitleBytes 是一个外挂字幕文件的大小上限；超过的不转换。
const maxSubtitleBytes = plugin.MaxSubtitleBytes

// subtitleVersion 给字幕地址带上一个随文件变化的版本号，字幕文件被替换后浏览器会重新取。
func subtitleVersion(sub library.PlaySubtitle) string {
	stat, err := os.Stat(sub.Path)
	if err != nil {
		return "0"
	}
	return strconv.FormatInt(stat.ModTime().UnixNano(), 36) + "-" + strconv.FormatInt(stat.Size(), 36)
}

// ServeSubtitle 把会话里的一条外挂文本字幕即时转成 WebVTT。只读取媒体文件夹，不在那里写任何东西。
// name 形如 "x:12.vtt"；不属于这个会话的字幕与不存在的一样是 404。
func (s *Service) ServeSubtitle(w http.ResponseWriter, r *http.Request, owner Owner, id, name string) error {
	src, err := s.touch(owner, id)
	if err != nil {
		return err
	}
	ref, ok := strings.CutSuffix(name, ".vtt")
	if !ok {
		return playError(404, "not_found", "subtitle not found")
	}
	var body []byte
	ctx, cancel := src.requestContext(r.Context())
	defer cancel()
	if sub, found := src.subtitles[ref]; found {
		body, err = s.externalSubtitle(src, sub)
	} else if track, found := src.embedded[ref]; found && !src.remote {
		body, err = s.embeddedSubtitle(ctx, src, track.Index)
	} else {
		return playError(404, "not_found", "subtitle not found")
	}
	if err != nil {
		return err
	}
	w.Header().Set("Content-Type", "text/vtt; charset=utf-8")
	w.Header().Set("Cache-Control", "private, no-cache")
	if r.Method != http.MethodHead {
		_, _ = w.Write(body)
	}
	return nil
}

func (s *Service) externalSubtitle(src source, sub library.PlaySubtitle) ([]byte, error) {
	name := "external-" + cacheHash(src.cacheKey+":"+sub.Path+":"+subtitleVersion(sub)) + ".vtt"
	if body, ok := s.readSubCache(name); ok {
		return body, nil
	}
	file, err := os.Open(sub.Path)
	if err != nil {
		return nil, playError(404, "not_found", "subtitle not found")
	}
	defer file.Close()
	raw, err := io.ReadAll(io.LimitReader(file, maxSubtitleBytes+1))
	if err != nil || len(raw) > maxSubtitleBytes {
		return nil, playError(404, "not_found", "subtitle not available")
	}
	body := ToWebVTT(raw, sub.Format)
	s.cacheExternal(name, body)
	return body, nil
}

// DecodeText 识别字幕文件的文字编码并转成 UTF-8。
// 顺序：BOM → 合法的 UTF-8 → GB18030 → Big5 → Windows-1252（docs/07-playback.md 第 7 节）。
func DecodeText(raw []byte) string {
	switch {
	case bytes.HasPrefix(raw, []byte{0xEF, 0xBB, 0xBF}):
		return strings.ToValidUTF8(string(raw[3:]), "�")
	case bytes.HasPrefix(raw, []byte{0xFF, 0xFE}), bytes.HasPrefix(raw, []byte{0xFE, 0xFF}):
		if text, err := unicode.UTF16(unicode.LittleEndian, unicode.UseBOM).NewDecoder().Bytes(raw); err == nil {
			return string(text)
		}
	}
	if utf8.Valid(raw) {
		return string(raw)
	}
	clean := func(text []byte, err error) (string, bool) {
		return string(text), err == nil && !bytes.ContainsRune(text, utf8.RuneError)
	}
	gb, gbOK := clean(simplifiedchinese.GB18030.NewDecoder().Bytes(raw))
	big5, big5OK := clean(traditionalchinese.Big5.NewDecoder().Bytes(raw))
	switch {
	case gbOK && !(big5OK && looksLikeBig5(raw)):
		return gb
	case big5OK:
		return big5
	}
	text, _ := charmap.Windows1252.NewDecoder().Bytes(raw)
	return string(text)
}

// looksLikeBig5 分辨"两种读法都读得通"的文件。Big5 的常用字集中在首字节 0xA6–0xAF，
// 而这一段在 GB18030 里是希腊字母、俄文字母、制表符与极少用的字——简体或繁体的 GBK 字幕里几乎不会出现。
func looksLikeBig5(raw []byte) bool {
	pairs, suspicious := 0, 0
	for i := 0; i < len(raw); i++ {
		if raw[i] < 0x81 || i+1 >= len(raw) {
			continue
		}
		pairs++
		if raw[i] >= 0xA6 && raw[i] <= 0xAF {
			suspicious++
		}
		i++
	}
	return pairs > 0 && suspicious*10 > pairs
}

type cue struct {
	start, end int64
	text       string
}

var (
	markupTags   = regexp.MustCompile(`</?[A-Za-z][^<>]*>`)
	overrideTags = regexp.MustCompile(`\{[^{}]*\}`)
	drawingMode  = regexp.MustCompile(`\\p(\d+)`)
)

// ToWebVTT 把 SRT、ASS、SSA 或 WebVTT 字幕转成浏览器能直接用的 WebVTT：统一编码，只留文字与时间。
func ToWebVTT(raw []byte, format string) []byte {
	text := DecodeText(raw)
	text = strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", "\n"), "\r", "\n")
	var cues []cue
	switch strings.ToLower(format) {
	case "ass", "ssa":
		cues = parseASS(text)
	default:
		if strings.Contains(text, "[Events]") && strings.Contains(text, "Dialogue:") {
			cues = parseASS(text)
		} else {
			cues = parseBlocks(text)
		}
	}
	sort.SliceStable(cues, func(a, b int) bool { return cues[a].start < cues[b].start })
	var out strings.Builder
	out.WriteString("WEBVTT\n\n")
	for _, c := range cues {
		out.WriteString(stamp(c.start) + " --> " + stamp(c.end) + "\n" + c.text + "\n\n")
	}
	return []byte(out.String())
}

// parseBlocks 读 SRT 与 WebVTT：两者都是"时间行 + 若干行文字"的段落，以空行分隔。
func parseBlocks(text string) []cue {
	var cues []cue
	lines := strings.Split(text, "\n")
	for i := 0; i < len(lines); i++ {
		if !strings.Contains(lines[i], "-->") {
			continue
		}
		start, end, ok := timing(lines[i])
		var body []string
		for i+1 < len(lines) && strings.TrimSpace(lines[i+1]) != "" && !strings.Contains(lines[i+1], "-->") {
			i++
			body = append(body, lines[i])
		}
		// 没有空行分隔的 SRT：下一段的序号行不属于这一段。
		if i+1 < len(lines) && strings.Contains(lines[i+1], "-->") && len(body) > 0 {
			if _, err := strconv.Atoi(strings.TrimSpace(body[len(body)-1])); err == nil {
				body = body[:len(body)-1]
			}
		}
		if c, keep := newCue(start, end, strings.Join(body, "\n")); ok && keep {
			cues = append(cues, c)
		}
	}
	return cues
}

// parseASS 读 ASS / SSA 的对白：只取时间与文字，样式、定位、特效与绘图指令都不要。
func parseASS(text string) []cue {
	var cues []cue
	fields := []string{"layer", "start", "end", "style", "name", "marginl", "marginr", "marginv", "effect", "text"}
	events := false
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		switch {
		case strings.HasPrefix(line, "["):
			events = strings.EqualFold(line, "[Events]")
			continue
		case !events:
			continue
		}
		if rest, ok := cutPrefixFold(line, "Format:"); ok {
			fields = fields[:0]
			for _, name := range strings.Split(rest, ",") {
				fields = append(fields, strings.ToLower(strings.TrimSpace(name)))
			}
			continue
		}
		rest, ok := cutPrefixFold(line, "Dialogue:")
		if !ok || len(fields) == 0 {
			continue
		}
		parts := strings.SplitN(rest, ",", len(fields))
		if len(parts) < len(fields) {
			continue
		}
		var start, end int64
		var body string
		valid := true
		for i, name := range fields {
			var fine bool
			switch name {
			case "start":
				start, fine = clock(parts[i])
				valid = valid && fine
			case "end":
				end, fine = clock(parts[i])
				valid = valid && fine
			case "text":
				body = parts[i]
			}
		}
		if !valid {
			continue
		}
		body = plainASS(body)
		body = strings.NewReplacer(`\N`, "\n", `\n`, "\n", `\h`, " ").Replace(body)
		if c, keep := newCue(start, end, body); keep {
			cues = append(cues, c)
		}
	}
	return cues
}

func plainASS(body string) string {
	var plain strings.Builder
	start, drawing := 0, false
	for _, tag := range overrideTags.FindAllStringIndex(body, -1) {
		if !drawing {
			plain.WriteString(body[start:tag[0]])
		}
		for _, mode := range drawingMode.FindAllStringSubmatch(body[tag[0]:tag[1]], -1) {
			drawing = strings.Trim(mode[1], "0") != ""
		}
		start = tag[1]
	}
	if !drawing {
		plain.WriteString(body[start:])
	}
	return plain.String()
}

func cutPrefixFold(line, prefix string) (string, bool) {
	if len(line) >= len(prefix) && strings.EqualFold(line[:len(prefix)], prefix) {
		return line[len(prefix):], true
	}
	return "", false
}

// newCue 清理一段字幕的文字：去掉标签，转义 WebVTT 里有特殊含义的符号，去掉空行。
func newCue(start, end int64, text string) (cue, bool) {
	text = overrideTags.ReplaceAllString(text, "")
	text = markupTags.ReplaceAllString(text, "")
	text = html.UnescapeString(text)
	text = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;").Replace(text)
	var lines []string
	for _, line := range strings.Split(text, "\n") {
		if line = strings.TrimSpace(line); line != "" {
			lines = append(lines, line)
		}
	}
	if len(lines) == 0 || end <= start || start < 0 {
		return cue{}, false
	}
	return cue{start: start, end: end, text: strings.Join(lines, "\n")}, true
}

// timing 读一行 "00:01:02,345 --> 00:01:04,000"（后面可以跟着 WebVTT 的位置设置）。
func timing(line string) (start, end int64, ok bool) {
	left, right, found := strings.Cut(line, "-->")
	if !found {
		return 0, 0, false
	}
	start, ok = clock(left)
	if !ok {
		return 0, 0, false
	}
	if fields := strings.Fields(right); len(fields) > 0 {
		end, ok = clock(fields[0])
	} else {
		ok = false
	}
	return start, end, ok
}

// clock 读一个时间：时可以省略，秒的小数用逗号或句点，位数不限（ASS 是百分之一秒）。
func clock(text string) (int64, bool) {
	text = strings.TrimSpace(text)
	whole, fraction, _ := strings.Cut(strings.ReplaceAll(text, ",", "."), ".")
	parts := strings.Split(whole, ":")
	if len(parts) < 2 || len(parts) > 3 {
		return 0, false
	}
	total := int64(0)
	for _, part := range parts {
		value, err := strconv.ParseInt(strings.TrimSpace(part), 10, 64)
		if err != nil || value < 0 {
			return 0, false
		}
		total = total*60 + value
	}
	ms := int64(0)
	if fraction != "" {
		digits := (fraction + "000")[:3]
		value, err := strconv.ParseInt(digits, 10, 64)
		if err != nil || value < 0 {
			return 0, false
		}
		ms = value
	}
	return total*1000 + ms, true
}

func stamp(ms int64) string {
	pad := func(value int64, width int) string {
		text := strconv.FormatInt(value, 10)
		for len(text) < width {
			text = "0" + text
		}
		return text
	}
	return pad(ms/3600000, 2) + ":" + pad(ms/60000%60, 2) + ":" + pad(ms/1000%60, 2) + "." + pad(ms%1000, 3)
}
