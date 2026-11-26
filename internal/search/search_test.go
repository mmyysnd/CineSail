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

// 评分档位（docs/05-api.md 第 6 节）；都不符合时才看容错（20）。
func TestScoreTiers(t *testing.T) {
	for _, tc := range []struct {
		text, query string
		score       int
		near        bool
	}{
		{"Interstellar", "inter", ScorePrefix, true},
		{"Interstellar", "INTERSTELLAR", ScoreExact, true},
		{"Interstellar", "stellar", ScoreInside, true},
		{"Interstellar", "itsl", ScoreOrdered, false},
		{"Interstellar", "xyz", 0, false},
		{"流浪地球", "流浪地球", ScoreExact, true},
		{"流浪地球", "流浪", ScorePrefix, false},
		{"流浪地球", "地球", ScoreWord, false},
		{"流浪地球", "流地", ScoreOrdered, false},
		{"流浪地球", "球地", 0, false},
		// 全角、标点、变音符号、大小写都不影响匹配。
		{"Amélie", "amelie", ScoreExact, true},
		{"Spider-Man", "spiderman", ScoreExact, true},
		{"Spider-Man", "ｍａｎ", ScoreWord, true},
		{"The Dark Knight", "dark knight", ScoreWord, true},
		// 拉丁文字按词来：词的开头算数，词的中间至少要 3 个字符；只有一两个字母时不从中间找，也不按顺序凑。
		{"Cardboard Cosmos", "c", ScorePrefix, false},
		{"Cardboard Cosmos", "co", ScoreWord, false},
		{"Cardboard Cosmos", "cosmos", ScoreWord, true},
		{"Cardboard Cosmos", "board", ScoreInside, true},
		{"Cardboard Cosmos", "ar", 0, false},
		{"Cardboard Cosmos", "cc", 0, false},
		{"Beneath the Ice", "c", 0, false},
		{"Beneath the Ice", "i", ScoreWord, false},
		{"Apollo 13", "13", ScoreWord, false},
		{"Apollo13", "13", ScoreWord, false},
		{"Don't Look Up", "dont", ScorePrefix, true},
		{"Don't Look Up", "t", 0, false},
		// 拼音：整个读音、首字母、zh/ch/sh，最后一个字可以只打一半；从头对上的排在前面。
		{"潮汐信号", "c", ScorePinyinPrefix, false},
		{"潮汐信号", "cx", ScorePinyinPrefix, false},
		{"潮汐信号", "chx", ScorePinyinPrefix, false},
		{"潮汐信号", "chaoxi", ScorePinyinPrefix, false},
		{"潮汐信号", "chaox", ScorePinyinPrefix, false},
		{"潮汐信号", "cxi", ScorePinyinPrefix, false},
		{"潮汐信号", "cxxh", ScorePinyinWhole, false},
		{"潮汐信号", "chaoxixinhao", ScorePinyinWhole, false},
		{"潮汐信号", "潮xi", ScorePinyinPrefix, false},
		{"潮汐信号", "xh", ScorePinyinInside, false},
		{"潮汐信号", "xinhao", ScorePinyinInside, false},
		{"潮汐信号", "x", 0, false},
		{"潮汐信号", "hx", 0, false},
		{"潮汐信号", "chaoxu", 0, false},
		{"潮汐", "cx", ScorePinyinWhole, false},
		{"潮汐", "chaoxi", ScorePinyinWhole, false},
		// 多音字的每个常用读音都认。
		{"重庆森林", "cqsl", ScorePinyinWhole, false},
		{"重庆森林", "zqsl", ScorePinyinWhole, false},
		{"重庆森林", "chongqing", ScorePinyinPrefix, false},
		{"长安十二时辰", "changan", ScorePinyinPrefix, false},
		{"绿皮书", "lvps", ScorePinyinWhole, false},
		{"绿皮书", "lups", ScorePinyinWhole, false},
		{"侵略者", "qlz", ScorePinyinWhole, false},
		{"侵略者", "qinlue", ScorePinyinPrefix, false},
		{"侵略者", "qinlve", ScorePinyinPrefix, false},
		// 夹着字母和数字的片名：字母、数字照字面对。
		{"X战警", "xzj", ScorePinyinWhole, false},
		{"007：大破天幕杀机", "007dp", ScorePinyinPrefix, false},
		{"流浪地球 2", "lldq2", ScorePinyinWhole, false},
		// 繁体字同样有读音。
		{"臥虎藏龍", "whcl", ScorePinyinWhole, false},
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
		f := newField(tc.text)
		if got := q.score(&f, nil); got != tc.score {
			t.Errorf("score(%q, %q) = %d, want %d", tc.text, tc.query, got, tc.score)
		}
		work := [3][]int{make([]int, len(q.runes)+1), make([]int, len(q.runes)+1), make([]int, len(q.runes)+1)}
		if got := q.near(f.text, f.sig, &work); got != tc.near {
			t.Errorf("near(%q, %q) = %v, want %v", tc.text, tc.query, got, tc.near)
		}
	}
}

