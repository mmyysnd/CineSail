package library

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"hash/fnv"
	"sort"
	"strconv"
	"strings"

	"github.com/mmyysnd/CineSail/internal/httpx"
	"github.com/mmyysnd/CineSail/internal/media"
	"github.com/mmyysnd/CineSail/internal/scanner"
)

// 前台浏览用到的数量上限。
const (
	rowSize     = 20 // 首页每行
	topSize     = 10 // 片库高分
	topMinimum  = 5  // 有评分的条目不足这个数时不出"片库高分"
	heroSize    = 6  // 首页大图
	relatedSize = 12
	castSize    = 30
	cardGenres  = 3
	// DefaultPage 与 MaxPage 是分页列表的默认与最大条数。
	DefaultPage = 60
	MaxPage     = 200
)

// Art 是条目的图片地址（不含宽度参数），没有图的字段缺省。
type Art struct {
	Poster   string `json:"poster,omitempty"`
	Backdrop string `json:"backdrop,omitempty"`
	Thumb    string `json:"thumb,omitempty"`
}

// UserState 是登录用户在一个条目上的个人数据。
type UserState struct {
	Favorite     bool  `json:"favorite"`
	Played       bool  `json:"played"`
	PositionMs   int64 `json:"positionMs"`
	DurationMs   int64 `json:"durationMs"`
	LastPlayedAt int64 `json:"lastPlayedAt,omitempty"`
}

// SeriesRef 出现在季与分集上，指向所属剧集。
type SeriesRef struct {
	ID           int64  `json:"id"`
	Title        string `json:"title"`
	Season       int    `json:"season"`
	Episode      int    `json:"episode"`
	EpisodeTitle string `json:"episodeTitle,omitempty"`
}

// Card 是列表里的条目。
type Card struct {
	ID           int64      `json:"id"`
	Type         string     `json:"type"`
	LibraryID    int64      `json:"libraryId"`
	Title        string     `json:"title"`
	Year         int        `json:"year,omitempty"`
	Rating       float64    `json:"rating,omitempty"`
	RuntimeMs    int64      `json:"runtimeMs,omitempty"`
	SeasonCount  int        `json:"seasonCount,omitempty"`
	EpisodeCount int        `json:"episodeCount,omitempty"`
	Genres       []string   `json:"genres,omitempty"`
	Badges       []string   `json:"badges"`
	Art          Art        `json:"art"`
	Series       *SeriesRef `json:"series,omitempty"`
	User         *UserState `json:"user,omitempty"`
}

// HeroItem 是首页大图里的一项。
type HeroItem struct {
	Card
	Overview string `json:"overview,omitempty"`
	// Resume 是"播放"按钮指向的条目；没有可播放的内容时缺省。
	Resume *Resume `json:"resume,omitempty"`
}

// HomeRow 是首页的一行。
type HomeRow struct {
	Key     string `json:"key"`
	Kind    string `json:"kind"`
	Style   string `json:"style"`
	Library *Ref   `json:"library,omitempty"`
	Items   []Card `json:"items"`
}

// Home 是首页的全部内容。
type Home struct {
	Hero []HeroItem `json:"hero"`
	Rows []HomeRow  `json:"rows"`
}

// GenreCount 是分类页的一个筛选项。
type GenreCount struct {
	Name  string `json:"name"`
	Count int    `json:"count"`
}

// Info 是分类页的头部信息与可用筛选项。
type Info struct {
	Ref
	Total  int          `json:"total"`
	Genres []GenreCount `json:"genres"`
	HasUhd bool         `json:"hasUhd"`
}

// ItemsQuery 是分类内条目的筛选、排序与分页。
type ItemsQuery struct {
	Genre  string
	Uhd    bool
	Sort   string // added / year / rating / name
	Desc   bool
	Offset int
	Limit  int
}

// Page 是一页条目与符合条件的总数。
type Page struct {
	Items []Card `json:"items"`
	Total int    `json:"total"`
}

// Person 是演员或导演。
type Person struct {
	ID    int64  `json:"id"`
	Name  string `json:"name"`
	Role  string `json:"role,omitempty"`
	Image string `json:"image,omitempty"`
}

// Season 是剧集详情里的一季。
type Season struct {
	Number       int    `json:"number"`
	Title        string `json:"title"`
	EpisodeCount int    `json:"episodeCount"`
	Art          Art    `json:"art"`
}

// VideoInfo 是一个版本的画面规格。
type VideoInfo struct {
	Codec    string  `json:"codec"`
	Width    int     `json:"width"`
	Height   int     `json:"height"`
	HDR      string  `json:"hdr"`
	BitDepth int     `json:"bitDepth,omitempty"`
	FPS      float64 `json:"fps,omitempty"`
}

// AudioTrack 是一条音轨。
type AudioTrack struct {
	Index     int    `json:"index"`
	Codec     string `json:"codec"`
	Channels  int    `json:"channels"`
	Language  string `json:"language,omitempty"`
	Title     string `json:"title,omitempty"`
	IsDefault bool   `json:"isDefault"`
	Atmos     bool   `json:"atmos,omitempty"`
}

// SubtitleTrack 是一条字幕，内嵌与外挂合并在同一个列表里。
type SubtitleTrack struct {
	Ref       string `json:"ref"`
	Language  string `json:"language,omitempty"`
	Title     string `json:"title,omitempty"`
	Format    string `json:"format"`
	Text      bool   `json:"text"`
	IsDefault bool   `json:"isDefault"`
	Forced    bool   `json:"forced"`
	External  bool   `json:"external"`
}

