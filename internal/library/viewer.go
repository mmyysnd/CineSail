package library

import (
	"context"
	"strings"

	"github.com/mmyysnd/CineSail/internal/auth"
)

// Viewer 是一次请求的访问者：身份与可见的媒体分类。
//
// 所有返回条目的查询（首页、列表、详情、分集、相关推荐、图片、收藏与已看）都以它为入口，
// 可见性条件只在 visible 里生成这一次。零值不含任何可见分类，查询一律查不到内容。
type Viewer struct {
	// UserID 为 0 表示未登录的访客：没有收藏、进度等个人数据。
	UserID int64
	Admin  bool
	// Libraries 是可见的分类，按展示顺序。
	Libraries []Ref
	scope     string
}

// Viewer 根据账户的播放设置算出可见分类。访客传 userID = 0 与访客设置。
func (s *Service) Viewer(ctx context.Context, userID int64, admin bool, policy auth.Policy) (Viewer, error) {
	refs, err := References(ctx, s.Database, policy, admin)
	if err != nil {
		return Viewer{}, err
	}
	ids := make([]string, len(refs))
	for i, ref := range refs {
		ids[i] = itoa(ref.ID)
	}
	viewer := Viewer{UserID: userID, Admin: admin, Libraries: refs}
	if len(ids) > 0 {
		viewer.scope = "(" + strings.Join(ids, ",") + ")"
	}
	return viewer, nil
}

// Library 返回一个可见分类；不可见与不存在不作区分。
func (v Viewer) Library(id int64) (Ref, bool) {
	for _, ref := range v.Libraries {
		if ref.ID == id {
			return ref, true
		}
	}
	return Ref{}, false
}

// visible 是条目对访问者可见的 SQL 条件：文件仍在，且所属分类可见。alias 是 items 表的别名。
// 分类 id 来自数据库的整数，直接写进语句不经过任何外部输入。
func (v Viewer) visible(alias string) string {
	scope := v.scope
	if scope == "" {
		scope = "(NULL)"
	}
	return alias + ".missing_since IS NULL AND " + alias + ".library_id IN " + scope
}
