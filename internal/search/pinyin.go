package search

import (
	_ "embed" // 拼音表
)

// 汉字的拼音，用来支持"打拼音或拼音首字母也能搜到中文片名"。
// 表由 tools/genpinyin 生成：每个字一个最常用的读音（不带声调，ü 写成 v），常见多音字另有其他读音。

//go:embed pinyin.dat
var pinyinData string

// pinyinOf 返回一个汉字最常用的读音，以及它是否还有别的读音（在 pinyinExtra 里）。不在表里的字符返回空。
func pinyinOf(r rune) (reading string, more bool) {
	if r < pinyinFirst || r > pinyinLast {
		return "", false
	}
	i := (r - pinyinFirst) * 2
	value := uint16(pinyinData[i]) | uint16(pinyinData[i+1])<<8
	return pinyinSyllables[value&0x7FFF], value&0x8000 != 0
}

// letterMask 把一个读音里出现过的字母压成 26 位。
func letterMask(reading string) uint32 {
	var mask uint32
	for i := 0; i < len(reading); i++ {
		mask |= 1 << (reading[i] - 'a')
	}
	return mask
}
