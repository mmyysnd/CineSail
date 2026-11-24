package library

import (
	"context"
	"fmt"

	"github.com/mmyysnd/CineSail/internal/auth"
	"github.com/mmyysnd/CineSail/internal/db"
)

// Ref 是启动响应中的分类引用，不包含媒体文件夹路径。
type Ref struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
	Kind string `json:"kind"`
}

// References 集中查询当前访问者可见的分类，避免接口层自行拼接可见性规则。
func References(ctx context.Context, database *db.DB, policy auth.Policy, admin bool) ([]Ref, error) {
	refs := []Ref{}
	rows, err := database.Read.QueryContext(ctx, "SELECT id,name,kind FROM libraries ORDER BY position,id")
	if err != nil {
		return nil, fmt.Errorf("read library references: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var ref Ref
		if err = rows.Scan(&ref.ID, &ref.Name, &ref.Kind); err != nil {
			return nil, fmt.Errorf("read library reference: %w", err)
		}
		if admin || policy.CanSeeLibrary(ref.ID) {
			refs = append(refs, ref)
		}
	}
	if err = rows.Err(); err != nil {
		return nil, fmt.Errorf("read library references: %w", err)
	}
	return refs, nil
}
