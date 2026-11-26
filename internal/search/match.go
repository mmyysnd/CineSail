package search

import (
	"math/bits"
	"strings"
	"unicode/utf8"
)

// 评分档位，与 docs/05-api.md 第 6 节一致。分数只用来排先后，越高越靠前。
const (
	ScoreExact        = 100 // 与查询完全相同
	ScorePrefix       = 90  // 以查询开头
	ScorePinyinWhole  = 84  // 从头按拼音或拼音首字母对上，并且一直对到了末尾
	ScorePinyinPrefix = 80  // 从头按拼音或拼音首字母对上
	ScoreWord         = 70  // 查询出现在某个词的开头（汉字、假名每个字都算一个词）
	ScoreInside       = 60  // 查询出现在一个拉丁词或数字的中间（至少 3 个字符）
	ScorePinyinInside = 50  // 从中间某个字起按拼音或拼音首字母对上（至少 2 个字符）
	ScoreOrdered      = 40  // 查询的字符按顺序出现
	ScoreNear         = 20  // 容错：有一段与查询只差一两处
)

// demote 把一个得分换成"命中的是原始标题"时的得分：看得见的片名总是排在同一档的原名前面，
// 并且片名按拼音从头对上的，也排在原名的任何命中前面。
func demote(score int) int {
	switch score {
	case ScoreExact:
		return 78
	case ScorePrefix:
		return 76
	case ScoreWord:
		return 66
	case ScoreInside:
		return 58
	case ScorePinyinWhole, ScorePinyinPrefix:
		return 56
	case ScorePinyinInside:
		// 原名里从中间按拼音对上的太容易是巧合，不算。
		return 0
	case ScoreOrdered:
		return 36
	}
	return score
}

// query 是归一化后的查询。
type query struct {
	text  string
	runes []rune
	sig   uint64
	// slack 是容错匹配允许的差错数；0 表示这个查询太短，不做容错匹配。
	slack int
	// letters 是查询里出现过的拉丁字母（26 位）；rest 是其余字符的 signature。两者用来提前排除拼音对不上的文字。
	letters uint32
	rest    uint64
	// plain 表示查询全是拉丁字母与数字。
	plain bool
}

func newQuery(text string) query {
	q := query{text: Fold(text), plain: true}
	q.runes = []rune(q.text)
	q.sig = signature(q.text)
	for _, r := range q.runes {
		switch {
		case r >= 'a' && r <= 'z':
			q.letters |= 1 << (r - 'a')
		case r >= '0' && r <= '9':
			q.rest |= signature(string(r))
		default:
			q.rest |= signature(string(r))
			q.plain = false
		}
	}
	switch n := len(q.runes); {
	case n >= 6:
		q.slack = 2
	case n >= 3:
		q.slack = 1
	}
	return q
}

// single 表示查询只有一个拉丁字母或数字。这样的查询只看"开头"：
// 不从词的中间找，也不因为演员的名字对上了就把他的作品都带出来。
func (q *query) single() bool {
	return q.plain && len(q.runes) == 1
}

// score 给出一段文字在容错以外各档里的得分，没有命中时为 0。
// marks 不为 nil 时，同时记下命中的是文字里的第几个字符（从小到大）。
func (q *query) score(f *field, marks *[]int) int {
	// 字面上的三种命中都要求查询的每个字符出现在文字里。
	literal := q.sig&^f.sig == 0 && len(f.text) >= len(q.text)
	best := 0
	if literal {
		best = q.literal(f, marks)
	}
	if best >= ScorePrefix {
		return best
	}
	if q.letters != 0 && f.letters&hasHan != 0 && q.letters&^f.letters == 0 && q.rest&^f.sig == 0 {
		if score, unit, off := q.pinyin(f); score > best {
			best = score
			if marks != nil {
				w := walker{q: q.runes, text: f.text, keep: true}
				w.walk(0, off, unit)
				*marks = append((*marks)[:0], w.path...)
			}
		}
	}
	if best == 0 && literal {
		best = q.ordered(f, marks)
	}
	return best
}

// literal 找查询在文字里连续出现的地方：完全相同、开头、某个词的开头、词的中间。
func (q *query) literal(f *field, marks *[]int) int {
	off := strings.Index(f.text, q.text)
	if off < 0 {
		return 0
	}
	score, at := 0, 0
	switch {
	case off == 0 && len(f.text) == len(q.text):
		score = ScoreExact
	case off == 0:
		score = ScorePrefix
	default:
		// 出现了不止一处时，取在词的开头的那一处；都在词的中间时取第一处，并且要求查询至少 3 个字符——
		// 一两个字母落在别的词中间（"ar"之于"Cardboard"）基本都是巧合。
		for {
			n := utf8.RuneCountInString(f.text[:off])
			if f.startsAt(n, q.runes[0]) {
				score, at = ScoreWord, n
				break
			}
			if score == 0 && len(q.runes) >= 3 {
				score, at = ScoreInside, n
			}
			_, size := utf8.DecodeRuneInString(f.text[off:])
			next := strings.Index(f.text[off+size:], q.text)
			if next < 0 {
				break
			}
			off += size + next
		}
	}
	if score > 0 && marks != nil {
		*marks = (*marks)[:0]
		for i := range q.runes {
			*marks = append(*marks, at+i)
		}
	}
	return score
}

