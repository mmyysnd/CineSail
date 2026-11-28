package playback

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/text/encoding"
	"golang.org/x/text/encoding/charmap"
	"golang.org/x/text/encoding/simplifiedchinese"
	"golang.org/x/text/encoding/traditionalchinese"
	"golang.org/x/text/encoding/unicode"

	"github.com/mmyysnd/CineSail/internal/library"
)

func TestExternalSubtitleSizeBoundary(t *testing.T) {
	track := library.PlaySubtitle{Path: filepath.Join(t.TempDir(), "film.srt"), Format: "srt"}
	data := bytes.Repeat([]byte(" "), (10<<20)+1)
	copy(data, "1\n00:00:00,000 --> 00:00:01,000\nWelcome\n\n")
	service := &Service{}
	for _, size := range []int{10 << 20, (10 << 20) + 1} {
		if err := os.WriteFile(track.Path, data[:size], 0600); err != nil {
			t.Fatal(err)
		}
		body, err := service.externalSubtitle(source{}, track)
		if size == 10<<20 && (err != nil || !bytes.Contains(body, []byte("Welcome"))) {
			t.Fatalf("valid subtitle at the limit rejected: %v", err)
		}
		if size > 10<<20 && (err == nil || len(body) != 0) {
			t.Fatal("oversized subtitle converted")
		}
	}
}

// TestDecodeText 固定字幕编码的识别顺序：BOM → UTF-8 → GB18030 → Big5 → Windows-1252。
func TestDecodeText(t *testing.T) {
	encode := func(enc encoding.Encoding, text string) []byte {
		t.Helper()
		out, err := enc.NewEncoder().Bytes([]byte(text))
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	simplified := "你好，世界。这是一条用来测试编码识别的简体中文字幕，我们在这里看电影。"
	traditional := "你好，世界。這是一條用來測試編碼識別的繁體中文字幕，我們在這裡看電影。"
	western := "Voilà, un café très serré — s'il vous plaît."
	tests := []struct {
		name string
		raw  []byte
		want string
	}{
		{"UTF-8", []byte(simplified), simplified},
		{"UTF-8 带 BOM", append([]byte{0xEF, 0xBB, 0xBF}, simplified...), simplified},
		{"UTF-16 LE 带 BOM", encode(unicode.UTF16(unicode.LittleEndian, unicode.UseBOM), simplified), simplified},
		{"UTF-16 BE 带 BOM", encode(unicode.UTF16(unicode.BigEndian, unicode.UseBOM), simplified), simplified},
		{"GBK", encode(simplifiedchinese.GBK, simplified), simplified},
		{"GB18030", encode(simplifiedchinese.GB18030, simplified), simplified},
		{"GBK 里的繁体字", encode(simplifiedchinese.GBK, traditional), traditional},
		{"Big5", encode(traditionalchinese.Big5, traditional), traditional},
		{"Windows-1252", encode(charmap.Windows1252, western), western},
		{"纯英文", []byte("Hello there."), "Hello there."},
		{"空文件", nil, ""},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := DecodeText(test.raw); got != test.want {
				t.Errorf("DecodeText = %q, want %q", got, test.want)
			}
		})
	}
}

func TestToWebVTT(t *testing.T) {
	tests := []struct {
		name, format, in, want string
	}{
		{
			name: "SRT：去掉序号、标签与定位指令，转义特殊符号", format: "srt",
			in: "1\r\n00:00:01,000 --> 00:00:03,500\r\n<i>Hello</i> {\\an8}<font color=\"#fff\">world</font>\r\nTom & Jerry <3\r\n\r\n" +
				"2\r\n00:01:02,5 --> 01:01:04,000 X1:10\r\n第二句\r\n\r\n3\r\n00:00:09,000 --> 00:00:08,000\r\n时间倒着的不要\r\n\r\n4\r\n00:02:00,000 --> 00:02:01,000\r\n   \r\n",
			want: "WEBVTT\n\n00:00:01.000 --> 00:00:03.500\nHello world\nTom &amp; Jerry &lt;3\n\n00:01:02.500 --> 01:01:04.000\n第二句\n\n",
		},
		{
			name: "SRT：段落之间没有空行", format: "srt",
			in:   "1\n00:00:01,000 --> 00:00:02,000\n甲\n2\n00:00:03,000 --> 00:00:04,000\n乙\n",
			want: "WEBVTT\n\n00:00:01.000 --> 00:00:02.000\n甲\n\n00:00:03.000 --> 00:00:04.000\n乙\n\n",
		},
		{
			name: "WebVTT：丢掉头部、说明与位置设置", format: "vtt",
			in:   "WEBVTT - title\n\nNOTE a comment\n\nSTYLE\n::cue { color: red }\n\ncue-1\n00:01.000 --> 00:02.000 line:0 position:50%\n<v Bob>Hi <b>there</b></v>\n",
			want: "WEBVTT\n\n00:00:01.000 --> 00:00:02.000\nHi there\n\n",
		},
		{
			name: "ASS：只留文字与时间，按时间排序，不要绘图指令", format: "ass",
			in: "[Script Info]\nTitle: x\n\n[V4+ Styles]\nFormat: Name, Fontname\nStyle: Default,Arial\n\n[Events]\n" +
				"Format: Layer, Start, End, Style, Name, MarginL, MarginR, MarginV, Effect, Text\n" +
				"Dialogue: 0,0:00:05.50,0:00:07.00,Default,,0,0,0,,{\\an8\\fs20}第二行，带逗号, 还有\\N换行\\h空格\n" +
				"Dialogue: 0,0:00:01.00,0:00:02.25,Default,,0,0,0,,{\\i1}First{\\i0} line\n" +
				"Dialogue: 0,0:00:03.00,0:00:04.00,Default,,0,0,0,,{\\p1}m 0 0 l 100 0 100 100{\\p0}\n" +
				"Comment: 0,0:00:03.00,0:00:04.00,Default,,0,0,0,,不显示的注释\n",
			want: "WEBVTT\n\n00:00:01.000 --> 00:00:02.250\nFirst line\n\n00:00:05.500 --> 00:00:07.000\n第二行，带逗号, 还有\n换行 空格\n\n",
		},
		{
			name: "SSA：字段顺序不同", format: "ssa",
			in:   "[Events]\nFormat: Marked, Start, End, Style, Name, MarginL, MarginR, MarginV, Effect, Text\nDialogue: Marked=0,0:00:01.00,0:00:02.00,Default,NTP,0000,0000,0000,,你好\n",
			want: "WEBVTT\n\n00:00:01.000 --> 00:00:02.000\n你好\n\n",
		},
		{name: "认不出的内容", format: "srt", in: "just some text\nwithout timing\n", want: "WEBVTT\n\n"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := string(ToWebVTT([]byte(test.in), test.format)); got != test.want {
				t.Errorf("ToWebVTT:\n%s\nwant:\n%s", strings.ReplaceAll(got, "\n", "⏎\n"), strings.ReplaceAll(test.want, "\n", "⏎\n"))
			}
		})
	}
}
