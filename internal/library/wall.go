package library

import (
	"context"
	"fmt"
)

// WallLimit 是登录页海报墙最多使用的海报数。
const WallLimit = 24

// WallPoster 是海报墙上的一张图。来源文件只在服务端使用，不出现在任何响应里。
type WallPoster struct {
	Source  string
	Version int64
}

// WallPosters 返回海报墙用的海报：访问者可见的电影与剧集里最近加入的那些，同一张图只取一次。
func (s *Service) WallPosters(ctx context.Context, v Viewer) ([]WallPoster, error) {
	posters := []WallPoster{}
	if len(v.Libraries) == 0 {
		return posters, nil
	}
	rows, err := s.Database.Read.QueryContext(ctx, `SELECT i.poster,i.art_version FROM items i
		WHERE i.type IN ('movie','series') AND coalesce(i.poster,'')<>'' AND `+v.visible("i")+`
		ORDER BY i.added_at DESC,i.id DESC LIMIT ?`, WallLimit*4)
	if err != nil {
		return nil, fmt.Errorf("read wall posters: %w", err)
	}
	defer rows.Close()
	seen := map[string]bool{}
	for rows.Next() && len(posters) < WallLimit {
		var poster WallPoster
		if err = rows.Scan(&poster.Source, &poster.Version); err != nil {
			return nil, fmt.Errorf("read wall poster: %w", err)
		}
		if !seen[poster.Source] {
			seen[poster.Source] = true
			posters = append(posters, poster)
		}
	}
	if err = rows.Err(); err != nil {
		return nil, fmt.Errorf("read wall posters: %w", err)
	}
	return posters, nil
}