// 标注：命中的部分用原文里的位置给出（UTF-16 下标，左闭右开）。
func TestMarks(t *testing.T) {
	for _, tc := range []struct {
		text, query, want string
	}{
		{"潮汐信号", "潮汐", "[[0 2]]"},
		{"潮汐信号", "c", "[[0 1]]"},
		{"潮汐信号", "cx", "[[0 2]]"},
		{"潮汐信号", "chaoxix", "[[0 3]]"},
		{"潮汐信号", "xh", "[[2 4]]"},
		{"潮汐信号", "潮信", "[[0 1] [2 3]]"},
		{"流浪地球 2", "lldq2", "[[0 4] [5 6]]"},
		{"Tidal Signal", "signal", "[[6 12]]"},
		{"Tidal Signal", "tidal s", "[[0 5] [6 7]]"},
		{"Cardboard Cosmos", "co", "[[10 12]]"},
		{"Amélie", "AME", "[[0 3]]"},
		{"Straße", "strass", "[[0 5]]"},
		{"《霸王别姬》", "bwbj", "[[1 5]]"},
		{"😀潮汐", "cx", "[[2 4]]"},
		// 靠容错才找到的、根本没命中的，都不标。
		{"潮汐信号", "潮夕信号", "[]"},
		{"潮汐信号", "zzz", "[]"},
		{"潮汐信号", "", "[]"},
	} {
		if got := fmt.Sprint(NewMarker(tc.query).Marks(tc.text)); got != tc.want {
			t.Errorf("Marks(%q, %q) = %s, want %s", tc.text, tc.query, got, tc.want)
		}
	}
}

// 刻意构造的输入也不会让拼音匹配没完没了地试下去。
func TestPinyinWalkIsBounded(t *testing.T) {
	f := newField(strings.Repeat("重行长乐", 40))
	q := newQuery(strings.Repeat("zx", 31) + "q")
	if got := q.score(&f, nil); got != 0 {
		t.Errorf("score = %d, want 0", got)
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
		if h.Original != "" {
			s += "@" + h.Original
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
		{"开头在前，包含在后；同分按评分、年份倒序", "地球", all, "22:90 4:90 31:90 2:70 1:70", ""},
		{"原始标题同样参与，降一等并带上原名", "wandering", all, "2:66@The Wandering Earth II 1:66@The Wandering Earth", ""},
		{"原始标题的开头", "inter", all, "3:76@Interstellar", ""},
		{"拼音首字母：对到末尾的在前", "lldq", all, "1:84 2:80", ""},
		{"拼音：从头对上的在前，从中间对上的在后", "diqiu", all, "22:80 4:80 31:80 2:50 1:50", ""},
		{"一个字母：片名按拼音开头的排在原名开头的前面，原名里词的开头再后；不带出演员的作品", "w", all, "6:80 5:76@Wolf Warrior 2:66@The Wandering Earth II 1:66@The Wandering Earth", "吴京:80×5"},
		{"一个字母：演员按拼音开头", "l", all, "2:80 1:80", "刘德华:80×2 梁朝伟:80×1"},
		{"拼音首字母搜演员；片名从头对上的排在演员的作品前面", "wj", all, "6:80 32:42/吴京 21:42/吴京 2:42/吴京 1:42/吴京 5:42/吴京", "吴京:84×5"},
		{"拼音首字母搜演员", "ldh", all, "6:42/刘德华 2:42/刘德华", "刘德华:84×2"},
		{"字符按顺序出现", "流球", all, "2:40 1:40", ""},
		{"演员命中：作品以一半分数加入并带上演员", "吴京", all, "32:50/吴京 21:50/吴京 2:50/吴京 1:50/吴京 5:50/吴京", "吴京:100×5"},
		{"演员的作品数只算搜索范围内的", "吴京", []int64{1, 2}, "21:50/吴京 2:50/吴京 1:50/吴京 5:50/吴京", "吴京:100×4"},
		{"标题与演员同时命中时取分数高的那个", "刘", all, "6:45/刘德华 2:45/刘德华", "刘德华:90×2"},
		{"英文人名的部分输入", "hathaw", all, "3:35/Anne Hathaway", "Anne Hathaway:70×1"},
		{"错别字：没有精确命中时放宽", "流浪弟球", all, "2:20 1:20", ""},
		{"错别字：拼错的英文", "intersteller", all, "3:20@Interstellar", ""},
		{"错别字：人名", "刘得华", all, "6:10/刘德华 2:10/刘德华", "刘德华:20×2"},
		{"有精确命中时不再放宽", "三体", all, "21:100", ""},
		{"不在范围内的分类搜不到", "私藏", []int64{1, 2}, "", ""},
		{"不在范围内的分类里的演员也搜不到", "私藏演员", []int64{1, 2}, "", ""},
		{"范围内可以搜到", "私藏", all, "32:90 31:45/私藏演员", "私藏演员:90×1"},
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

// 主人确认过的顺序（2026-11-26）：输入一个字母时，片名本身是英文、以它开头的排最前，
// 其次是中文片名按拼音以它开头的，英文只是原名的排在后面。
func TestLatinTitleBeforePinyinBeforeOriginal(t *testing.T) {
	x := New()
	x.Replace(1, []Doc{
		{ID: 1, Kind: "movie", Title: "追云的人", Original: "Cloud Chasers", Rating: 9.9},
		{ID: 2, Kind: "movie", Title: "潮汐信号", Original: "Tidal Signal", Rating: 7.0},
		{ID: 3, Kind: "movie", Title: "Coco", Rating: 5.0},
		{ID: 4, Kind: "movie", Title: "冰川之下", Original: "Beneath the Ice", Rating: 9.8},
	})
	if items, _ := describe(x.Search("c", []int64{1})); items != "3:90 2:80 1:76@Cloud Chasers" {
		t.Errorf("Search(c) = [%s]", items)
	}
	if items, _ := describe(x.Search("co", []int64{1})); items != "3:90" {
		t.Errorf("Search(co) = [%s]", items)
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
	for _, query := range []string{"电影", "story", "演员 12", "mvoie stroy", "完全没有的内容", "d", "dybt", "dianying", "gs", "yy12"} {
		b.Run(query, func(b *testing.B) {
			for i := 0; i < b.N; i++ {
				x.Search(query, []int64{1})
			}
		})
	}
}
