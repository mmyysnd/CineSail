package search

import (
	"fmt"
	"strings"
	"testing"
)

// 归一化：小写、全角转半角、去空白与标点、去变音符号（docs/05-api.md 第 6 节）。
func TestFold(t *testing.T) {
	for _, tc := range []struct{ in, want string }{
		{"Interstellar", "interstellar"},
		{"  The  Dark Knight ", "thedarkknight"},
		{"ＡＢＣ　１２３", "abc123"},
		{"WALL·E", "walle"},
		{"Spider-Man: No Way Home", "spidermannowayhome"},
		{"Amélie", "amelie"},
		{"Léon: The Professional", "leontheprofessional"},
		{"Ångström", "angstrom"},
		{"Straße", "strasse"},
		{"Æon Flux", "aeonflux"},
		{"İstanbul", "istanbul"},
		{"流浪地球 2", "流浪地球2"},
		{"《霸王别姬》", "霸王别姬"},
		{"你好，李焕英！", "你好李焕英"},
		{"Ёлки", "елки"},
		{"ガンダム", "ガンダム"},
		{"Se7en", "se7en"},
		{"$9.99", "999"},
		{"…", ""},
		{"", ""},
	} {
		if got := Fold(tc.in); got != tc.want {
			t.Errorf("Fold(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

// 评分：前缀 100、包含 80、按顺序出现 40；都不符合时才看容错（20）。
func TestScoreTiers(t *testing.T) {
	for _, tc := range []struct {
		text, query string
		exact       int
		near        bool
	}{
		{"Interstellar", "inter", ScorePrefix, true},
		{"Interstellar", "INTERSTELLAR", ScorePrefix, true},
		{"Interstellar", "stellar", ScoreContains, true},
		{"Interstellar", "itsl", ScoreOrdered, false},
		{"Interstellar", "xyz", 0, false},
		{"流浪地球", "流浪", ScorePrefix, false},
		{"流浪地球", "地球", ScoreContains, false},
		{"流浪地球", "流地", ScoreOrdered, false},
		{"流浪地球", "球地", 0, false},
		// 全角、标点、变音符号、大小写都不影响匹配。
		{"Amélie", "amelie", ScorePrefix, true},
		{"Spider-Man", "spiderman", ScorePrefix, true},
		{"Spider-Man", "ｍａｎ", ScoreContains, true},
		{"The Dark Knight", "dark knight", ScoreContains, true},
		// 错别字：换了一个字、多了一个字、少了一个字、相邻两个字写反。
		{"Interstellar", "intersteller", 0, true},
		{"Interstellar", "interstelllar", 0, true},
		{"The Matrix", "matriz", 0, true},
		{"The Matrix", "martix", 0, true},
		{"流浪地球", "流浪弟球", 0, true},
		{"星际穿越", "星际川越", 0, true},
		{"肖申克的救赎", "肖生克", 0, true},
		{"Alien", "alein", 0, true},
		// 差得太多，或查询太短，不算容错命中。
		{"Interstellar", "intxxstexxar", 0, false},
		{"流浪地球", "弟球", 0, false},
		{"Up", "ap", 0, false},
		{"Alien", "alxxn", 0, false},
	} {
		q := newQuery(tc.query)
		text := Fold(tc.text)
		sig := signature(text)
		if got := q.exact(text, sig); got != tc.exact {
			t.Errorf("exact(%q, %q) = %d, want %d", tc.text, tc.query, got, tc.exact)
		}
		work := [3][]int{make([]int, len(q.runes)+1), make([]int, len(q.runes)+1), make([]int, len(q.runes)+1)}
		if got := q.near(text, sig, &work); got != tc.near {
			t.Errorf("near(%q, %q) = %v, want %v", tc.text, tc.query, got, tc.near)
		}
	}
}

func demoIndex() *Index {
	x := New()
	x.Replace(1, []Doc{
		{ID: 1, Kind: "movie", Title: "流浪地球", Original: "The Wandering Earth", SortTitle: "liulangdiqiu", Year: 2019, Rating: 7.9, Cast: []Credit{{1, "吴京"}, {2, "屈楚萧"}}},
		{ID: 2, Kind: "movie", Title: "流浪地球 2", Original: "The Wandering Earth II", SortTitle: "liulangdiqiu 2", Year: 2023, Rating: 8.3, Cast: []Credit{{1, "吴京"}, {3, "刘德华"}}},
		{ID: 3, Kind: "movie", Title: "星际穿越", Original: "Interstellar", SortTitle: "xingjichuanyue", Year: 2014, Rating: 9.4, Cast: []Credit{{4, "Matthew McConaughey"}, {5, "Anne Hathaway"}}},
		{ID: 4, Kind: "movie", Title: "地球最后的夜晚", SortTitle: "diqiuzuihoudeyewan", Year: 2018, Rating: 6.9},
		{ID: 5, Kind: "movie", Title: "战狼", Original: "Wolf Warrior", SortTitle: "zhanlang", Year: 2015, Rating: 6.8, Cast: []Credit{{1, "吴京"}}},
		{ID: 6, Kind: "movie", Title: "无间道", Original: "Infernal Affairs", SortTitle: "wujiandao", Year: 2002, Rating: 9.3, Cast: []Credit{{3, "刘德华"}, {6, "梁朝伟"}}},
	})
	x.Replace(2, []Doc{
		{ID: 21, Kind: "series", Title: "三体", Original: "Three-Body", SortTitle: "santi", Year: 2023, Rating: 8.7, Cast: []Credit{{7, "张鲁一"}, {1, "吴京"}}},
		{ID: 22, Kind: "series", Title: "地球脉动", Original: "Planet Earth", SortTitle: "diqiumaidong", Year: 2006, Rating: 9.8},
	})
	x.Replace(3, []Doc{
		{ID: 31, Kind: "video", Title: "地球仪开箱", SortTitle: "diqiuyi", Cast: []Credit{{8, "私藏演员"}}},
		{ID: 32, Kind: "movie", Title: "私藏影片", SortTitle: "sicang", Year: 2020, Rating: 9.9, Cast: []Credit{{1, "吴京"}}},
	})
	return x
}

func describe(r Result) (items, people string) {
	parts := []string{}
	for _, h := range r.Items {
		s := fmt.Sprintf("%d:%d", h.ID, h.Score)
		if h.Via != "" {
			s += "/" + h.Via
		}
		parts = append(parts, s)
	}
	items = strings.Join(parts, " ")
	parts = parts[:0]
	for _, p := range r.People {
		parts = append(parts, fmt.Sprintf("%s:%d×%d", p.Name, p.Score, p.Count))
	}
	return items, strings.Join(parts, " ")
}

func TestIndexSearch(t *testing.T) {
	x := demoIndex()
	all := []int64{1, 2, 3}
	for _, tc := range []struct {
		name      string
		query     string
		libraries []int64
		items     string
		people    string
	}{
		{"前缀在前，包含在后；同分按评分、年份倒序", "地球", all, "22:100 4:100 31:100 2:80 1:80", ""},
		{"原始标题同样参与，取最高分", "wandering", all, "2:80 1:80", ""},
		{"原始标题的前缀", "inter", all, "3:100", ""},
		{"字符按顺序出现", "流球", all, "2:40 1:40", ""},
		{"演员命中：作品以一半分数加入并带上演员", "吴京", all, "32:50/吴京 21:50/吴京 2:50/吴京 1:50/吴京 5:50/吴京", "吴京:100×5"},
		{"演员的作品数只算搜索范围内的", "吴京", []int64{1, 2}, "21:50/吴京 2:50/吴京 1:50/吴京 5:50/吴京", "吴京:100×4"},
		{"标题与演员同时命中时取分数高的那个", "刘", all, "6:50/刘德华 2:50/刘德华", "刘德华:100×2"},
		{"英文人名的部分输入", "hathaw", all, "3:40/Anne Hathaway", "Anne Hathaway:80×1"},
		{"错别字：没有精确命中时放宽", "流浪弟球", all, "2:20 1:20", ""},
		{"错别字：拼错的英文", "intersteller", all, "3:20", ""},
		{"错别字：人名", "刘得华", all, "6:10/刘德华 2:10/刘德华", "刘德华:20×2"},
		{"有精确命中时不再放宽", "三体", all, "21:100", ""},
		{"不在范围内的分类搜不到", "私藏", []int64{1, 2}, "", ""},
		{"不在范围内的分类里的演员也搜不到", "私藏演员", []int64{1, 2}, "", ""},
		{"范围内可以搜到", "私藏", all, "32:100 31:50/私藏演员", "私藏演员:100×1"},
		{"没有可见分类", "地球", nil, "", ""},
		{"空查询", "", all, "", ""},
		{"只有空白与标点", " ，。 ", all, "", ""},
		{"没有命中", "不存在的片名", all, "", ""},
	} {
		items, people := describe(x.Search(tc.query, tc.libraries))
		if items != tc.items || people != tc.people {
			t.Errorf("%s: Search(%q) = [%s] [%s], want [%s] [%s]", tc.name, tc.query, items, people, tc.items, tc.people)
		}
	}
}

// 分类的内容整体替换或移除后，旧内容立刻搜不到。
func TestIndexReplaceAndRemove(t *testing.T) {
	x := demoIndex()
	x.Replace(1, []Doc{{ID: 9, Kind: "movie", Title: "新片", SortTitle: "xinpian"}})
	if items, people := describe(x.Search("吴京", []int64{1, 2, 3})); items != "32:50/吴京 21:50/吴京" || people != "吴京:100×2" {
		t.Errorf("after replace: [%s] [%s]", items, people)
	}
	if items, _ := describe(x.Search("新片", []int64{1})); items != "9:100" {
		t.Errorf("replaced library = [%s]", items)
	}
	x.Remove(2)
	if items, _ := describe(x.Search("三体", []int64{1, 2, 3})); items != "" {
		t.Errorf("removed library still matches: [%s]", items)
	}
	// 同一位演员在一个条目里出现两次只算一次。
	x.Replace(4, []Doc{{ID: 41, Kind: "movie", Title: "重复", Cast: []Credit{{1, "吴京"}, {1, "吴京"}}}})
	if _, people := describe(x.Search("吴京", []int64{4})); people != "吴京:100×1" {
		t.Errorf("duplicate credit = [%s]", people)
	}
}

// 一万个条目、三万位演员的索引里，一次搜索远低于 50 毫秒的下拉预览目标。
func BenchmarkSearch(b *testing.B) {
	x := New()
	docs := make([]Doc, 0, 10000)
	for i := 0; i < 10000; i++ {
		d := Doc{ID: int64(i + 1), Kind: "movie", Title: fmt.Sprintf("电影标题 %d 的故事", i), Original: fmt.Sprintf("The Story of Movie %d", i), Year: 1960 + i%60, Rating: float64(i%90) / 10}
		for c := 0; c < 6; c++ {
			id := int64((i*7 + c*131) % 30000)
			d.Cast = append(d.Cast, Credit{PersonID: id, Name: fmt.Sprintf("演员 %d 号", id)})
		}
		docs = append(docs, d)
	}
	x.Replace(1, docs)
	for _, query := range []string{"电影", "story", "演员 12", "mvoie stroy", "完全没有的内容"} {
		b.Run(query, func(b *testing.B) {
			for i := 0; i < b.N; i++ {
				x.Search(query, []int64{1})
			}
		})
	}
}
