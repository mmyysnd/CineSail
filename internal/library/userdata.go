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