// ordered 判断查询的字符是否按顺序出现在文字里（"潮信"之于"潮汐信号"）。
// 至少要 2 个字符；全是拉丁字母与数字的查询至少要 3 个，否则几乎什么都对得上。
func (q *query) ordered(f *field, marks *[]int) int {
	if len(q.runes) < 2 || (q.plain && len(q.runes) < 3) {
		return 0
	}
	if marks != nil {
		*marks = (*marks)[:0]
	}
	next, n := 0, 0
	for _, r := range f.text {
		if r == q.runes[next] {
			if marks != nil {
				*marks = append(*marks, n)
			}
			if next++; next == len(q.runes) {
				return ScoreOrdered
			}
		}
		n++
	}
	if marks != nil {
		*marks = (*marks)[:0]
	}
	return 0
}

// pinyin 按拼音找：查询里的拉丁字母可以是汉字的整个读音、读音的首字母（或 zh、ch、sh），
// 最后一个字可以只打出读音的前几个字母；其余字符照字面对。
// 返回得分，以及命中是从第几个字符（unit）、哪个字节位置（off）开始的。
func (q *query) pinyin(f *field) (score, unit, off int) {
	w := walker{q: q.runes, text: f.text}
	if w.walk(0, 0, 0) {
		if w.end {
			return ScorePinyinWhole, 0, 0
		}
		return ScorePinyinPrefix, 0, 0
	}
	if len(q.runes) < 2 {
		return 0, 0, 0
	}
	for at, r := range f.text {
		if unit > 0 && f.startsAt(unit, r) {
			w.steps = 0
			if w.walk(0, at, unit) {
				return ScorePinyinInside, unit, at
			}
		}
		unit++
	}
	return 0, 0, 0
}

// walkBudget 是一次拼音匹配最多走的步数。标题都很短，正常远用不到；它只防着特意构造的输入。
const walkBudget = 400

// walker 从文字的某个字符起，逐字把查询"吃"完。
type walker struct {
	q     []rune
	text  string
	steps int
	// keep 为真时，path 记下命中的是第几个字符。
	keep bool
	path []int
	// end 表示命中一直到了文字的末尾。
	end bool
}

// walk 尝试用 text[off:] 开头的若干个字符吃掉 q[qi:]。unit 是 off 处的字符是第几个。
func (w *walker) walk(qi, off, unit int) bool {
	if qi == len(w.q) {
		w.end = off == len(w.text)
		return true
	}
	if off == len(w.text) {
		return false
	}
	if w.steps++; w.steps > walkBudget {
		return false
	}
	r, size := utf8.DecodeRuneInString(w.text[off:])
	if w.keep {
		w.path = append(w.path, unit)
	}
	if r == w.q[qi] && w.walk(qi+1, off+size, unit+1) {
		return true
	}
	if reading, more := pinyinOf(r); reading != "" {
		// tried 记下已经试过"这个字吃掉几个字母"：不同读音吃掉同样多的字母，后面的情形完全一样。
		var tried uint16
		if w.reading(reading, qi, off+size, unit, &tried) {
			return true
		}
		if more {
			for _, other := range pinyinExtra[r] {
				if w.reading(other, qi, off+size, unit, &tried) {
					return true
				}
			}
		}
	}
	if w.keep {
		w.path = w.path[:len(w.path)-1]
	}
	return false
}

// reading 尝试让当前这个字按读音 p 吃掉查询的一部分；next 是下一个字符的位置。
func (w *walker) reading(p string, qi, next, unit int, tried *uint16) bool {
	rest := w.q[qi:]
	same := 0
	for same < len(p) && same < len(rest) && rest[same] == rune(p[same]) {
		same++
	}
	if same == 0 {
		return false
	}
	if same == len(rest) {
		// 查询到这里用完了：最后一个字可以只打出读音的前几个字母。
		w.end = next == len(w.text)
		return true
	}
	// 整个读音；声母 zh、ch、sh；首字母。
	if same == len(p) && w.eat(same, qi, next, unit, tried) {
		return true
	}
	if same >= 2 && p[1] == 'h' && w.eat(2, qi, next, unit, tried) {
		return true
	}
	return w.eat(1, qi, next, unit, tried)
}

func (w *walker) eat(n, qi, next, unit int, tried *uint16) bool {
	if *tried&(1<<n) != 0 {
		return false
	}
	*tried |= 1 << n
	return w.walk(qi+n, next, unit+1)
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

// Marker 找出一段文字里被查询命中的部分，供界面标出来。
type Marker struct {
	q query
}

// NewMarker 为一个查询准备好标注。
func NewMarker(text string) *Marker {
	return &Marker{q: newQuery(text)}
}

// Marks 返回 text 里被查询命中的各段，每段是 [起, 止)，以 UTF-16 编码单元计（也就是浏览器里字符串的下标）。
// 没有可标的（没命中，或者是靠容错才找到的）返回空列表。
func (m *Marker) Marks(text string) [][2]int {
	out := [][2]int{}
	if m.q.text == "" || text == "" {
		return out
	}
	var f folder
	var folded strings.Builder
	var starts uint64
	spans := [][2]int{}
	var room [8]rune
	at := 0
	for _, r := range text {
		width := utf8.RuneLen(r)/4 + 1 // 基本平面以外的字符在 UTF-16 里占两个单元
		kept, start := f.next(r, room[:0])
		for i, c := range kept {
			if i == 0 && start && len(spans) < 64 {
				starts |= 1 << len(spans)
			}
			folded.WriteRune(c)
			spans = append(spans, [2]int{at, at + width})
		}
		at += width
	}
	field := makeField(folded.String(), starts)
	hit := []int{}
	if m.q.score(&field, &hit) == 0 {
		return out
	}
	for _, i := range hit {
		span := spans[i]
		// 相邻或重叠的并成一段（原文的一个字符可能对应归一化后的好几个字符）。
		if n := len(out); n > 0 && span[0] <= out[n-1][1] {
			out[n-1][1] = max(out[n-1][1], span[1])
			continue
		}
		out = append(out, span)
	}
	return out
}
