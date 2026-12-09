package library

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"sort"
	"strconv"
	"time"

	"github.com/mmyysnd/CineSail/internal/media"
	"github.com/mmyysnd/CineSail/internal/scanner"
)

// PlayFile 是一个可播放文件的全部信息。它带着文件路径与远端地址，只在服务端使用，不直接输出给浏览器。
type PlayFile struct {
	ID          int64
	Label       string
	PartNumber  int
	IsDefault   bool
	Path        string
	IsStrm      bool
	Target      string
	TargetKind  string
	Container   string
	DurationMs  int64
	Bitrate     int64
	Width       int
	Height      int
	VideoCodec  string
	AudioCodec  string
	Channels    int
	FPS         float64
	BitDepth    int
	HDR         string
	Probed      bool
	Fingerprint string
	Streams     []media.Stream
	Subtitles   []PlaySubtitle
}

// PlaySubtitle 是一条外挂字幕。
type PlaySubtitle struct {
	ID        int64
	Path      string
	Format    string
	Language  string
	Title     string
	IsDefault bool
	Forced    bool
}

// PlayNext 指向下一集。
type PlayNext struct {
	ItemID  int64
	Season  int
	Episode int
	Title   string
}

// PlayItem 是开始播放一个条目所需的全部资料：条目本身、它的文件、访问者上次的选择与下一集。
type PlayItem struct {
	Card  Card
	Files []PlayFile
	// 以下是访问者上次播放留下的记录；访客没有。
	PositionMs  int64
	LastFileID  int64
	LastAudio   int // -1 表示没有记录
	LastSubRef  string
	NextEpisode *PlayNext
	// ExternalIDs 是条目在各资料站的编号（给浏览器端插件用），没有时为空表。
	ExternalIDs map[string]string
}

// PlayItem 取出一个可见的电影、分集或普通视频的播放资料。不可见与不存在一样是 404；
// 剧集与季不能直接播放，同样按不存在处理。
func (s *Service) PlayItem(ctx context.Context, v Viewer, id int64) (PlayItem, error) {
	card, err := s.card(ctx, v, id)
	if err != nil {
		return PlayItem{}, err
	}
	if card.Type != "movie" && card.Type != "episode" && card.Type != "video" {
		return PlayItem{}, itemNotFound()
	}
	item := PlayItem{Card: card, LastAudio: -1, ExternalIDs: map[string]string{}}
	var externalIDs string
	if err = s.Database.Read.QueryRowContext(ctx, "SELECT coalesce(external_ids,'') FROM items WHERE id=?", id).Scan(&externalIDs); err == nil && externalIDs != "" {
		_ = json.Unmarshal([]byte(externalIDs), &item.ExternalIDs)
		if item.ExternalIDs == nil {
			item.ExternalIDs = map[string]string{}
		}
	}
	if item.Files, err = s.loadPlayFiles(ctx, v, id); err != nil {
		return PlayItem{}, err
	}
	if err = s.loadPlaySubtitles(ctx, item.Files); err != nil {
		return PlayItem{}, err
	}
	if v.UserID != 0 {
		var file, audio sql.NullInt64
		var sub sql.NullString
		err = s.Database.Read.QueryRowContext(ctx, `SELECT position_ms,media_file_id,audio_index,subtitle_ref FROM user_data WHERE user_id=? AND item_id=?`, v.UserID, id).Scan(&item.PositionMs, &file, &audio, &sub)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return PlayItem{}, err
		}
		item.LastFileID, item.LastSubRef = file.Int64, sub.String
		if audio.Valid {
			item.LastAudio = int(audio.Int64)
		}
	}
	if card.Type == "episode" && card.Series != nil {
		if item.NextEpisode, err = s.nextEpisode(ctx, v, id); err != nil {
			return PlayItem{}, err
		}
	}
	return item, nil
}