// Version 是一个可播放的文件。响应里不含文件路径。
type Version struct {
	ID            int64           `json:"id"`
	Label         string          `json:"label"`
	ExplicitLabel bool            `json:"explicitLabel,omitempty"`
	PartNumber    int             `json:"partNumber,omitempty"`
	IsDefault     bool            `json:"isDefault"`
	Remote        bool            `json:"remote"`
	Probed        bool            `json:"probed"`
	Container     string          `json:"container,omitempty"`
	SizeBytes     int64           `json:"sizeBytes,omitempty"`
	DurationMs    int64           `json:"durationMs,omitempty"`
	Bitrate       int64           `json:"bitrate,omitempty"`
	Video         *VideoInfo      `json:"video,omitempty"`
	Audio         []AudioTrack    `json:"audio"`
	Subtitles     []SubtitleTrack `json:"subtitles"`
}

// Detail 是条目详情。
type Detail struct {
	Card
	OriginalTitle string    `json:"originalTitle,omitempty"`
	Overview      string    `json:"overview,omitempty"`
	Tagline       string    `json:"tagline,omitempty"`
	ContentRating string    `json:"contentRating,omitempty"`
	Premiered     string    `json:"premiered,omitempty"`
	Studios       []string  `json:"studios,omitempty"`
	Genres        []string  `json:"genres"`
	Cast          []Person  `json:"cast"`
	Directors     []Person  `json:"directors"`
	Seasons       []Season  `json:"seasons,omitempty"`
	Versions      []Version `json:"versions,omitempty"`
	// Resume 是"播放"按钮指向的条目与续播位置；Next 是分集的下一集。
	Resume *Resume  `json:"resume,omitempty"`
	Next   *NextRef `json:"next,omitempty"`
	// LastVersionID 与 LastSubtitle 是登录用户上次播放这个条目时记住的版本与字幕选择。
	LastVersionID int64  `json:"lastVersionId,omitempty"`
	LastSubtitle  string `json:"lastSubtitle,omitempty"`
	// Path 只对管理员给出。
	Path string `json:"path,omitempty"`
}

// Episode 是剧集某一季里的一集。
type Episode struct {
	ID         int64      `json:"id"`
	Season     int        `json:"season"`
	Episode    int        `json:"episode"`
	EpisodeEnd int        `json:"episodeEnd,omitempty"`
	Title      string     `json:"title"`
	Overview   string     `json:"overview,omitempty"`
	RuntimeMs  int64      `json:"runtimeMs,omitempty"`
	Premiered  string     `json:"premiered,omitempty"`
	Art        Art        `json:"art"`
	User       *UserState `json:"user,omitempty"`
}

func itemNotFound() error {
	return &httpx.APIError{Status: 404, Code: "not_found", Message: "item not found"}
}

func artURL(id int64, kind, version string) string {
	return "/api/images/items/" + itoa(id) + "/" + kind + "?v=" + version
}

// personImageURL 的版本参数取图片路径的散列：路径变了地址就变，又不把路径交给浏览器。
func personImageURL(id int64, source string) string {
	if source == "" {
		return ""
	}
	h := fnv.New32a()
	_, _ = h.Write([]byte(source))
	return "/api/images/people/" + itoa(id) + "?v=" + strconv.FormatUint(uint64(h.Sum32()), 36)
}

func idList(ids []int64) string {
	parts := make([]string, len(ids))
	for i, id := range ids {
		parts[i] = itoa(id)
	}
	return strings.Join(parts, ",")
}

// badgeSource 是算规格标签要用到的默认版本信息。
type badgeSource struct {
	hdr      string
	width    int
	height   int
	atmos    bool
	channels int
}

func (b badgeSource) badges() []string {
	return scanner.Badges(media.Info{HDR: b.hdr, Width: b.width, Height: b.height, AudioAtmos: b.atmos, AudioChannels: b.channels})
}

// cards 把一组条目 id 装配成卡片，保持传入的顺序。
// 不可见或已不存在的 id 被直接略过：这是所有列表共用的出口，可见性在这里再过一遍。
func (s *Service) cards(ctx context.Context, v Viewer, ids []int64) ([]Card, error) {
	if len(ids) == 0 {
		return []Card{}, nil
	}
	in := idList(ids)
	rows, err := s.Database.Read.QueryContext(ctx, `SELECT i.id,i.type,i.library_id,i.title,coalesce(i.year,0),coalesce(i.rating,0),coalesce(i.runtime_ms,0),i.season_count,i.child_count,
		coalesce(i.poster,'')<>'',coalesce(i.backdrop,'')<>'',coalesce(i.thumb,'')<>'',i.art_version,
		coalesce(i.series_id,0),coalesce(i.season_number,0),coalesce(i.episode_number,0),
		coalesce(sr.title,''),coalesce(sr.poster,'')<>'',coalesce(sr.backdrop,'')<>'',coalesce(sr.art_version,0)
		FROM items i LEFT JOIN items sr ON sr.id=i.series_id AND sr.missing_since IS NULL
		WHERE i.id IN (`+in+`) AND `+v.visible("i"))
	if err != nil {
		return nil, err
	}
	found := map[int64]*Card{}
	series := []int64{}
	for rows.Next() {
		var c Card
		var hasPoster, hasBackdrop, hasThumb, seriesPoster, seriesBackdrop bool
		var version, seriesID, seriesVersion int64
		var season, episode int
		var seriesTitle string
		if err = rows.Scan(&c.ID, &c.Type, &c.LibraryID, &c.Title, &c.Year, &c.Rating, &c.RuntimeMs, &c.SeasonCount, &c.EpisodeCount,
			&hasPoster, &hasBackdrop, &hasThumb, &version, &seriesID, &season, &episode, &seriesTitle, &seriesPoster, &seriesBackdrop, &seriesVersion); err != nil {
			break
		}
		c.Badges = []string{}
		own := itoa(version)
		if hasPoster {
			c.Art.Poster = artURL(c.ID, "poster", own)
		}
		if hasBackdrop {
			c.Art.Backdrop = artURL(c.ID, "backdrop", own)
		}
		if hasThumb {
			c.Art.Thumb = artURL(c.ID, "thumb", own)
		}
		switch c.Type {
		case "series":
			series = append(series, c.ID)
		case "season", "episode":
			c.SeasonCount = 0
			if c.Type == "episode" {
				c.EpisodeCount = 0
			}
			if seriesID > 0 && seriesTitle != "" {
				c.Series = &SeriesRef{ID: seriesID, Title: seriesTitle, Season: season, Episode: episode}
				if c.Type == "episode" {
					c.Series.EpisodeTitle = c.Title
				}
				shared := itoa(seriesVersion)
				if !hasPoster && seriesPoster {
					c.Art.Poster = artURL(seriesID, "poster", shared)
				}
				if seriesBackdrop {
					c.Art.Backdrop = artURL(seriesID, "backdrop", shared)
					// 分集没有自己的缩略图时，图片接口回退到剧集背景图；版本参数随剧集的图变化。
					if c.Type == "episode" && !hasThumb {
						c.Art.Thumb = artURL(c.ID, "thumb", "s"+shared)
					}
				}
			}
		default:
			c.SeasonCount, c.EpisodeCount = 0, 0
		}
		found[c.ID] = &c
	}
	_ = rows.Close()
	if err == nil {
		err = rows.Err()
	}
	if err != nil {
		return nil, err
	}
	if err = s.cardGenres(ctx, in, found); err != nil {
		return nil, err
	}
	if err = s.cardBadges(ctx, in, series, found); err != nil {
		return nil, err
	}
	if err = s.cardUserState(ctx, v, in, series, found); err != nil {
		return nil, err
	}
	result := make([]Card, 0, len(ids))
	seen := map[int64]bool{}
	for _, id := range ids {
		if c := found[id]; c != nil && !seen[id] {
			seen[id] = true
			result = append(result, *c)
		}
	}
	return result, nil
}

