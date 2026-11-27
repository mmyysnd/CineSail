package library

import (
	"context"
	"sort"
	"sync"
	"time"

	"github.com/mmyysnd/CineSail/internal/httpx"
	"github.com/mmyysnd/CineSail/internal/search"
)

// 搜索用到的数量上限，与 docs/05-api.md 第 6 节一致。
const (
	suggestItems  = 5  // 下拉预览里的影片
	suggestPeople = 3  // 下拉预览里的演员
	searchPeople  = 20 // 结果页"全部"里的演员区
	trendingSize  = 8  // "大家在搜"
	// trendingWindow 之内被点过的条目才算"大家在搜"；隔了这么久再被点，次数从头算。
	trendingWindow = 30 * 24 * time.Hour
)

// 搜索只覆盖这三种条目，不含季与分集。
const searchTypes = "('movie','series','video')"

// SearchVia 说明一个条目是因为哪位演员才出现在结果里的。
type SearchVia struct {
	Person string `json:"person"`
}

// SearchOriginal 说明一个条目是原始标题被搜到的：Title 是原始标题，Marks 是其中命中的部分。
type SearchOriginal struct {
	Title string   `json:"title"`
	Marks [][2]int `json:"marks"`
}

// SearchItem 是搜索结果里的一个条目。Marks 是标题里被查询命中的各段（[起, 止)，按浏览器里字符串的下标）。
type SearchItem struct {
	Card
	Marks    [][2]int        `json:"marks"`
	Via      *SearchVia      `json:"via,omitempty"`
	Original *SearchOriginal `json:"original,omitempty"`
}

// SearchPerson 是搜索结果里的一位演员；Count 是访问者能看到的作品数，Marks 是姓名里被命中的各段。
type SearchPerson struct {
	ID    int64    `json:"id"`
	Name  string   `json:"name"`
	Count int      `json:"count"`
	Image string   `json:"image,omitempty"`
	Marks [][2]int `json:"marks"`
}

// Suggest 是搜索下拉预览。
type Suggest struct {
	Items  []SearchItem   `json:"items"`
	People []SearchPerson `json:"people"`
	Total  int            `json:"total"`
}

// SearchCounts 是各类别命中的数量；All 是全部影片（不含演员）。
type SearchCounts struct {
	All    int `json:"all"`
	Movie  int `json:"movie"`
	Series int `json:"series"`
	Video  int `json:"video"`
	Person int `json:"person"`
}

// SearchResult 是搜索结果页的一页。
type SearchResult struct {
	Counts SearchCounts   `json:"counts"`
	People []SearchPerson `json:"people"`
	Items  []SearchItem   `json:"items"`
	Total  int            `json:"total"`
}

// SearchQuery 是结果页的查询。
type SearchQuery struct {
	Text   string
	Type   string // all / movie / series / video / person
	Sort   string // relevance / year / rating / name
	Offset int
	Limit  int
}

// searchState 是内存里的搜索索引与它的新旧状态。
//
// 索引只负责匹配与排序，不决定谁能看到什么：它按媒体分类分片，搜索时只把访问者可见的分类交给它，
// 取卡片时再经过 cards 过一遍可见性。所以索引即使一时落后于数据库，也不会漏出不该看到的条目。
type searchState struct {
	// load 让读库的操作一个一个来：整体读入与单个分类的刷新不会交错。
	load sync.Mutex
	mu   sync.Mutex
	// index 在第一次用到时建立。
	index  *search.Index
	loaded bool
	// stale 是内容变了但还没来得及重读的分类。
	stale map[int64]bool
}

// searchIndex 返回可以直接搜索的索引：第一次用到时把全部分类读进内存，之后只重读变化过的分类。
func (s *Service) searchIndex(ctx context.Context) (*search.Index, error) {
	st := &s.search
	st.mu.Lock()
	index, ready := st.index, st.loaded && len(st.stale) == 0
	st.mu.Unlock()
	if ready {
		return index, nil
	}
	st.load.Lock()
	defer st.load.Unlock()
	st.mu.Lock()
	if st.index == nil {
		st.index = search.New()
	}
	index = st.index
	loaded := st.loaded
	pending := make([]int64, 0, len(st.stale))
	for id := range st.stale {
		pending = append(pending, id)
	}
	st.mu.Unlock()
	if !loaded {
		var err error
		if pending, err = s.libraryIDs(ctx); err != nil {
			return nil, err
		}
	}
	for _, id := range pending {
		if err := s.loadSearchLibrary(ctx, index, id); err != nil {
			return nil, err
		}
		st.mu.Lock()
		delete(st.stale, id)
		st.mu.Unlock()
	}
	st.mu.Lock()
	st.loaded = true
	st.mu.Unlock()
	return index, nil
}

