package search

import (
	"sort"
	"sync"
)

// Doc 是一个可以被搜到的条目：电影、剧集或普通视频。
type Doc struct {
	ID        int64
	Kind      string // movie / series / video
	Title     string
	Original  string
	SortTitle string
	Year      int
	Rating    float64
	// Cast 是演员，按出场顺序。
	Cast []Credit
}

// Credit 是条目的一位演员。
type Credit struct {
	PersonID int64
	Name     string
}

// Hit 是一个命中的条目。
type Hit struct {
	ID    int64
	Kind  string
	Score int
	// Via 不为空表示标题没有更好的匹配，是因为这位演员才命中的。
	Via       string
	Year      int
	Rating    float64
	SortTitle string
}

// PersonHit 是一位命中的演员。
type PersonHit struct {
	ID    int64
	Name  string
	Score int
	// Count 是搜索范围内有这位演员的条目数。
	Count int
}

// Result 是一次搜索的全部命中，条目与演员各自按相关程度排好。
type Result struct {
	Items  []Hit
	People []PersonHit
}

type entry struct {
	id        int64
	kind      string
	sortTitle string
	year      int
	rating    float64
	title     string
	titleSig  uint64
	original  string
	origSig   uint64
	// cast 是演员在所属分片 people 里的下标。
	cast []int32
}

type person struct {
	id    int64
	name  string
	text  string
	sig   uint64
	works int
}

// shard 是一个媒体分类的全部条目与演员。分类是可见性的最小单位，所以索引按分类分片。
type shard struct {
	docs   []entry
	people []person
}

// Index 是内存里的搜索索引。它不知道访问者是谁：每次搜索都由调用方给出允许的分类。
type Index struct {
	mu     sync.RWMutex
	shards map[int64]*shard
}

// New 创建一个空索引。
func New() *Index {
	return &Index{shards: map[int64]*shard{}}
}

// Replace 用一个分类当前的全部条目换掉它在索引里的旧内容。
func (x *Index) Replace(library int64, docs []Doc) {
	sh := &shard{docs: make([]entry, 0, len(docs))}
	seats := map[int64]int32{}
	for _, d := range docs {
		e := entry{id: d.ID, kind: d.Kind, sortTitle: d.SortTitle, year: d.Year, rating: d.Rating}
		e.title = Fold(d.Title)
		e.titleSig = signature(e.title)
		// 原始标题与标题归一化后相同的，不必再比一次。
		if original := Fold(d.Original); original != e.title {
			e.original = original
			e.origSig = signature(original)
		}
		billed := map[int32]bool{}
		for _, c := range d.Cast {
			seat, ok := seats[c.PersonID]
			if !ok {
				text := Fold(c.Name)
				if text == "" {
					continue
				}
				seat = int32(len(sh.people))
				seats[c.PersonID] = seat
				sh.people = append(sh.people, person{id: c.PersonID, name: c.Name, text: text, sig: signature(text)})
			}
			if !billed[seat] {
				billed[seat] = true
				sh.people[seat].works++
				e.cast = append(e.cast, seat)
			}
		}
		sh.docs = append(sh.docs, e)
	}
	x.mu.Lock()
	x.shards[library] = sh
	x.mu.Unlock()
}

// Remove 去掉一个分类的全部内容。
func (x *Index) Remove(library int64) {
	x.mu.Lock()
	delete(x.shards, library)
	x.mu.Unlock()
}

// Search 在给定的分类里搜索。空查询（或归一化后什么都不剩）没有结果。
//
// 条目按标题与原始标题评分取高者；演员按姓名评分，命中演员的条目以一半分数加入并带上 Via。
// 前三档（前缀、包含、按顺序出现）都没有任何命中时，才放宽到容错匹配。
func (x *Index) Search(text string, libraries []int64) Result {
	q := newQuery(text)
	if q.text == "" {
		return Result{}
	}
	x.mu.RLock()
	defer x.mu.RUnlock()
	shards := make([]*shard, 0, len(libraries))
	seen := map[int64]bool{}
	for _, id := range libraries {
		if sh := x.shards[id]; sh != nil && !seen[id] {
			seen[id] = true
			shards = append(shards, sh)
		}
	}
	result := collect(&q, shards, false)
	if len(result.Items) == 0 && len(result.People) == 0 && q.slack > 0 {
		result = collect(&q, shards, true)
	}
	// 同分时按评分、年份倒序；再按名称与 id，保证顺序稳定。
	sort.Slice(result.Items, func(a, b int) bool {
		l, r := &result.Items[a], &result.Items[b]
		switch {
		case l.Score != r.Score:
			return l.Score > r.Score
		case l.Rating != r.Rating:
			return l.Rating > r.Rating
		case l.Year != r.Year:
			return l.Year > r.Year
		case l.SortTitle != r.SortTitle:
			return l.SortTitle < r.SortTitle
		}
		return l.ID < r.ID
	})
	sort.Slice(result.People, func(a, b int) bool {
		l, r := &result.People[a], &result.People[b]
		switch {
		case l.Score != r.Score:
			return l.Score > r.Score
		case l.Count != r.Count:
			return l.Count > r.Count
		case l.Name != r.Name:
			return l.Name < r.Name
		}
		return l.ID < r.ID
	})
	return result
}

func collect(q *query, shards []*shard, loose bool) Result {
	var work [3][]int
	if loose {
		for i := range work {
			work[i] = make([]int, len(q.runes)+1)
		}
	}
	match := func(text string, sig uint64) int {
		if !loose {
			return q.exact(text, sig)
		}
		if q.near(text, sig, &work) {
			return ScoreNear
		}
		return 0
	}
	result := Result{}
	people := map[int64]int{}
	for _, sh := range shards {
		// scores 记下这个分片里每位演员的得分，供下面给条目算"因演员命中"。
		scores := make([]uint8, len(sh.people))
		for i := range sh.people {
			p := &sh.people[i]
			score := match(p.text, p.sig)
			if score == 0 {
				continue
			}
			scores[i] = uint8(score)
			at, ok := people[p.id]
			if !ok {
				at = len(result.People)
				people[p.id] = at
				result.People = append(result.People, PersonHit{ID: p.id, Name: p.name})
			}
			hit := &result.People[at]
			hit.Count += p.works
			hit.Score = max(hit.Score, score)
		}
		for i := range sh.docs {
			d := &sh.docs[i]
			score := match(d.title, d.titleSig)
			if d.original != "" && score < ScorePrefix {
				score = max(score, match(d.original, d.origSig))
			}
			via := ""
			best := 0
			for _, seat := range d.cast {
				if s := int(scores[seat]); s > best {
					best = s
					if s/2 > score {
						via = sh.people[seat].name
					}
				}
			}
			if via != "" {
				score = best / 2
			}
			if score == 0 {
				continue
			}
			result.Items = append(result.Items, Hit{ID: d.id, Kind: d.kind, Score: score, Via: via, Year: d.year, Rating: d.rating, SortTitle: d.sortTitle})
		}
	}
	return result
}
