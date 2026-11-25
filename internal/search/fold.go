package search

import (
	"strings"
	"unicode"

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

// Fold 把文字归一化成匹配用的形式：全角转半角、去变音符号、转小写，再去掉空白、标点与符号。
// 标题、原始标题、人名和查询都经过它，之后的比较只看剩下的字符。
func Fold(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	// 兼容分解一并完成全角转半角、连字拆开、带圈数字还原，并把变音符号拆成独立的组合符号。
	for _, r := range norm.NFKD.String(s) {
		if diacritic(r) {
			continue
		}
		r = unicode.ToLower(r)
		if plain, ok := plainLetters[r]; ok {
			b.WriteString(plain)
			continue
		}
		if unicode.IsSpace(r) || unicode.IsPunct(r) || unicode.IsSymbol(r) || unicode.IsControl(r) || unicode.Is(unicode.Cf, r) {
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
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