// WarmSearch 提前把搜索索引读进内存，第一次搜索不必等。程序启动后在后台调用一次。
func (s *Service) WarmSearch(ctx context.Context) error {
	_, err := s.searchIndex(ctx)
	return err
}

// RefreshSearch 在一个分类的内容变化后调用（扫描写入了条目、扫描结束、分类被删除）。
// 索引已经建好时立刻重读这个分类；读不成就记下来，下一次搜索时再读。
func (s *Service) RefreshSearch(libraryID int64) {
	st := &s.search
	st.load.Lock()
	defer st.load.Unlock()
	st.mu.Lock()
	index, loaded := st.index, st.loaded
	st.mu.Unlock()
	if !loaded {
		// 还没有人搜索过：第一次搜索时会整体读入，这里不用做任何事。
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	err := s.loadSearchLibrary(ctx, index, libraryID)
	st.mu.Lock()
	defer st.mu.Unlock()
	if err != nil {
		if st.stale == nil {
			st.stale = map[int64]bool{}
		}
		st.stale[libraryID] = true
	} else {
		delete(st.stale, libraryID)
	}
}

func (s *Service) libraryIDs(ctx context.Context) ([]int64, error) {
	rows, err := s.Database.Read.QueryContext(ctx, "SELECT id FROM libraries ORDER BY id")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	ids := []int64{}
	for rows.Next() {
		var id int64
		if err = rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// loadSearchLibrary 把一个分类当前的条目与演员读进索引，换掉旧内容。分类已经不存在时结果是把它清空。
func (s *Service) loadSearchLibrary(ctx context.Context, index *search.Index, libraryID int64) error {
	const scope = ` i.library_id=? AND i.type IN ` + searchTypes + ` AND i.missing_since IS NULL`
	rows, err := s.Database.Read.QueryContext(ctx, `SELECT i.id,i.type,i.title,coalesce(i.original_title,''),i.sort_title,coalesce(i.year,0),coalesce(i.rating,0)
		FROM items i WHERE`+scope+` ORDER BY i.id`, libraryID)
	if err != nil {
		return err
	}
	docs := []search.Doc{}
	at := map[int64]int{}
	for rows.Next() {
		var d search.Doc
		if err = rows.Scan(&d.ID, &d.Kind, &d.Title, &d.Original, &d.SortTitle, &d.Year, &d.Rating); err != nil {
			break
		}
		at[d.ID] = len(docs)
		docs = append(docs, d)
	}
	_ = rows.Close()
	if err == nil {
		err = rows.Err()
	}
	if err != nil {
		return err
	}
	if len(docs) == 0 {
		index.Remove(libraryID)
		return nil
	}
	credits, err := s.Database.Read.QueryContext(ctx, `SELECT c.item_id,c.person_id,p.name FROM credits c JOIN people p ON p.id=c.person_id JOIN items i ON i.id=c.item_id
		WHERE c.kind='actor' AND`+scope+` ORDER BY c.item_id,c.position,c.person_id`, libraryID)
	if err != nil {
		return err
	}
	defer credits.Close()
	for credits.Next() {
		var itemID int64
		var credit search.Credit
		if err = credits.Scan(&itemID, &credit.PersonID, &credit.Name); err != nil {
			return err
		}
		if i, ok := at[itemID]; ok {
			docs[i].Cast = append(docs[i].Cast, credit)
		}
	}
	if err = credits.Err(); err != nil {
		return err
	}
	index.Replace(libraryID, docs)
	return nil
}

// searchHits 在访问者可见的分类里匹配。
func (s *Service) searchHits(ctx context.Context, v Viewer, text string) (search.Result, error) {
	if len(v.Libraries) == 0 {
		return search.Result{}, nil
	}
	index, err := s.searchIndex(ctx)
	if err != nil {
		return search.Result{}, err
	}
	libraries := make([]int64, len(v.Libraries))
	for i, lib := range v.Libraries {
		libraries[i] = lib.ID
	}
	return index.Search(text, libraries), nil
}

// searchItems 把命中的条目装配成卡片。卡片统一从 cards 取，可见性在那里再过一遍。
func (s *Service) searchItems(ctx context.Context, v Viewer, marker *search.Marker, hits []search.Hit) ([]SearchItem, error) {
	ids := make([]int64, len(hits))
	via := map[int64]string{}
	original := map[int64]string{}
	for i, hit := range hits {
		ids[i] = hit.ID
		if hit.Via != "" {
			via[hit.ID] = hit.Via
		}
		if hit.Original != "" {
			original[hit.ID] = hit.Original
		}
	}
	cards, err := s.cards(ctx, v, ids)
	if err != nil {
		return nil, err
	}
	items := make([]SearchItem, len(cards))
	for i, card := range cards {
		items[i] = SearchItem{Card: card, Marks: marker.Marks(card.Title)}
		if person := via[card.ID]; person != "" {
			items[i].Via = &SearchVia{Person: person}
		}
		if title := original[card.ID]; title != "" {
			items[i].Original = &SearchOriginal{Title: title, Marks: marker.Marks(title)}
		}
	}
	return items, nil
}

// searchPeople 取命中演员的姓名、头像与作品数。作品数只算访问者看得到的条目；一部都看不到的人不返回。
func (s *Service) searchPeople(ctx context.Context, v Viewer, marker *search.Marker, hits []search.PersonHit) ([]SearchPerson, error) {
	if len(hits) == 0 {
		return []SearchPerson{}, nil
	}
	ids := make([]int64, len(hits))
	for i, hit := range hits {
		ids[i] = hit.ID
	}
	// CROSS JOIN 固定连接顺序：从这几个人出发找他们的作品，而不是先扫一遍全部条目。
	rows, err := s.Database.Read.QueryContext(ctx, `SELECT p.id,p.name,coalesce(p.image,''),count(*) FROM people p
		CROSS JOIN credits c ON c.person_id=p.id AND c.kind='actor' CROSS JOIN items i ON i.id=c.item_id
		WHERE p.id IN (`+idList(ids)+`) AND i.type IN `+searchTypes+` AND `+v.visible("i")+` GROUP BY p.id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	found := map[int64]SearchPerson{}
	for rows.Next() {
		var p SearchPerson
		var image string
		if err = rows.Scan(&p.ID, &p.Name, &image, &p.Count); err != nil {
			return nil, err
		}
		p.Image = personImageURL(p.ID, image)
		p.Marks = marker.Marks(p.Name)
		found[p.ID] = p
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	people := make([]SearchPerson, 0, len(ids))
	for _, id := range ids {
		if p, ok := found[id]; ok {
			people = append(people, p)
		}
	}
	return people, nil
}

// Suggest 返回搜索下拉预览：最相关的几部影片与几位演员，以及命中的影片总数。
func (s *Service) Suggest(ctx context.Context, v Viewer, text string) (Suggest, error) {
	result, err := s.searchHits(ctx, v, text)
	if err != nil {
		return Suggest{}, err
	}
	out := Suggest{Total: len(result.Items)}
	marker := search.NewMarker(text)
	if out.Items, err = s.searchItems(ctx, v, marker, result.Items[:min(len(result.Items), suggestItems)]); err != nil {
		return Suggest{}, err
	}
	if out.People, err = s.searchPeople(ctx, v, marker, result.People[:min(len(result.People), suggestPeople)]); err != nil {
		return Suggest{}, err
	}
	return out, nil
}

// Search 返回搜索结果页的一页。类别为演员时分页的是演员，其余类别分页的是影片；
// 类别为全部的第一页另外带上最相关的几位演员。
func (s *Service) Search(ctx context.Context, v Viewer, q SearchQuery) (SearchResult, error) {
	result, err := s.searchHits(ctx, v, q.Text)
	if err != nil {
		return SearchResult{}, err
	}
	out := SearchResult{People: []SearchPerson{}, Items: []SearchItem{}}
	marker := search.NewMarker(q.Text)
	out.Counts.All, out.Counts.Person = len(result.Items), len(result.People)
	for _, hit := range result.Items {
		switch hit.Kind {
		case "movie":
			out.Counts.Movie++
		case "series":
			out.Counts.Series++
		case "video":
			out.Counts.Video++
		}
	}
	if q.Type == "person" {
		out.Total = len(result.People)
		if q.Offset < out.Total {
			out.People, err = s.searchPeople(ctx, v, marker, result.People[q.Offset:min(out.Total, q.Offset+q.Limit)])
		}
		return out, err
	}
	hits := result.Items
	switch q.Type {
	case "all":
	case "movie", "series", "video":
		hits = make([]search.Hit, 0, len(result.Items))
		for _, hit := range result.Items {
			if hit.Kind == q.Type {
				hits = append(hits, hit)
			}
		}
	default:
		return SearchResult{}, &httpx.APIError{Status: 400, Code: "bad_request", Message: "invalid type"}
	}
	// 换一种排序时，相同的仍按相关程度；没有年份、评分的排在最后。
	switch q.Sort {
	case "relevance":
	case "year":
		sort.SliceStable(hits, func(a, b int) bool { return hits[a].Year > hits[b].Year })
	case "rating":
		sort.SliceStable(hits, func(a, b int) bool { return hits[a].Rating > hits[b].Rating })
	case "name":
		sort.SliceStable(hits, func(a, b int) bool { return hits[a].SortTitle < hits[b].SortTitle })
	default:
		return SearchResult{}, &httpx.APIError{Status: 400, Code: "bad_request", Message: "invalid sort"}
	}
	out.Total = len(hits)
	if q.Offset < out.Total {
		if out.Items, err = s.searchItems(ctx, v, marker, hits[q.Offset:min(out.Total, q.Offset+q.Limit)]); err != nil {
			return SearchResult{}, err
		}
	}
	if q.Type == "all" && q.Offset == 0 {
		if out.People, err = s.searchPeople(ctx, v, marker, result.People[:min(len(result.People), searchPeople)]); err != nil {
			return SearchResult{}, err
		}
	}
	return out, nil
}

// Trending 返回"大家在搜"的标题：近期从搜索结果里被点进去最多的条目，不够时先用近期热播的补足，再用最近添加的内容。
// 只取访问者看得到的条目。
func (s *Service) Trending(ctx context.Context, v Viewer) ([]string, error) {
	titles := []string{}
	seen := map[string]bool{}
	add := func(title string) {
		if title != "" && !seen[title] && len(titles) < trendingSize {
			seen[title] = true
			titles = append(titles, title)
		}
	}
	since := time.Now().Add(-trendingWindow).UTC().Unix()
	rows, err := s.Database.Read.QueryContext(ctx, `SELECT i.title FROM search_hits h JOIN items i ON i.id=h.item_id
		WHERE h.last_hit_at>=? AND i.type IN `+searchTypes+` AND `+v.visible("i")+` ORDER BY h.hits DESC,h.last_hit_at DESC,i.id DESC LIMIT ?`, since, trendingSize*2)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var title string
		if err = rows.Scan(&title); err != nil {
			break
		}
		add(title)
	}
	_ = rows.Close()
	if err == nil {
		err = rows.Err()
	}
	if err != nil {
		return nil, err
	}
	// 补足一：近期热播——最近 30 天里看过的人最多的影片；看的是分集时算在剧集上。
	if len(titles) < trendingSize {
		hot, err := s.Database.Read.QueryContext(ctx, `SELECT t.title FROM user_data u JOIN items i ON i.id=u.item_id JOIN items t ON t.id=coalesce(i.series_id,i.id)
			WHERE u.last_played_at>=? AND t.type IN `+searchTypes+` AND `+v.visible("t")+`
			GROUP BY t.id ORDER BY count(DISTINCT u.user_id) DESC,max(u.last_played_at) DESC,t.id DESC LIMIT ?`, since, trendingSize*2)
		if err != nil {
			return nil, err
		}
		for hot.Next() {
			var title string
			if err = hot.Scan(&title); err != nil {
				break
			}
			add(title)
		}
		_ = hot.Close()
		if err == nil {
			err = hot.Err()
		}
		if err != nil {
			return nil, err
		}
	}
	// 补足二：最近添加的电影与剧集，仍然不够（比如只看得到普通视频分类）再用普通视频。
	for _, video := range []bool{false, true} {
		if len(titles) >= trendingSize {
			break
		}
		recent := []scored{}
		for _, lib := range v.Libraries {
			if (lib.Kind == "video") != video {
				continue
			}
			newest, err := s.pick(ctx, v, lib, "i.added_at", "", trendingSize*2)
			if err != nil {
				return nil, err
			}
			recent = append(recent, newest...)
		}
		sortScored(recent)
		cards, err := s.cards(ctx, v, scoredIDs(recent, trendingSize*2))
		if err != nil {
			return nil, err
		}
		for _, card := range cards {
			add(card.Title)
		}
	}
	return titles, nil
}

// SearchHit 记一次"从搜索结果点进了这个条目"。条目不可见与不存在一样是 404。
func (s *Service) SearchHit(ctx context.Context, v Viewer, itemID int64) error {
	card, err := s.card(ctx, v, itemID)
	if err != nil {
		return err
	}
	if card.Type != "movie" && card.Type != "series" && card.Type != "video" {
		return &httpx.APIError{Status: 400, Code: "bad_request", Message: "this item is not searchable"}
	}
	now := time.Now().UTC()
	_, err = s.Database.Write.ExecContext(ctx, `INSERT INTO search_hits(item_id,hits,last_hit_at) VALUES(?,1,?)
		ON CONFLICT(item_id) DO UPDATE SET hits=CASE WHEN search_hits.last_hit_at<? THEN 1 ELSE search_hits.hits+1 END,last_hit_at=excluded.last_hit_at`,
		itemID, now.Unix(), now.Add(-trendingWindow).Unix())
	return err
}
