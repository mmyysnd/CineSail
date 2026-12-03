package library

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"testing"

	"github.com/mmyysnd/CineSail/internal/httpx"
)

// storedScrapers 读出 libraries.scrapers 原样保存的内容；NULL 时 Valid 为假。
func storedScrapers(t *testing.T, s *Service, id int64) sql.NullString {
	t.Helper()
	var raw sql.NullString
	if err := s.Database.Read.QueryRowContext(context.Background(), "SELECT scrapers FROM libraries WHERE id=?", id).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	return raw
}

func TestLibraryScrapersStayUnsetUntilChosen(t *testing.T) {
	s, scan, root := serviceFixture(t)
	ctx := context.Background()
	l, err := s.Create(ctx, Input{Name: "Movies", Kind: "movie", Folders: []string{root}})
	if err != nil {
		t.Fatal(err)
	}
	if l.Scrapers != nil || storedScrapers(t, s, l.ID).Valid {
		t.Fatalf("a new library without a selection must stay unset: %+v", l.Scrapers)
	}
	// 不带 scrapers 的保存不改变"没有单独设置过"，也不为此扫描。
	l, err = s.Update(ctx, l.ID, Input{Name: "Films", Folders: []string{root}})
	if err != nil {
		t.Fatal(err)
	}
	if l.Scrapers != nil || storedScrapers(t, s, l.ID).Valid || len(scan.queued) != 1 || len(scan.cancelled) != 0 {
		t.Fatalf("saving other fields touched the selection: %+v %+v", l.Scrapers, scan)
	}
	// 从"没有单独设置过"改成任何明确的选择都算变化，哪怕选的正好是全部。
	l, err = s.Update(ctx, l.ID, Input{Name: "Films", Folders: []string{root}, Scrapers: &[]string{"t.alpha", "t.beta"}})
	if err != nil {
		t.Fatal(err)
	}
	if l.Scrapers == nil || !slices.Equal(*l.Scrapers, []string{"t.alpha", "t.beta"}) {
		t.Fatalf("selection not saved: %+v", l.Scrapers)
	}
	if raw := storedScrapers(t, s, l.ID); raw.String != `["t.alpha","t.beta"]` {
		t.Fatalf("stored %q", raw.String)
	}
	if len(scan.queued) != 2 || scan.full || len(scan.cancelled) != 0 {
		t.Fatalf("a changed selection must queue one ordinary scan: %+v", scan)
	}
}

func TestLibraryScrapersKeepOrderAndRescanOnlyWhenChanged(t *testing.T) {
	s, scan, root := serviceFixture(t)
	ctx := context.Background()
	l, err := s.Create(ctx, Input{Name: "Shows", Kind: "series", Folders: []string{root}, Scrapers: &[]string{"t.beta", "t.alpha"}})
	if err != nil {
		t.Fatal(err)
	}
	if l.Scrapers == nil || !slices.Equal(*l.Scrapers, []string{"t.beta", "t.alpha"}) || len(scan.queued) != 1 {
		t.Fatalf("created %+v %+v", l.Scrapers, scan)
	}
	update := func(in Input) Library {
		t.Helper()
		in.Name, in.Folders = "Shows", []string{root}
		saved, err := s.Update(ctx, l.ID, in)
		if err != nil {
			t.Fatal(err)
		}
		return saved
	}
	// 原样保存：什么都没变，不扫描。
	saved := update(Input{Scrapers: &[]string{"t.beta", "t.alpha"}})
	if !slices.Equal(*saved.Scrapers, []string{"t.beta", "t.alpha"}) || len(scan.queued) != 1 {
		t.Fatalf("an unchanged selection queued a scan: %+v %+v", saved.Scrapers, scan)
	}
	// 只换了先后也是变化。
	saved = update(Input{Scrapers: &[]string{"t.alpha", "t.beta"}})
	if !slices.Equal(*saved.Scrapers, []string{"t.alpha", "t.beta"}) || len(scan.queued) != 2 || scan.full || len(scan.cancelled) != 0 {
		t.Fatalf("reordering: %+v %+v", saved.Scrapers, scan)
	}
	// 一个都不选：保存成空列表，与"没有单独设置过"不是一回事。
	saved = update(Input{Scrapers: &[]string{}})
	if saved.Scrapers == nil || len(*saved.Scrapers) != 0 || storedScrapers(t, s, l.ID).String != "[]" || len(scan.queued) != 3 {
		t.Fatalf("an empty selection must be kept as chosen: %+v %q %+v", saved.Scrapers, storedScrapers(t, s, l.ID).String, scan)
	}
	// 之后不带 scrapers 的保存不会把它变回"没有单独设置过"。
	saved = update(Input{})
	if saved.Scrapers == nil || len(*saved.Scrapers) != 0 || len(scan.queued) != 3 {
		t.Fatalf("an omitted selection changed the saved one: %+v %+v", saved.Scrapers, scan)
	}
	// 读取方式和选用的插件一起改：本来就要重新扫描，只安排一次。
	off := false
	saved = update(Input{LocalMeta: &off, Scrapers: &[]string{"t.alpha"}})
	if !slices.Equal(*saved.Scrapers, []string{"t.alpha"}) || saved.LocalMeta || len(scan.queued) != 4 || len(scan.cancelled) != 1 {
		t.Fatalf("combined change: %+v %+v", saved, scan)
	}
	list, err := s.List(ctx)
	if err != nil || len(list) != 1 || list[0].Scrapers == nil || !slices.Equal(*list[0].Scrapers, []string{"t.alpha"}) {
		t.Fatalf("list %+v %v", list, err)
	}
}