func (s *Service) cardGenres(ctx context.Context, in string, found map[int64]*Card) error {
	rows, err := s.Database.Read.QueryContext(ctx, `SELECT ig.item_id,g.name FROM item_genres ig JOIN genres g ON g.id=ig.genre_id WHERE ig.item_id IN (`+in+`) ORDER BY ig.item_id,ig.position,g.name`)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var name string
		if err = rows.Scan(&id, &name); err != nil {
			return err
		}
		if c := found[id]; c != nil && len(c.Genres) < cardGenres {
			c.Genres = append(c.Genres, name)
		}
	}
	return rows.Err()
}

// cardBadges 按默认版本算规格标签；剧集取第一集（特别篇排在最后）的默认版本。
func (s *Service) cardBadges(ctx context.Context, in string, series []int64, found map[int64]*Card) error {
	apply := func(query string) error {
		rows, err := s.Database.Read.QueryContext(ctx, query)
		if err != nil {
			return err
		}
		defer rows.Close()
		done := map[int64]bool{}
		for rows.Next() {
			var id int64
			var b badgeSource
			if err = rows.Scan(&id, &b.hdr, &b.width, &b.height, &b.atmos, &b.channels); err != nil {
				return err
			}
			if c := found[id]; c != nil && !done[id] {
				done[id] = true
				c.Badges = b.badges()
			}
		}
		return rows.Err()
	}
	if err := apply(`SELECT f.item_id,f.hdr,coalesce(f.width,0),coalesce(f.height,0),f.audio_atmos,coalesce(f.audio_channels,0) FROM media_files f
		WHERE f.item_id IN (` + in + `) AND f.missing_since IS NULL ORDER BY f.item_id,f.is_default DESC,f.id`); err != nil {
		return err
	}
	if len(series) == 0 {
		return nil
	}
	return apply(`SELECT e.series_id,f.hdr,coalesce(f.width,0),coalesce(f.height,0),f.audio_atmos,coalesce(f.audio_channels,0) FROM items e
		JOIN media_files f ON f.item_id=e.id AND f.missing_since IS NULL
		WHERE e.series_id IN (` + idList(series) + `) AND e.type='episode' AND e.missing_since IS NULL
		ORDER BY e.series_id,e.season_number=0,e.season_number,e.episode_number,f.is_default DESC,f.id`)
}

// cardUserState 只给登录用户附上个人数据。剧集与季的"已看"由其下全部分集得出。
func (s *Service) cardUserState(ctx context.Context, v Viewer, in string, series []int64, found map[int64]*Card) error {
	if v.UserID == 0 {
		return nil
	}
	for _, c := range found {
		c.User = &UserState{}
	}
	rows, err := s.Database.Read.QueryContext(ctx, `SELECT item_id,favorite,played,position_ms,duration_ms,coalesce(last_played_at,0) FROM user_data WHERE user_id=? AND item_id IN (`+in+`)`, v.UserID)
	if err != nil {
		return err
	}
	for rows.Next() {
		var id int64
		var u UserState
		if err = rows.Scan(&id, &u.Favorite, &u.Played, &u.PositionMs, &u.DurationMs, &u.LastPlayedAt); err != nil {
			break
		}
		if c := found[id]; c != nil {
			*c.User = u
		}
	}
	_ = rows.Close()
	if err == nil {
		err = rows.Err()
	}
	if err != nil {
		return err
	}
	seasons := []int64{}
	for id, c := range found {
		if c.Type == "season" {
			seasons = append(seasons, id)
		}
	}
	for column, ids := range map[string][]int64{"e.series_id": series, "e.parent_id": seasons} {
		if len(ids) == 0 {
			continue
		}
		played, err := s.groupPlayed(ctx, v.UserID, column, idList(ids))
		if err != nil {
			return err
		}
		for id, all := range played {
			if c := found[id]; c != nil {
				c.User.Played = all
			}
		}
	}
	return nil
}

