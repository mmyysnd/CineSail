package library

import (
	"context"
	"time"

	"github.com/mmyysnd/CineSail/internal/httpx"
)

func loginRequired() error {
	return &httpx.APIError{Status: 401, Code: "unauthorized", Message: "authentication required"}
}

// SetFavorite 加入或取消收藏。收藏记录在电影、剧集、普通视频上；条目不可见与不存在一样是 404。
// 重复加入不改变原来的收藏时间。
func (s *Service) SetFavorite(ctx context.Context, v Viewer, itemID int64, favorite bool) error {
	if v.UserID == 0 {
		return loginRequired()
	}
	card, err := s.card(ctx, v, itemID)
	if err != nil {
		return err
	}
	if card.Type != "movie" && card.Type != "series" && card.Type != "video" {
		return &httpx.APIError{Status: 400, Code: "bad_request", Message: "this item cannot be a favorite"}
	}
	if !favorite {
		_, err = s.Database.Write.ExecContext(ctx, "UPDATE user_data SET favorite=0,favorited_at=NULL WHERE user_id=? AND item_id=?", v.UserID, itemID)
		return err
	}
	_, err = s.Database.Write.ExecContext(ctx, `INSERT INTO user_data(user_id,item_id,favorite,favorited_at) VALUES(?,?,1,?)
		ON CONFLICT(user_id,item_id) DO UPDATE SET favorite=1,favorited_at=CASE WHEN user_data.favorite=1 THEN user_data.favorited_at ELSE excluded.favorited_at END`,
		v.UserID, itemID, time.Now().UTC().Unix())
	return err
}

// SetPlayed 标记已看或未看。记录在电影、分集、普通视频上；对剧集或季操作时作用于其下全部可见的分集。
// 标记不算一次播放：不计入播放次数，也不进入观看历史；续播位置归零。
func (s *Service) SetPlayed(ctx context.Context, v Viewer, itemID int64, played bool) error {
	if v.UserID == 0 {
		return loginRequired()
	}
	card, err := s.card(ctx, v, itemID)
	if err != nil {
		return err
	}
	target := "SELECT ? AS id"
	switch card.Type {
	case "series":
		target = "SELECT e.id AS id FROM items e WHERE e.series_id=? AND e.type='episode' AND " + v.visible("e")
	case "season":
		target = "SELECT e.id AS id FROM items e WHERE e.parent_id=? AND e.type='episode' AND " + v.visible("e")
	}
	_, err = s.Database.Write.ExecContext(ctx, `INSERT INTO user_data(user_id,item_id,played) SELECT ?,target.id,? FROM (`+target+`) AS target WHERE true
		ON CONFLICT(user_id,item_id) DO UPDATE SET played=excluded.played,position_ms=0`, v.UserID, played, itemID)
	return err
}

// personalPage 取个人列表（收藏、观看历史）的一页：先数总数，再按给定顺序取 id，最后统一从 cards 装配。
// where 是只属于这一种列表的条件；"是本人的记录"和可见性由这里统一加上。
func (s *Service) personalPage(ctx context.Context, v Viewer, where, order string, offset, limit int) (Page, error) {
	if v.UserID == 0 {
		return Page{}, loginRequired()
	}
	from := ` FROM user_data u JOIN items i ON i.id=u.item_id WHERE u.user_id=? AND ` + where + ` AND ` + v.visible("i")
	page := Page{Items: []Card{}}
	if err := s.Database.Read.QueryRowContext(ctx, `SELECT count(*)`+from, v.UserID).Scan(&page.Total); err != nil {
		return Page{}, err
	}
	if page.Total == 0 || offset >= page.Total {
		return page, nil
	}
	rows, err := s.Database.Read.QueryContext(ctx, `SELECT i.id`+from+` ORDER BY `+order+` LIMIT ? OFFSET ?`, v.UserID, limit, offset)
	if err != nil {
		return Page{}, err
	}
	ids := []int64{}
	for rows.Next() {
		var id int64
		if err = rows.Scan(&id); err != nil {
			break
		}
		ids = append(ids, id)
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

// Favorites 返回当前用户的收藏，最近收藏的在前。已经看不到的条目（分类不再可见、文件不在了）不列出。
func (s *Service) Favorites(ctx context.Context, v Viewer, offset, limit int) (Page, error) {
	return s.personalPage(ctx, v, `u.favorite=1 AND i.type IN ('movie','series','video')`, `u.favorited_at DESC,i.id DESC`, offset, limit)
}

// History 返回当前用户的观看历史，最近看的在前。记录在电影、分集、普通视频上。
func (s *Service) History(ctx context.Context, v Viewer, offset, limit int) (Page, error) {
	return s.personalPage(ctx, v, `u.last_played_at IS NOT NULL AND i.type IN ('movie','episode','video')`, `u.last_played_at DESC,i.id DESC`, offset, limit)
}

// RemoveHistory 把一个条目移出观看历史，同时清除它的续播位置；"已看"标记与收藏不变。
// 条目不可见与不存在一样是 404；本来就不在历史里的条目同样成功。
func (s *Service) RemoveHistory(ctx context.Context, v Viewer, itemID int64) error {
	if v.UserID == 0 {
		return loginRequired()
	}
	if _, err := s.card(ctx, v, itemID); err != nil {
		return err
	}
	_, err := s.Database.Write.ExecContext(ctx, "UPDATE user_data SET last_played_at=NULL,position_ms=0 WHERE user_id=? AND item_id=?", v.UserID, itemID)
	return err
}

// ClearHistory 清空当前用户的观看历史与全部续播位置，包括已经看不到的条目上的记录。
func (s *Service) ClearHistory(ctx context.Context, v Viewer) error {
	if v.UserID == 0 {
		return loginRequired()
	}
	_, err := s.Database.Write.ExecContext(ctx, "UPDATE user_data SET last_played_at=NULL,position_ms=0 WHERE user_id=? AND (last_played_at IS NOT NULL OR position_ms<>0)", v.UserID)
	return err
}