func TestLibraryScrapersRejectMalformedSelections(t *testing.T) {
	s, scan, root := serviceFixture(t)
	ctx := context.Background()
	l, err := s.Create(ctx, Input{Name: "Movies", Kind: "movie", Folders: []string{root}, Scrapers: &[]string{"t.alpha"}})
	if err != nil {
		t.Fatal(err)
	}
	many := make([]string, maxScrapers+1)
	for i := range many {
		many[i] = fmt.Sprintf("t.plugin-%d", i)
	}
	for name, ids := range map[string][]string{
		"not an identifier": {"Bad ID"},
		"no dot":            {"nodots"},
		"repeated":          {"t.alpha", "t.alpha"},
		"too many":          many,
	} {
		rejected := func(err error) {
			t.Helper()
			var api *httpx.APIError
			if !errors.As(err, &api) || api.Code != "validation" || api.Fields["scrapers"] != "invalid" {
				t.Fatalf("%s: %v", name, err)
			}
		}
		_, err = s.Update(ctx, l.ID, Input{Name: "Movies", Folders: []string{root}, Scrapers: &ids})
		rejected(err)
		_, err = s.Create(ctx, Input{Name: "Other", Kind: "series", Folders: []string{root}, Scrapers: &ids})
		rejected(err)
	}
	// 被拒绝的保存什么都不留下。
	if raw := storedScrapers(t, s, l.ID); raw.String != `["t.alpha"]` || len(scan.queued) != 1 {
		t.Fatalf("a rejected selection left traces: %q %+v", raw.String, scan)
	}
	// 数量正好在上限之内、还没安装的插件，都可以保存：停用或卸载的插件留在列表里不起作用。
	most := many[:maxScrapers]
	saved, err := s.Update(ctx, l.ID, Input{Name: "Movies", Folders: []string{root}, Scrapers: &most})
	if err != nil || saved.Scrapers == nil || len(*saved.Scrapers) != maxScrapers {
		t.Fatalf("largest selection: %v", err)
	}
}

func TestVideoLibrariesIgnoreScrapers(t *testing.T) {
	s, scan, root := serviceFixture(t)
	ctx := context.Background()
	// 普通视频分类从不询问刮削插件：传来的选择不校验、不保存，也不为它扫描。
	l, err := s.Create(ctx, Input{Name: "Clips", Kind: "video", Folders: []string{root}, Scrapers: &[]string{"t.alpha"}})
	if err != nil {
		t.Fatal(err)
	}
	if l.Scrapers != nil || storedScrapers(t, s, l.ID).Valid {
		t.Fatalf("video library kept a selection: %+v", l.Scrapers)
	}
	l, err = s.Update(ctx, l.ID, Input{Name: "Clips", Folders: []string{root}, Scrapers: &[]string{"Bad ID"}})
	if err != nil {
		t.Fatal(err)
	}
	if l.Scrapers != nil || storedScrapers(t, s, l.ID).Valid || len(scan.queued) != 1 {
		t.Fatalf("video library reacted to a selection: %+v %+v", l.Scrapers, scan)
	}
}