// groupPlayed 按剧集或季汇总：其下可见的分集是否全部看完。column 是 e.series_id 或 e.parent_id。
func (s *Service) groupPlayed(ctx context.Context, userID int64, column, in string) (map[int64]bool, error) {
	rows, err := s.Database.Read.QueryContext(ctx, `SELECT `+column+`,count(*),coalesce(sum(u.played),0) FROM items e
		LEFT JOIN user_data u ON u.item_id=e.id AND u.user_id=?
		WHERE `+column+` IN (`+in+`) AND e.type='episode' AND e.missing_since IS NULL GROUP BY `+column, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := map[int64]bool{}
	for rows.Next() {
		var id int64
		var total, played int
		if err = rows.Scan(&id, &total, &played); err != nil {
			return nil, err
		}
		result[id] = total > 0 && played == total
	}
	return result, rows.Err()
}

type scored struct {
	id    int64
	score float64
}

// pick 在一个分类里按 column 从高到低取前几个顶层条目。extra 是附加条件（以 " AND " 开头）。
func (s *Service) pick(ctx context.Context, v Viewer, lib Ref, column, extra string, limit int) ([]scored, error) {
	rows, err := s.Database.Read.QueryContext(ctx, `SELECT i.id,`+column+` FROM items i WHERE `+v.visible("i")+` AND i.library_id=? AND i.type=?`+extra+
		` ORDER BY `+column+` DESC,i.id DESC LIMIT ?`, lib.ID, lib.Kind, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []scored{}
	for rows.Next() {
		var item scored
		if err = rows.Scan(&item.id, &item.score); err != nil {
			return nil, err
		}
		result = append(result, item)
	}
	return result, rows.Err()
}

func sortScored(items []scored) {
	sort.SliceStable(items, func(a, b int) bool {
		if items[a].score != items[b].score {
			return items[a].score > items[b].score
		}
		return items[a].id > items[b].id
	})
}

func scoredIDs(items []scored, limit int) []int64 {
	if len(items) > limit {
		items = items[:limit]
	}
	ids := make([]int64, len(items))
	for i, item := range items {
		ids[i] = item.id
	}
	return ids
}

// Home 返回首页的大图与各行。行的顺序：继续观看（仅登录用户）、最近添加、各个电影与剧集分类、片库高分、普通视频分类；空行不返回。
func (s *Service) Home(ctx context.Context, v Viewer) (Home, error) {
	const hasRating = " AND i.rating IS NOT NULL AND i.rating>0"
	const hasBackdrop = " AND coalesce(i.backdrop,'')<>''"
	latest := map[int64][]int64{}
	var recent, top, heroRecent, heroTop []scored
	for _, lib := range v.Libraries {
		newest, err := s.pick(ctx, v, lib, "i.added_at", "", rowSize)
		if err != nil {
			return Home{}, err
		}
		latest[lib.ID] = scoredIDs(newest, rowSize)
		if lib.Kind == "video" {
			continue
		}
		recent = append(recent, newest...)
		for _, part := range []struct {
			into   *[]scored
			column string
			extra  string
			limit  int
		}{
			{&top, "i.rating", hasRating, topSize},
			{&heroRecent, "i.added_at", hasBackdrop, heroSize},
			{&heroTop, "i.rating", hasRating + hasBackdrop, heroSize},
		} {
			found, err := s.pick(ctx, v, lib, part.column, part.extra, part.limit)
			if err != nil {
				return Home{}, err
			}
			*part.into = append(*part.into, found...)
		}
	}
	for _, list := range [][]scored{recent, top, heroRecent, heroTop} {
		sortScored(list)
	}
	recentIDs := scoredIDs(recent, rowSize)
	topIDs := []int64{}
	if len(top) >= topMinimum {
		topIDs = scoredIDs(top, topSize)
	}
	// 大图：最近入库的与评分最高的交替取，去掉重复。
	heroIDs := []int64{}
	picked := map[int64]bool{}
	for i := 0; len(heroIDs) < heroSize && (i < len(heroRecent) || i < len(heroTop)); i++ {
		for _, list := range [][]scored{heroRecent, heroTop} {
			if i < len(list) && !picked[list[i].id] && len(heroIDs) < heroSize {
				picked[list[i].id] = true
				heroIDs = append(heroIDs, list[i].id)
			}
		}
	}

	resumeIDs, err := s.resumeIDs(ctx, v)
	if err != nil {
		return Home{}, err
	}
	all := append(append(append(append([]int64{}, recentIDs...), topIDs...), heroIDs...), resumeIDs...)
	for _, ids := range latest {
		all = append(all, ids...)
	}
	cards, err := s.cards(ctx, v, all)
	if err != nil {
		return Home{}, err
	}
	byID := map[int64]Card{}
	for _, c := range cards {
		byID[c.ID] = c
	}
	take := func(ids []int64) []Card {
		items := make([]Card, 0, len(ids))
		for _, id := range ids {
			if c, ok := byID[id]; ok {
				items = append(items, c)
			}
		}
		return items
	}

	home := Home{Hero: []HeroItem{}, Rows: []HomeRow{}}
	overviews, err := s.overviews(ctx, v, heroIDs)
	if err != nil {
		return Home{}, err
	}
	for _, c := range take(heroIDs) {
		resume, err := s.resumeFor(ctx, v, c)
		if err != nil {
			return Home{}, err
		}
		home.Hero = append(home.Hero, HeroItem{Card: c, Overview: overviews[c.ID], Resume: resume})
	}
	add := func(row HomeRow) {
		if len(row.Items) > 0 {
			home.Rows = append(home.Rows, row)
		}
	}
	add(HomeRow{Key: "resume", Kind: "resume", Style: "wide", Items: take(resumeIDs)})
	add(HomeRow{Key: "recent", Kind: "recent", Style: "poster", Items: take(recentIDs)})
	libraryRow := func(lib Ref, style string) {
		ref := lib
		add(HomeRow{Key: "library:" + itoa(lib.ID), Kind: "library", Style: style, Library: &ref, Items: take(latest[lib.ID])})
	}
	for _, lib := range v.Libraries {
		if lib.Kind != "video" {
			libraryRow(lib, "poster")
		}
	}
	add(HomeRow{Key: "top", Kind: "top", Style: "ranked", Items: take(topIDs)})
	for _, lib := range v.Libraries {
		if lib.Kind == "video" {
			libraryRow(lib, "wide")
		}
	}
	return home, nil
}

func (s *Service) overviews(ctx context.Context, v Viewer, ids []int64) (map[int64]string, error) {
	result := map[int64]string{}
	if len(ids) == 0 {
		return result, nil
	}
	rows, err := s.Database.Read.QueryContext(ctx, `SELECT i.id,coalesce(i.overview,'') FROM items i WHERE i.id IN (`+idList(ids)+`) AND `+v.visible("i"))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var text string
		if err = rows.Scan(&id, &text); err != nil {
			return nil, err
		}
		result[id] = text
	}
	return result, rows.Err()
}

// LibraryInfo 返回分类页的头部信息。分类不可见与不存在一样是 404。
func (s *Service) LibraryInfo(ctx context.Context, v Viewer, id int64) (Info, error) {
	lib, ok := v.Library(id)
	if !ok {
		return Info{}, notFoundError()
	}
	info := Info{Ref: lib, Genres: []GenreCount{}}
	top := `FROM items i WHERE ` + v.visible("i") + ` AND i.library_id=? AND i.type=?`
	if err := s.Database.Read.QueryRowContext(ctx, `SELECT count(*) `+top, lib.ID, lib.Kind).Scan(&info.Total); err != nil {
		return Info{}, err
	}
	if err := s.Database.Read.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 `+top+` AND i.is_uhd=1)`, lib.ID, lib.Kind).Scan(&info.HasUhd); err != nil {
		return Info{}, err
	}
	rows, err := s.Database.Read.QueryContext(ctx, `SELECT g.name,count(*) FROM items i JOIN item_genres ig ON ig.item_id=i.id JOIN genres g ON g.id=ig.genre_id
		WHERE `+v.visible("i")+` AND i.library_id=? AND i.type=? GROUP BY g.id ORDER BY count(*) DESC,g.name`, lib.ID, lib.Kind)
	if err != nil {
		return Info{}, err
	}
	defer rows.Close()
	for rows.Next() {
		var genre GenreCount
		if err = rows.Scan(&genre.Name, &genre.Count); err != nil {
			return Info{}, err
		}
		info.Genres = append(info.Genres, genre)
	}
	return info, rows.Err()
}

// itemOrders 把排序方式对应到 SQL。没有年份、评分的条目始终排在最后；相同的再按入库时间倒序。
var itemOrders = map[string]string{
	"added":  "i.added_at %s,i.id %s",
	"year":   "i.year IS NULL,i.year %s,i.added_at DESC,i.id %s",
	"rating": "i.rating IS NULL,i.rating %s,i.added_at DESC,i.id %s",
	"name":   "i.sort_title %s,i.id %s",
}

// Items 返回分类内的一页条目。
func (s *Service) Items(ctx context.Context, v Viewer, id int64, q ItemsQuery) (Page, error) {
	lib, ok := v.Library(id)
	if !ok {
		return Page{}, notFoundError()
	}
	order, ok := itemOrders[q.Sort]
	if !ok {
		return Page{}, &httpx.APIError{Status: 400, Code: "bad_request", Message: "invalid sort"}
	}
	direction := "ASC"
	if q.Desc {
		direction = "DESC"
	}
	order = strings.ReplaceAll(order, "%s", direction)
	from := `FROM items i`
	where := ` WHERE ` + v.visible("i") + ` AND i.library_id=? AND i.type=?`
	args := []any{lib.ID, lib.Kind}
	if q.Genre != "" {
		from += ` JOIN item_genres ig ON ig.item_id=i.id JOIN genres g ON g.id=ig.genre_id`
		where += ` AND g.name=?`
		args = append(args, q.Genre)
	}
	if q.Uhd {
		where += ` AND i.is_uhd=1`
	}
	page := Page{Items: []Card{}}
	if err := s.Database.Read.QueryRowContext(ctx, `SELECT count(*) `+from+where, args...).Scan(&page.Total); err != nil {
		return Page{}, err
	}
	if page.Total == 0 || q.Offset >= page.Total {
		return page, nil
	}
	rows, err := s.Database.Read.QueryContext(ctx, `SELECT i.id `+from+where+` ORDER BY `+order+` LIMIT ? OFFSET ?`, append(args, q.Limit, q.Offset)...)
	if err != nil {
		return Page{}, err
	}
	ids := []int64{}
	for rows.Next() {
		var itemID int64
		if err = rows.Scan(&itemID); err != nil {
			break
		}
		ids = append(ids, itemID)
	}
	_ = rows.Close()
	if err == nil {
		err = rows.Err()
	}
	if err != nil {
		return Page{}, err
	}
	page.Items, err = s.cards(ctx, v, ids)
	return page, err
}

// card 取一个可见条目的卡片；不可见与不存在一样是 404。
func (s *Service) card(ctx context.Context, v Viewer, id int64) (Card, error) {
	cards, err := s.cards(ctx, v, []int64{id})
	if err != nil {
		return Card{}, err
	}
	if len(cards) == 0 {
		return Card{}, itemNotFound()
	}
	return cards[0], nil
}

// Detail 返回条目详情。季与分集也可以查询，响应里的 series 指向所属剧集。
func (s *Service) Detail(ctx context.Context, v Viewer, id int64) (Detail, error) {
	card, err := s.card(ctx, v, id)
	if err != nil {
		return Detail{}, err
	}
	d := Detail{Card: card, Genres: []string{}, Cast: []Person{}, Directors: []Person{}}
	var studios, path string
	err = s.Database.Read.QueryRowContext(ctx, `SELECT coalesce(i.original_title,''),coalesce(i.overview,''),coalesce(i.tagline,''),coalesce(i.content_rating,''),coalesce(i.premiered,''),coalesce(i.studios,''),i.path
		FROM items i WHERE i.id=? AND `+v.visible("i"), id).Scan(&d.OriginalTitle, &d.Overview, &d.Tagline, &d.ContentRating, &d.Premiered, &studios, &path)
	if errors.Is(err, sql.ErrNoRows) {
		return Detail{}, itemNotFound()
	}
	if err != nil {
		return Detail{}, err
	}
	if studios != "" {
		_ = json.Unmarshal([]byte(studios), &d.Studios)
	}
	if v.Admin {
		d.Path = path
	}
	if d.Genres, err = s.itemGenres(ctx, id); err != nil {
		return Detail{}, err
	}
	if d.Cast, d.Directors, err = s.credits(ctx, id); err != nil {
		return Detail{}, err
	}
	switch card.Type {
	case "series":
		if d.Seasons, err = s.seasons(ctx, v, id); err != nil {
			return Detail{}, err
		}
	case "movie", "episode", "video":
		if d.Versions, err = s.versions(ctx, id); err != nil {
			return Detail{}, err
		}
		if v.UserID != 0 && len(d.Versions) > 0 {
			if d.LastVersionID, d.LastSubtitle, err = s.lastPlaybackChoice(ctx, v.UserID, id, d.Versions); err != nil {
				return Detail{}, err
			}
		}
		if card.Type == "episode" {
			next, err := s.nextEpisode(ctx, v, id)
			if err != nil {
				return Detail{}, err
			}
			if next != nil {
				d.Next = &NextRef{ItemID: next.ItemID}
			}
		}
	}
	// 没有可播放的文件时不给播放指向，界面上也就没有播放按钮。
	if card.Type == "series" || len(d.Versions) > 0 {
		if d.Resume, err = s.resumeFor(ctx, v, card); err != nil {
			return Detail{}, err
		}
	}
	return d, nil
}

func (s *Service) itemGenres(ctx context.Context, id int64) ([]string, error) {
	rows, err := s.Database.Read.QueryContext(ctx, `SELECT g.name FROM item_genres ig JOIN genres g ON g.id=ig.genre_id WHERE ig.item_id=? ORDER BY ig.position,g.name`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	genres := []string{}
	for rows.Next() {
		var name string
		if err = rows.Scan(&name); err != nil {
			return nil, err
		}
		genres = append(genres, name)
	}
	return genres, rows.Err()
}

func (s *Service) credits(ctx context.Context, id int64) (cast, directors []Person, err error) {
	cast, directors = []Person{}, []Person{}
	rows, err := s.Database.Read.QueryContext(ctx, `SELECT p.id,p.name,coalesce(c.role,''),coalesce(p.image,''),c.kind FROM credits c JOIN people p ON p.id=c.person_id
		WHERE c.item_id=? AND c.kind IN ('actor','director') ORDER BY c.position,p.id`, id)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var p Person
		var image, kind string
		if err = rows.Scan(&p.ID, &p.Name, &p.Role, &image, &kind); err != nil {
			return nil, nil, err
		}
		p.Image = personImageURL(p.ID, image)
		if kind == "director" {
			p.Role = ""
			directors = append(directors, p)
		} else if len(cast) < castSize {
			cast = append(cast, p)
		}
	}
	return cast, directors, rows.Err()
}

// seasons 列出剧集里还有分集的季，特别篇（第 0 季）排在最后。
func (s *Service) seasons(ctx context.Context, v Viewer, seriesID int64) ([]Season, error) {
	rows, err := s.Database.Read.QueryContext(ctx, `SELECT i.id,coalesce(i.season_number,0),i.title,i.child_count,coalesce(i.poster,'')<>'',i.art_version FROM items i
		WHERE i.series_id=? AND i.type='season' AND i.child_count>0 AND `+v.visible("i")+` ORDER BY i.season_number=0,i.season_number`, seriesID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	seasons := []Season{}
	for rows.Next() {
		var season Season
		var id, version int64
		var hasPoster bool
		if err = rows.Scan(&id, &season.Number, &season.Title, &season.EpisodeCount, &hasPoster, &version); err != nil {
			return nil, err
		}
		if hasPoster {
			season.Art.Poster = artURL(id, "poster", itoa(version))
		}
		seasons = append(seasons, season)
	}
	return seasons, rows.Err()
}

// versions 列出条目可播放的文件，按分段号、声明清晰度和通用自然排序固定排列，
// 不随探测后的分辨率、码率或播放先后变化。
func (s *Service) versions(ctx context.Context, itemID int64) ([]Version, error) {
	rows, err := s.Database.Read.QueryContext(ctx, `SELECT f.id,f.path,coalesce(f.version_label,''),f.version_explicit,coalesce(f.part_number,0),f.is_default,f.is_strm,coalesce(f.target_kind,''),f.probed_at IS NOT NULL,
		coalesce(f.container,''),f.size,coalesce(f.target_size,0),coalesce(f.duration_ms,0),coalesce(f.bitrate,0),coalesce(f.video_codec,''),coalesce(f.width,0),coalesce(f.height,0),f.hdr,
		coalesce(f.bit_depth,0),coalesce(f.fps,0),coalesce(f.streams,'')
		FROM media_files f WHERE f.item_id=? AND f.missing_since IS NULL
		ORDER BY f.id`, itemID)
	if err != nil {
		return nil, err
	}
	type versionRow struct {
		version Version
		path    string
	}
	list := []versionRow{}
	for rows.Next() {
		var ver Version
		var path string
		var strm bool
		var targetKind, streams string
		var size, targetSize int64
		video := VideoInfo{}
		if err = rows.Scan(&ver.ID, &path, &ver.Label, &ver.ExplicitLabel, &ver.PartNumber, &ver.IsDefault, &strm, &targetKind, &ver.Probed, &ver.Container, &size, &targetSize, &ver.DurationMs, &ver.Bitrate,
			&video.Codec, &video.Width, &video.Height, &video.HDR, &video.BitDepth, &video.FPS, &streams); err != nil {
			break
		}
		ver.Remote = strm && targetKind != "local"
		// .strm 文件自身只有几十个字节：指向本机文件时取目标的大小，指向网络地址时不给大小。
		if !strm {
			ver.SizeBytes = size
		} else if !ver.Remote {
			ver.SizeBytes = targetSize
		}
		if video.Codec != "" {
			ver.Video = &video
		}
		ver.Audio, ver.Subtitles = []AudioTrack{}, []SubtitleTrack{}
		if streams != "" {
			var parsed []media.Stream
			if json.Unmarshal([]byte(streams), &parsed) == nil {
				for _, stream := range parsed {
					switch stream.Type {
					case "audio":
						ver.Audio = append(ver.Audio, AudioTrack{Index: stream.Index, Codec: stream.Codec, Channels: stream.Channels, Language: stream.Language, Title: stream.Title, IsDefault: stream.Default, Atmos: stream.Atmos})
					case "subtitle":
						ver.Subtitles = append(ver.Subtitles, SubtitleTrack{Ref: "e:" + strconv.Itoa(stream.Index), Language: stream.Language, Title: stream.Title, Format: stream.Codec, Text: stream.Text, IsDefault: stream.Default, Forced: stream.Forced})
					}
				}
			}
		}
		list = append(list, versionRow{version: ver, path: path})
	}
	_ = rows.Close()
	if err == nil {
		err = rows.Err()
	}
	if err != nil {
		return nil, err
	}
	scanner.SortVersions(list, func(r versionRow) scanner.VersionSortKey {
		return scanner.VersionSortKey{ID: r.version.ID, Path: r.path, Label: r.version.Label, PartNumber: r.version.PartNumber}
	})
	versions := make([]Version, len(list))
	for i := range list {
		versions[i] = list[i].version
	}
	for i := range versions {
		external, err := s.Database.Read.QueryContext(ctx, `SELECT id,format,coalesce(language,''),coalesce(title,''),is_default,is_forced FROM subtitles WHERE media_file_id=? ORDER BY is_default DESC,id`, versions[i].ID)
		if err != nil {
			return nil, err
		}
		for external.Next() {
			var id int64
			track := SubtitleTrack{Text: true, External: true}
			if err = external.Scan(&id, &track.Format, &track.Language, &track.Title, &track.IsDefault, &track.Forced); err != nil {
				break
			}
			track.Ref = "x:" + itoa(id)
			versions[i].Subtitles = append(versions[i].Subtitles, track)
		}
		_ = external.Close()
		if err == nil {
			err = external.Err()
		}
		if err != nil {
			return nil, err
		}
	}
	return versions, nil
}

// lastPlaybackChoice 取出登录用户上次播放该条目时记住的版本与字幕；版本或字幕已不存在时忽略无效部分。
func (s *Service) lastPlaybackChoice(ctx context.Context, userID, itemID int64, versions []Version) (int64, string, error) {
	var fileID sql.NullInt64
	var subRef sql.NullString
	err := s.Database.Read.QueryRowContext(ctx, `SELECT media_file_id,subtitle_ref FROM user_data WHERE user_id=? AND item_id=?`, userID, itemID).Scan(&fileID, &subRef)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, "", nil
	}
	if err != nil {
		return 0, "", err
	}
	var lastVersion *Version
	if fileID.Valid {
		for i := range versions {
			if versions[i].ID == fileID.Int64 {
				lastVersion = &versions[i]
				break
			}
		}
	}
	var versionID int64
	if lastVersion != nil {
		versionID = lastVersion.ID
	}
	if !subRef.Valid || subRef.String == "" {
		return versionID, "", nil
	}
	if subRef.String == "off" {
		return versionID, "off", nil
	}
	if lastVersion != nil {
		for _, track := range lastVersion.Subtitles {
			if track.Ref == subRef.String {
				return versionID, subRef.String, nil
			}
		}
	}
	return versionID, "", nil
}

// Episodes 返回剧集某一季的分集。season 为负数时取第一季（没有正片季时取特别篇）。
func (s *Service) Episodes(ctx context.Context, v Viewer, seriesID int64, season int) ([]Episode, error) {
	card, err := s.card(ctx, v, seriesID)
	if err != nil {
		return nil, err
	}
	if card.Type != "series" {
		return nil, itemNotFound()
	}
	if season < 0 {
		seasons, err := s.seasons(ctx, v, seriesID)
		if err != nil {
			return nil, err
		}
		if len(seasons) == 0 {
			return []Episode{}, nil
		}
		season = seasons[0].Number
	}
	rows, err := s.Database.Read.QueryContext(ctx, `SELECT i.id,coalesce(i.episode_number,0),coalesce(i.episode_end,0),i.title,coalesce(i.overview,''),coalesce(i.runtime_ms,0),coalesce(i.premiered,''),
		coalesce(i.thumb,'')<>'',i.art_version FROM items i
		WHERE i.series_id=? AND i.type='episode' AND i.season_number=? AND `+v.visible("i")+` ORDER BY i.episode_number,i.id`, seriesID, season)
	if err != nil {
		return nil, err
	}
	episodes := []Episode{}
	ids := []int64{}
	for rows.Next() {
		ep := Episode{Season: season}
		var hasThumb bool
		var version int64
		if err = rows.Scan(&ep.ID, &ep.Episode, &ep.EpisodeEnd, &ep.Title, &ep.Overview, &ep.RuntimeMs, &ep.Premiered, &hasThumb, &version); err != nil {
			break
		}
		if hasThumb {
			ep.Art.Thumb = artURL(ep.ID, "thumb", itoa(version))
		} else if card.Art.Backdrop != "" {
			ep.Art.Thumb = artURL(ep.ID, "thumb", "s"+versionOf(card.Art.Backdrop))
		}
		episodes = append(episodes, ep)
		ids = append(ids, ep.ID)
	}
	_ = rows.Close()
	if err == nil {
		err = rows.Err()
	}
	if err != nil || v.UserID == 0 || len(ids) == 0 {
		return episodes, err
	}
	states := map[int64]UserState{}
	userRows, err := s.Database.Read.QueryContext(ctx, `SELECT item_id,favorite,played,position_ms,duration_ms,coalesce(last_played_at,0) FROM user_data WHERE user_id=? AND item_id IN (`+idList(ids)+`)`, v.UserID)
	if err != nil {
		return nil, err
	}
	defer userRows.Close()
	for userRows.Next() {
		var id int64
		var u UserState
		if err = userRows.Scan(&id, &u.Favorite, &u.Played, &u.PositionMs, &u.DurationMs, &u.LastPlayedAt); err != nil {
			return nil, err
		}
		states[id] = u
	}
	for i := range episodes {
		state := states[episodes[i].ID]
		episodes[i].User = &state
	}
	return episodes, userRows.Err()
}

// versionOf 取图片地址里的版本参数。
func versionOf(url string) string {
	if at := strings.LastIndex(url, "?v="); at >= 0 {
		return url[at+3:]
	}
	return "0"
}

// Related 返回相关推荐：同一种形态、类型有重合的可见条目，重合多的在前。季与分集没有相关推荐。
func (s *Service) Related(ctx context.Context, v Viewer, id int64) ([]Card, error) {
	card, err := s.card(ctx, v, id)
	if err != nil {
		return nil, err
	}
	if card.Type != "movie" && card.Type != "series" && card.Type != "video" {
		return []Card{}, nil
	}
	rows, err := s.Database.Read.QueryContext(ctx, `SELECT i.id FROM item_genres mine
		JOIN item_genres other ON other.genre_id=mine.genre_id AND other.item_id<>mine.item_id
		JOIN items i ON i.id=other.item_id
		WHERE mine.item_id=? AND i.type=? AND `+v.visible("i")+`
		GROUP BY i.id ORDER BY count(*) DESC,i.rating DESC,i.added_at DESC,i.id DESC LIMIT ?`, id, card.Type, relatedSize)
	if err != nil {
		return nil, err
	}
	ids := []int64{}
	for rows.Next() {
		var itemID int64
		if err = rows.Scan(&itemID); err != nil {
			break
		}
		ids = append(ids, itemID)
	}
	_ = rows.Close()
	if err == nil {
		err = rows.Err()
	}
	if err != nil {
		return nil, err
	}
	return s.cards(ctx, v, ids)
}

// ItemImage 返回条目某种图片的来源文件与版本号；条目不可见、没有这种图都按不存在处理。
// 分集没有自己的缩略图时回退到所属剧集的背景图。
func (s *Service) ItemImage(ctx context.Context, v Viewer, id int64, kind string) (string, int64, error) {
	if kind != "poster" && kind != "backdrop" && kind != "thumb" {
		return "", 0, itemNotFound()
	}
	var version, seriesID int64
	var itemType, source string
	err := s.Database.Read.QueryRowContext(ctx, `SELECT coalesce(i.`+kind+`,''),i.art_version,coalesce(i.series_id,0),i.type FROM items i WHERE i.id=? AND `+v.visible("i"), id).Scan(&source, &version, &seriesID, &itemType)
	if errors.Is(err, sql.ErrNoRows) {
		return "", 0, itemNotFound()
	}
	if err != nil {
		return "", 0, err
	}
	if source == "" && kind == "thumb" && itemType == "episode" && seriesID > 0 {
		err = s.Database.Read.QueryRowContext(ctx, `SELECT coalesce(i.backdrop,''),i.art_version FROM items i WHERE i.id=? AND `+v.visible("i"), seriesID).Scan(&source, &version)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return "", 0, err
		}
	}
	if source == "" {
		return "", 0, itemNotFound()
	}
	return source, version, nil
}

// PersonImage 返回人物头像的来源文件。只有当这个人出现在访问者可见的条目里时才给出。
func (s *Service) PersonImage(ctx context.Context, v Viewer, id int64) (string, error) {
	var source string
	err := s.Database.Read.QueryRowContext(ctx, `SELECT coalesce(p.image,'') FROM people p WHERE p.id=? AND EXISTS(
		SELECT 1 FROM credits c JOIN items i ON i.id=c.item_id WHERE c.person_id=p.id AND `+v.visible("i")+`)`, id).Scan(&source)
	if errors.Is(err, sql.ErrNoRows) || err == nil && source == "" {
		return "", itemNotFound()
	}
	return source, err
}
