package library

import (
	"context"
	"encoding/json"
	"fmt"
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
	return newViewer(userID, admin, refs), nil
}

func newViewer(userID int64, admin bool, refs []Ref) Viewer {
	ids := make([]string, len(refs))
	for i, ref := range refs {
		ids[i] = itoa(ref.ID)
	}
	viewer := Viewer{UserID: userID, Admin: admin, Libraries: refs}
	if len(ids) > 0 {
		viewer.scope = "(" + strings.Join(ids, ",") + ")"
	}
	return viewer
}

// PublicViewer 是"所有人"这个访问者：只看得到访客设置和每一个普通账户都看得到的分类。
// 不登录也能看到的内容（登录页的海报墙）以它为入口，只对部分人开放的分类不在其中。
func (s *Service) PublicViewer(ctx context.Context, guest auth.Policy) (Viewer, error) {
	policies, err := s.accountPolicies(ctx)
	if err != nil {
		return Viewer{}, err
	}
	refs, err := References(ctx, s.Database, guest, false)
	if err != nil {
		return Viewer{}, err
	}
	open := make([]Ref, 0, len(refs))
	for _, ref := range refs {
		everyone := true
		for _, policy := range policies {
			if !policy.CanSeeLibrary(ref.ID) {
				everyone = false
				break
			}
		}
		if everyone {
			open = append(open, ref)
		}
	}
	return newViewer(0, false, open), nil
}

// accountPolicies 读出每个普通账户的播放设置（管理员始终看得到全部分类，不用算）。
func (s *Service) accountPolicies(ctx context.Context) ([]auth.Policy, error) {
	rows, err := s.Database.Read.QueryContext(ctx, "SELECT policy FROM users WHERE role<>'admin'")
	if err != nil {
		return nil, fmt.Errorf("read account policies: %w", err)
	}
	defer rows.Close()
	var policies []auth.Policy
	for rows.Next() {
		var raw string
		if err = rows.Scan(&raw); err != nil {
			return nil, fmt.Errorf("read account policy: %w", err)
		}
		// 与登录时读取账户设置的做法一致；读不懂的设置按"什么都看不到"算，宁可少给。
		var policy auth.Policy
		if json.Unmarshal([]byte(raw), &policy) != nil {
			policy = auth.Policy{}
		} else if policy, err = auth.NormalizePolicy(policy); err != nil {
			policy = auth.Policy{}
		}
		policies = append(policies, policy)
	}
	if err = rows.Err(); err != nil {
		return nil, fmt.Errorf("read account policies: %w", err)
	}
	return policies, nil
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
