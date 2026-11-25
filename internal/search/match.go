package search

import (
	"math/bits"
	"strings"
	"unicode/utf8"
)

// 评分档位，与 docs/05-api.md 第 6 节一致。
const (
	ScorePrefix   = 100 // 以查询开头
	ScoreContains = 80  // 包含查询
	ScoreOrdered  = 40  // 查询的字符按顺序出现
	ScoreNear     = 20  // 容错：有一段与查询只差一两处
)

// query 是归一化后的查询。
type query struct {
	text  string
	runes []rune
	sig   uint64
	// slack 是容错匹配允许的差错数；0 表示这个查询太短，不做容错匹配。
	slack int
}

func newQuery(text string) query {
	q := query{text: Fold(text)}
	q.runes = []rune(q.text)
	q.sig = signature(q.text)
	switch n := len(q.runes); {
	case n >= 6:
		q.slack = 2
	case n >= 3:
		q.slack = 1
	}
	return q
}

// exact 给出前三档的得分：前缀 100、包含 80、按顺序出现 40，都不符合时为 0。
func (q *query) exact(text string, sig uint64) int {
	// 三档都要求查询的每个字符出现在文字里。
	if q.sig&^sig != 0 || len(text) < len(q.text) {
		return 0
	}
	if strings.HasPrefix(text, q.text) {
		return ScorePrefix
	}
	if strings.Contains(text, q.text) {
		return ScoreContains
	}
	next := 0
	for _, r := range text {
		if r == q.runes[next] {
			if next++; next == len(q.runes) {
				return ScoreOrdered
			}
		}
	}
	return 0
}

// near 判断文字里是否有一段与查询相差不超过 slack 处：
// 写错一个字、多一个字、少一个字各算一处，相邻两个字写反也只算一处。
// work 是可复用的三行缓冲，长度至少为查询长度加一。
func (q *query) near(text string, sig uint64, work *[3][]int) bool {
	// 文字里没有的字符，每一种至少要算一处差错。
	if q.slack == 0 || bits.OnesCount64(q.sig&^sig) > q.slack {
		return false
	}
	n := len(q.runes)
	// 比查询短得多的文字不可能只差这么几处。
	if utf8.RuneCountInString(text) < n-q.slack {
		return false
	}
	before, prev, cur := work[0][:n+1], work[1][:n+1], work[2][:n+1]
	for i := range prev {
		prev[i] = i
	}
	var last rune
	count := 0
	for _, r := range text {
		count++
		// 这一段可以从文字的任何位置开始，所以每一列的第一格都是 0。
		cur[0] = 0
		for i := 1; i <= n; i++ {
			best := prev[i-1]
			if q.runes[i-1] != r {
				best++
			}
			best = min(best, prev[i]+1, cur[i-1]+1)
			if i > 1 && count > 1 && q.runes[i-1] == last && q.runes[i-2] == r {
				best = min(best, before[i-2]+1)
			}
			cur[i] = best
		}
		if cur[n] <= q.slack {
			return true
		}
		before, prev, cur = prev, cur, before
		last = r
	}
	return false
}