func (s *Service) loadPlayFiles(ctx context.Context, v Viewer, itemID int64) ([]PlayFile, error) {
	rows, err := s.Database.Read.QueryContext(ctx, `SELECT f.id,coalesce(f.version_label,''),coalesce(f.part_number,0),f.is_default,f.path,f.is_strm,coalesce(f.target,''),coalesce(f.target_kind,''),
		coalesce(f.container,''),coalesce(f.duration_ms,0),coalesce(f.bitrate,0),coalesce(f.width,0),coalesce(f.height,0),coalesce(f.video_codec,''),coalesce(f.bit_depth,0),f.hdr,
		f.probed_at IS NOT NULL AND f.probe_error IS NULL,f.fingerprint,coalesce(f.streams,''),coalesce(f.audio_codec,''),coalesce(f.audio_channels,0),coalesce(f.fps,0)
		FROM media_files f JOIN items i ON i.id=f.item_id WHERE f.item_id=? AND f.missing_since IS NULL AND `+v.visible("i")+`
		ORDER BY f.id`, itemID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var files []PlayFile
	for rows.Next() {
		var f PlayFile
		var streams string
		if err = rows.Scan(&f.ID, &f.Label, &f.PartNumber, &f.IsDefault, &f.Path, &f.IsStrm, &f.Target, &f.TargetKind, &f.Container, &f.DurationMs, &f.Bitrate, &f.Width, &f.Height,
			&f.VideoCodec, &f.BitDepth, &f.HDR, &f.Probed, &f.Fingerprint, &streams, &f.AudioCodec, &f.Channels, &f.FPS); err != nil {
			return nil, err
		}
		if streams != "" {
			_ = json.Unmarshal([]byte(streams), &f.Streams)
		}
		files = append(files, f)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	scanner.SortVersions(files, func(f PlayFile) scanner.VersionSortKey {
		return scanner.VersionSortKey{ID: f.ID, Path: f.Path, Label: f.Label, PartNumber: f.PartNumber}
	})
	return files, nil
}

func (s *Service) loadPlaySubtitles(ctx context.Context, files []PlayFile) error {
	if len(files) == 0 {
		return nil
	}
	ids := make([]int64, len(files))
	byID := make(map[int64]*PlayFile, len(files))
	for i := range files {
		ids[i] = files[i].ID
		byID[files[i].ID] = &files[i]
	}
	rows, err := s.Database.Read.QueryContext(ctx, `SELECT media_file_id,id,path,format,coalesce(language,''),coalesce(title,''),is_default,is_forced FROM subtitles WHERE media_file_id IN (`+idList(ids)+`) ORDER BY is_default DESC,id`)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var fileID int64
		var sub PlaySubtitle
		if err = rows.Scan(&fileID, &sub.ID, &sub.Path, &sub.Format, &sub.Language, &sub.Title, &sub.IsDefault, &sub.Forced); err != nil {
			return err
		}
		if file := byID[fileID]; file != nil {
			file.Subtitles = append(file.Subtitles, sub)
		}
	}
	return rows.Err()
}

// CanSee 报告条目此刻对访问者是否可见。播放会话在心跳时复查，分类被收回后流随即停止。
func (s *Service) CanSee(ctx context.Context, v Viewer, id int64) (bool, error) {
	var one int
	err := s.Database.Read.QueryRowContext(ctx, `SELECT 1 FROM items i WHERE i.id=? AND `+v.visible("i"), id).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return err == nil, err
}

// nextEpisode 按季号、集号取同一剧集里的下一集（跨季）。特别篇（第 0 季）不参与接续：
// 它后面没有下一集，也不会成为别的分集的下一集。
func (s *Service) nextEpisode(ctx context.Context, v Viewer, episodeID int64) (*PlayNext, error) {
	var seriesID int64
	var season, episode int
	err := s.Database.Read.QueryRowContext(ctx, `SELECT coalesce(i.series_id,0),coalesce(i.season_number,0),max(coalesce(i.episode_number,0),coalesce(i.episode_end,0)) FROM items i
		WHERE i.id=? AND i.type='episode' AND `+v.visible("i"), episodeID).Scan(&seriesID, &season, &episode)
	if errors.Is(err, sql.ErrNoRows) || err == nil && (seriesID == 0 || season <= 0) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	next := PlayNext{}
	err = s.Database.Read.QueryRowContext(ctx, `SELECT e.id,e.season_number,coalesce(e.episode_number,0),e.title FROM items e
		WHERE e.series_id=? AND e.type='episode' AND e.season_number>0 AND `+v.visible("e")+`
		AND EXISTS(SELECT 1 FROM media_files f WHERE f.item_id=e.id AND f.missing_since IS NULL)
		AND (e.season_number>? OR (e.season_number=? AND e.episode_number>?))
		ORDER BY e.season_number,e.episode_number,e.id LIMIT 1`, seriesID, season, season, episode).Scan(&next.ItemID, &next.Season, &next.Episode, &next.Title)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &next, nil
}

// EpisodeLabel 是分集在按钮与播放器里的简写，两种语言通用。
func EpisodeLabel(season, episode int) string {
	return "S" + strconv.Itoa(season) + " E" + strconv.Itoa(episode)
}

// Resume 指出"播放"按钮该播放哪个条目，以及从哪里继续。
type Resume struct {
	ItemID     int64  `json:"itemId"`
	PositionMs int64  `json:"positionMs"`
	DurationMs int64  `json:"durationMs"`
	Label      string `json:"label,omitempty"`
}

// NextRef 是分集详情里的下一集。
type NextRef struct {
	ItemID int64 `json:"itemId"`
}

// seriesPick 是一部剧集里"接着该看的那一集"，at 是据以排序的观看时间。
type seriesPick struct {
	episodeID int64
	at        int64
}

// episodeRow 是一条分集观看记录。
type episodeRow struct {
	id, seriesID, at int64
	position         int64
	played           bool
}

// pickEpisodes 从观看记录里为每部剧集挑出接着该看的那一集：最近一次观看是没看完的分集就取它；
// 最近一次是看完了的，取它之后的下一集；没有下一集时退回最近一次没看完的分集。rows 按观看时间从新到旧。
func (s *Service) pickEpisodes(ctx context.Context, v Viewer, rows []episodeRow) (map[int64]seriesPick, error) {
	picks := map[int64]seriesPick{}
	type state struct {
		progress, finished *episodeRow
	}
	states := map[int64]*state{}
	order := []int64{}
	for i := range rows {
		row := &rows[i]
		st := states[row.seriesID]
		if st == nil {
			st = &state{}
			states[row.seriesID] = st
			order = append(order, row.seriesID)
		}
		if row.position > 0 && st.progress == nil {
			st.progress = row
		} else if row.position == 0 && row.played && st.finished == nil {
			st.finished = row
		}
	}
	for _, seriesID := range order {
		st := states[seriesID]
		if st.finished != nil && (st.progress == nil || st.finished.at > st.progress.at) {
			next, err := s.nextEpisode(ctx, v, st.finished.id)
			if err != nil {
				return nil, err
			}
			if next != nil {
				picks[seriesID] = seriesPick{episodeID: next.ItemID, at: st.finished.at}
				continue
			}
		}
		if st.progress != nil {
			picks[seriesID] = seriesPick{episodeID: st.progress.id, at: st.progress.at}
		}
	}
	return picks, nil
}

func (s *Service) episodeRows(ctx context.Context, v Viewer, extra string, args ...any) ([]episodeRow, error) {
	query := `SELECT i.id,coalesce(i.series_id,0),u.last_played_at,u.position_ms,u.played FROM user_data u JOIN items i ON i.id=u.item_id
		WHERE u.user_id=? AND u.last_played_at IS NOT NULL AND i.type='episode' AND ` + v.visible("i") + extra + ` ORDER BY u.last_played_at DESC,i.id DESC LIMIT 600`
	rows, err := s.Database.Read.QueryContext(ctx, query, append([]any{v.UserID}, args...)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := []episodeRow{}
	for rows.Next() {
		var row episodeRow
		if err = rows.Scan(&row.id, &row.seriesID, &row.at, &row.position, &row.played); err != nil {
			return nil, err
		}
		list = append(list, row)
	}
	return list, rows.Err()
}

func (s *Service) resumeMovies(ctx context.Context, v Viewer) ([]seriesPick, error) {
	rows, err := s.Database.Read.QueryContext(ctx, `SELECT i.id,u.last_played_at FROM user_data u JOIN items i ON i.id=u.item_id
		WHERE u.user_id=? AND u.position_ms>0 AND u.last_played_at IS NOT NULL AND i.type IN ('movie','video') AND `+v.visible("i")+`
		ORDER BY u.last_played_at DESC,i.id DESC LIMIT ?`, v.UserID, rowSize)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	entries := []seriesPick{}
	for rows.Next() {
		var entry seriesPick
		if err = rows.Scan(&entry.episodeID, &entry.at); err != nil {
			return nil, err
		}
		entries = append(entries, entry)
	}
	return entries, rows.Err()
}

// resumeIDs 给出首页"继续观看"行的条目：有未看完进度的电影与普通视频；每部剧集一集。按最近观看时间倒序。
func (s *Service) resumeIDs(ctx context.Context, v Viewer) ([]int64, error) {
	if v.UserID == 0 {
		return nil, nil
	}
	entries, err := s.resumeMovies(ctx, v)
	if err != nil {
		return nil, err
	}
	episodes, err := s.episodeRows(ctx, v, "")
	if err != nil {
		return nil, err
	}
	picks, err := s.pickEpisodes(ctx, v, episodes)
	if err != nil {
		return nil, err
	}
	for _, pick := range picks {
		entries = append(entries, pick)
	}
	sort.SliceStable(entries, func(a, b int) bool {
		if entries[a].at != entries[b].at {
			return entries[a].at > entries[b].at
		}
		return entries[a].episodeID > entries[b].episodeID
	})
	if len(entries) > rowSize {
		entries = entries[:rowSize]
	}
	ids := make([]int64, len(entries))
	for i, entry := range entries {
		ids[i] = entry.episodeID
	}
	return ids, nil
}

// resumeFor 算出一个条目的"播放"按钮指向哪里。电影、分集、普通视频指向自己；
// 剧集指向接着该看的那一集，没有观看记录时是第一集（没有正片季时取特别篇）。季没有自己的播放按钮。
func (s *Service) resumeFor(ctx context.Context, v Viewer, card Card) (*Resume, error) {
	switch card.Type {
	case "movie", "episode", "video":
		resume := &Resume{ItemID: card.ID}
		if card.User != nil {
			resume.PositionMs, resume.DurationMs = card.User.PositionMs, card.User.DurationMs
		}
		if card.Type == "episode" && card.Series != nil {
			resume.Label = EpisodeLabel(card.Series.Season, card.Series.Episode)
		}
		return resume, nil
	case "series":
	default:
		return nil, nil
	}
	target := int64(0)
	if v.UserID != 0 {
		rows, err := s.episodeRows(ctx, v, " AND i.series_id=?", card.ID)
		if err != nil {
			return nil, err
		}
		picks, err := s.pickEpisodes(ctx, v, rows)
		if err != nil {
			return nil, err
		}
		target = picks[card.ID].episodeID
	}
	if target == 0 {
		err := s.Database.Read.QueryRowContext(ctx, `SELECT e.id FROM items e WHERE e.series_id=? AND e.type='episode' AND `+v.visible("e")+`
			AND EXISTS(SELECT 1 FROM media_files f WHERE f.item_id=e.id AND f.missing_since IS NULL)
			ORDER BY e.season_number=0,e.season_number,e.episode_number,e.id LIMIT 1`, card.ID).Scan(&target)
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		if err != nil {
			return nil, err
		}
	}
	episode, err := s.card(ctx, v, target)
	if err != nil {
		return nil, nil
	}
	return s.resumeFor(ctx, v, episode)
}

// Progress 是一次要写入的观看进度。
type Progress struct {
	ChoicesOnly bool
	PositionMs  int64
	DurationMs  int64
	// Played 表示这一次看完了：标记已看；CountPlay 为真时播放次数加一（每个播放会话只加一次）。
	Played    bool
	CountPlay bool
	FileID    int64
	// AudioIndex 为负数表示没有选择。
	AudioIndex  int
	SubtitleRef string
}

// SaveProgress 写入观看进度，同时记下这次用的版本、音轨与字幕。写入即进入观看历史。
// 已经标成"已看"的条目再看一部分时仍保持已看。条目或账户已经不在时什么也不做。
func (s *Service) SaveProgress(ctx context.Context, userID, itemID int64, p Progress) error {
	if userID == 0 {
		return nil
	}
	count := 0
	if p.Played && p.CountPlay {
		count = 1
	}
	var audio any
	if p.AudioIndex >= 0 {
		audio = p.AudioIndex
	}
	var subtitle any
	if p.SubtitleRef != "" {
		subtitle = p.SubtitleRef
	}
	if p.ChoicesOnly {
		_, err := s.Database.Write.ExecContext(ctx, `INSERT INTO user_data(user_id,item_id,media_file_id,audio_index,subtitle_ref)
			SELECT ?,i.id,?,?,? FROM items i JOIN users u ON u.id=? WHERE i.id=?
			ON CONFLICT(user_id,item_id) DO UPDATE SET media_file_id=excluded.media_file_id,audio_index=excluded.audio_index,subtitle_ref=excluded.subtitle_ref`,
			userID, p.FileID, audio, subtitle, userID, itemID)
		return err
	}
	_, err := s.Database.Write.ExecContext(ctx, `INSERT INTO user_data(user_id,item_id,position_ms,duration_ms,played,play_count,last_played_at,media_file_id,audio_index,subtitle_ref)
		SELECT ?,i.id,?,?,?,?,?,?,?,? FROM items i JOIN users u ON u.id=? WHERE i.id=?
		ON CONFLICT(user_id,item_id) DO UPDATE SET position_ms=excluded.position_ms,
		duration_ms=CASE WHEN excluded.duration_ms>0 THEN excluded.duration_ms ELSE user_data.duration_ms END,
		played=max(user_data.played,excluded.played),play_count=user_data.play_count+excluded.play_count,last_played_at=excluded.last_played_at,
		media_file_id=excluded.media_file_id,audio_index=excluded.audio_index,subtitle_ref=excluded.subtitle_ref`,
		userID, p.PositionMs, p.DurationMs, p.Played, count, time.Now().UTC().Unix(), p.FileID, audio, subtitle, userID, itemID)
	return err
}
