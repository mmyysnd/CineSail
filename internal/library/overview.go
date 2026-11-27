package library

import (
	"context"
	"database/sql"
	"fmt"
	"time"
)

// onlineWindow：登录会话在这段时间内有过请求的账户算作"在线"。
// 会话的最近使用时间最多每 5 分钟才写一次，所以窗口取它的两倍。
const onlineWindow = 10 * time.Minute

// Totals 是后台概览顶部的几个数字。
type Totals struct {
	Movies   int `json:"movies"`
	Series   int `json:"series"`
	Episodes int `json:"episodes"`
	Videos   int `json:"videos"`
	Users    int `json:"users"`
	Online   int `json:"online"`
}

// Totals 统计全片库的内容数与账户数。失效（文件已消失）的条目不算。
func (s *Service) Totals(ctx context.Context, now time.Time) (Totals, error) {
	var t Totals
	err := s.Database.Read.QueryRowContext(ctx, `SELECT
		COUNT(CASE WHEN type='movie' THEN 1 END),COUNT(CASE WHEN type='series' THEN 1 END),
		COUNT(CASE WHEN type='episode' THEN 1 END),COUNT(CASE WHEN type='video' THEN 1 END)
		FROM items WHERE missing_since IS NULL`).Scan(&t.Movies, &t.Series, &t.Episodes, &t.Videos)
	if err != nil {
		return t, fmt.Errorf("count items: %w", err)
	}
	if err = s.Database.Read.QueryRowContext(ctx, "SELECT COUNT(*) FROM users").Scan(&t.Users); err != nil {
		return t, fmt.Errorf("count users: %w", err)
	}
	edge := now.Add(-onlineWindow).Unix()
	if err = s.Database.Read.QueryRowContext(ctx, `SELECT COUNT(DISTINCT s.user_id) FROM sessions s JOIN users u ON u.id=s.user_id
		WHERE u.disabled=0 AND s.expires_at>? AND s.last_seen_at>=?`, now.Unix(), edge).Scan(&t.Online); err != nil {
		return t, fmt.Errorf("count online users: %w", err)
	}
	return t, nil
}

// RecentItem 是"最近入库"里的一项。
type RecentItem struct {
	ID          int64  `json:"id"`
	Type        string `json:"type"`
	Title       string `json:"title"`
	LibraryID   int64  `json:"libraryId"`
	LibraryName string `json:"libraryName"`
	Poster      string `json:"poster,omitempty"`
	AddedAt     int64  `json:"addedAt"`
}

// RecentlyAdded 返回全片库最近加入的电影、剧集与普通视频（分集不单列）。
func (s *Service) RecentlyAdded(ctx context.Context, limit int) ([]RecentItem, error) {
	rows, err := s.Database.Read.QueryContext(ctx, `SELECT i.id,i.type,i.title,i.library_id,l.name,coalesce(i.poster,''),coalesce(i.thumb,''),i.art_version,i.added_at
		FROM items i JOIN libraries l ON l.id=i.library_id
		WHERE i.missing_since IS NULL AND i.type IN ('movie','series','video')
		ORDER BY i.added_at DESC,i.id DESC LIMIT ?`, limit)
	if err != nil {
		return nil, fmt.Errorf("read recent items: %w", err)
	}
	defer rows.Close()
	list := []RecentItem{}
	for rows.Next() {
		var item RecentItem
		var poster, thumb string
		var version int64
		if err = rows.Scan(&item.ID, &item.Type, &item.Title, &item.LibraryID, &item.LibraryName, &poster, &thumb, &version, &item.AddedAt); err != nil {
			return nil, fmt.Errorf("read recent items: %w", err)
		}
		switch {
		case poster != "":
			item.Poster = artURL(item.ID, "poster", itoa(version))
		case thumb != "":
			item.Poster = artURL(item.ID, "thumb", itoa(version))
		}
		list = append(list, item)
	}
	return list, rows.Err()
}

// ScanStates 返回各分类此刻的扫描状态与实时进度，按展示顺序。
// 概览页每 3 秒取一次，所以只做一次查询，不带统计与上次扫描的明细。
func (s *Service) ScanStates(ctx context.Context) ([]ScanState, error) {
	rows, err := s.Database.Read.QueryContext(ctx, "SELECT id,scan_state,last_scan_at FROM libraries ORDER BY position,id")
	if err != nil {
		return nil, fmt.Errorf("read scan states: %w", err)
	}
	defer rows.Close()
	status, live := s.Scanner.(interface{ Status(int64) any })
	list := []ScanState{}
	for rows.Next() {
		var state ScanState
		var last sql.NullInt64
		if err = rows.Scan(&state.LibraryID, &state.State, &last); err != nil {
			return nil, fmt.Errorf("read scan states: %w", err)
		}
		if last.Valid {
			state.LastScanAt = &last.Int64
		}
		if live {
			state.Progress = status.Status(state.LibraryID)
		}
		list = append(list, state)
	}
	return list, rows.Err()
}

// Names 返回全部分类的名称，供活动日志把分类编号换成名字。
func (s *Service) Names(ctx context.Context) (map[int64]string, error) {
	rows, err := s.Database.Read.QueryContext(ctx, "SELECT id,name FROM libraries")
	if err != nil {
		return nil, fmt.Errorf("read library names: %w", err)
	}
	defer rows.Close()
	names := map[int64]string{}
	for rows.Next() {
		var id int64
		var name string
		if err = rows.Scan(&id, &name); err != nil {
			return nil, fmt.Errorf("read library names: %w", err)
		}
		names[id] = name
	}
	return names, rows.Err()
}
