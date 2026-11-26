package search

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
)

// MaxQuery 是查询的长度上限（字符数）。
const MaxQuery = 64

// 分解之后也拆不开、需要单独改写的字母。
var plainLetters = map[rune]string{
	'ß': "ss", 'æ': "ae", 'œ': "oe", 'ø': "o", 'đ': "d", 'ð': "d", 'þ': "th", 'ł': "l", 'ı': "i", 'ħ': "h", 'ς': "σ",
}

// diacritic 判断一个组合符号是不是该去掉的变音符号。
// 只去掉拉丁、希腊、西里尔字母上的那几组，以及不可见的变体选择符；
// 假名的浊点、印度系文字的元音符号这类会改变读音的符号保留。
func diacritic(r rune) bool {
	switch {
	case r >= 0x0300 && r <= 0x036F, r >= 0x1AB0 && r <= 0x1AFF, r >= 0x1DC0 && r <= 0x1DFF, r >= 0x20D0 && r <= 0x20FF, r >= 0xFE20 && r <= 0xFE2F:
		return true
	case r >= 0xFE00 && r <= 0xFE0F, r >= 0xE0100 && r <= 0xE01EF:
		return true
	}
	return false
}

// wide 判断一个字符是不是汉字、假名这类"一个字就是一个词"的文字。
// 这类文字不靠空格分词，所以每个字都算一个词的开头。
func wide(r rune) bool {
	return r >= 0x2E80
}

// 字符的类别：字母与数字交界的地方也算一个词的开头（"Apollo13"里的"13"）。
const (
	classNone uint8 = iota
	classLetter
	classDigit
	classWide
)

func classOf(r rune) uint8 {
	switch {
	case wide(r):
		return classWide
	case r >= '0' && r <= '9', r >= 0x80 && unicode.IsDigit(r):
		return classDigit
	}
	return classLetter
}

// folder 逐个字符地做归一化，并记着"下一个留下来的字符是不是一个词的开头"。
type folder struct {
	prev    uint8
	started bool
	// joined 表示上一个留下来的字符与下一个之间没有被空白或标点隔开。
	joined  bool
	scratch [8]byte
}

// next 归一化原文里的一个字符，把留下来的字符追加到 out。
// start 说明追加的第一个字符是不是一个词的开头（同一个原文字符拆出来的后几个字符都不是）。
func (f *folder) next(r rune, out []rune) (result []rune, start bool) {
	before := len(out)
	switch {
	case r < 0x80:
		// 最常见的情况：不需要分解。
		if r >= 'A' && r <= 'Z' {
			r += 'a' - 'A'
		}
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			out = append(out, r)
		}
	case r >= pinyinFirst && r <= pinyinLast:
		out = append(out, r)
	default:
		// 兼容分解一并完成全角转半角、连字拆开、带圈数字还原，并把变音符号拆成独立的组合符号。
		n := utf8.EncodeRune(f.scratch[:4], r)
		var room [24]byte
		for _, c := range string(norm.NFKD.Append(room[:0], f.scratch[:n]...)) {
			if diacritic(c) {
				continue
			}
			c = unicode.ToLower(c)
			if plain, ok := plainLetters[c]; ok {
				out = append(out, []rune(plain)...)
				continue
			}
			if unicode.IsSpace(c) || unicode.IsPunct(c) || unicode.IsSymbol(c) || unicode.IsControl(c) || unicode.Is(unicode.Cf, c) {
				continue
			}
			out = append(out, c)
		}
	}
	if len(out) == before {
		// 这个字符没有留下来。空白、标点、符号把前后隔成两个词；
		// 撇号（"Don't"）、变音符号与不可见的控制符不算。
		if r != '\'' && r != '’' && r != 'ʼ' && !diacritic(r) && !unicode.Is(unicode.Cf, r) {
			f.joined = false
		}
		return out, false
	}
	class := classOf(out[before])
	start = !f.started || !f.joined || class != f.prev || class == classWide
	f.started, f.joined = true, true
	f.prev = classOf(out[len(out)-1])
	return out, start
}

// fold 归一化一段文字，同时给出哪些字符是词的开头：starts 的第 i 位对应第 i 个字符，只记前 64 个。
func fold(s string) (text string, starts uint64) {
	var f folder
	var b strings.Builder
	b.Grow(len(s))
	var room [8]rune
	n := 0
	for _, r := range s {
		out, start := f.next(r, room[:0])
		for i, c := range out {
			if i == 0 && start && n < 64 {
				starts |= 1 << n
			}
			b.WriteRune(c)
			n++
		}
	}
	return b.String(), starts
}

// Fold 把文字归一化成匹配用的形式：全角转半角、去变音符号、转小写，再去掉空白、标点与符号。
// 标题、原始标题、人名和查询都经过它，之后的比较只看剩下的字符。
func Fold(s string) string {
	text, _ := fold(s)
	return text
}

// signature 把文字里出现过的字符压成 64 位：查询里有而它没有的位，说明至少缺一个字符。
// 不同字符可能落在同一位上，所以它只用来提前排除，不用来确认。
func signature(folded string) uint64 {
	var sig uint64
	for _, r := range folded {
		sig |= 1 << ((uint32(r) * 2654435761) >> 26)
	}
	return sig
}

// field 是一段可以被搜到的文字（标题、原始标题或人名）归一化之后的样子。
type field struct {
	text   string
	sig    uint64
	starts uint64
	// letters 的低 26 位是这段文字能"拼"出的字母：它自己的拉丁字母，加上每个汉字各个读音里的字母。
	// 最高位表示里面有汉字。
	letters uint32
}

const hasHan = 1 << 31

func newField(s string) field {
	text, starts := fold(s)
	return makeField(text, starts)
}

func makeField(text string, starts uint64) field {
	f := field{text: text, starts: starts, sig: signature(text)}
	for _, r := range text {
		if r >= 'a' && r <= 'z' {
			f.letters |= 1 << (r - 'a')
			continue
		}
		reading, more := pinyinOf(r)
		if reading == "" {
			continue
		}
		f.letters |= hasHan | letterMask(reading)
		if more {
			for _, other := range pinyinExtra[r] {
				f.letters |= letterMask(other)
			}
		}
	}
	return f
}

// startsAt 判断第 n 个字符是不是一个词的开头。r 是那个字符。
func (f *field) startsAt(n int, r rune) bool {
	return wide(r) || (n < 64 && f.starts>>n&1 == 1)
}
