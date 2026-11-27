package library

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/mmyysnd/CineSail/internal/db"
	"github.com/mmyysnd/CineSail/internal/httpx"
)

type scanStub struct {
	queued    []int64
	cancelled []int64
	full      bool
}

func (s *scanStub) Queue(_ context.Context, id int64, full bool) error {
	s.queued = append(s.queued, id)
	s.full = full
	return nil
}
func (s *scanStub) Cancel(_ context.Context, id int64) error {
	s.cancelled = append(s.cancelled, id)
	return nil
}

func serviceFixture(t *testing.T) (*Service, *scanStub, string) {
	t.Helper()
	d, err := db.Open(context.Background(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.Close() })
	scan := &scanStub{}
	return &Service{Database: d, ProtectedDirs: []string{d.DataDir}, Scanner: scan}, scan, t.TempDir()
}

func TestLibraryCRUDOrderAndReadOnlyRemoval(t *testing.T) {
	s, scan, root := serviceFixture(t)
	ctx := context.Background()
	media := filepath.Join(root, "film.mkv")
	if err := os.WriteFile(media, []byte("media"), 0600); err != nil {
		t.Fatal(err)
	}
	l, err := s.Create(ctx, Input{Name: " Movie ", Kind: "movie", Folders: []string{root}})
	if err != nil {
		t.Fatal(err)
	}
	if l.Name != "Movie" || !l.Watch || !l.LocalMeta || l.DailyScan || len(scan.queued) != 1 {
		t.Fatalf("created: %+v %+v", l, scan)
	}
	b, err := s.Create(ctx, Input{Name: "Second", Kind: "video", Folders: []string{root}})
	if err != nil {
		t.Fatal(err)
	}
	if err = s.Order(ctx, []int64{b.ID, l.ID}); err != nil {
		t.Fatal(err)
	}
	list, err := s.List(ctx)
	if err != nil || len(list) != 2 || list[0].ID != b.ID {
		t.Fatalf("ordered %+v %v", list, err)
	}
	if err = s.Order(ctx, []int64{l.ID, l.ID}); err == nil {
		t.Fatal("duplicate ids accepted")
	}
	_, err = s.Update(ctx, l.ID, Input{Name: "Changed", Kind: "video", Folders: []string{root}})
	if err == nil {
		t.Fatal("kind changed")
	}
	_, err = s.Update(ctx, l.ID, Input{Name: "Changed", Folders: []string{root}})
	if err != nil {
		t.Fatal(err)
	}
	res, err := s.Database.Write.ExecContext(ctx, "INSERT INTO items(library_id,type,path,title,sort_title,added_at,updated_at) VALUES (?,'movie',?,'film','film',0,0)", l.ID, media)
	if err != nil {
		t.Fatal(err)
	}
	itemID, _ := res.LastInsertId()
	res, err = s.Database.Write.ExecContext(ctx, "INSERT INTO media_files(item_id,path,size,mtime,fingerprint,added_at) VALUES(?,?,5,0,'fingerprint',0)", itemID, media)
	if err != nil {
		t.Fatal(err)
	}
	fileID, _ := res.LastInsertId()
	if _, err = s.Database.Write.ExecContext(ctx, "INSERT INTO subtitles(media_file_id,path,format) VALUES (?,?,'srt')", fileID, media+".srt"); err != nil {
		t.Fatal(err)
	}
	res, err = s.Database.Write.ExecContext(ctx, "INSERT INTO users(username,display_name,password_hash,role,policy,created_at) VALUES ('member','member','hashed','user','{}',0)")
	if err != nil {
		t.Fatal(err)
	}
	userID, _ := res.LastInsertId()
	if _, err = s.Database.Write.ExecContext(ctx, "INSERT INTO user_data(user_id,item_id,position_ms,favorite) VALUES (?,?,5000,1)", userID, itemID); err != nil {
		t.Fatal(err)
	}
	generated := filepath.Join(s.Database.DataDir, "metadata", "items", itoa(itemID))
	if err = os.MkdirAll(generated, 0700); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(generated, "thumb.jpg"), []byte("image"), 0600); err != nil {
		t.Fatal(err)
	}
	if err = s.Delete(ctx, l.ID); err != nil {
		t.Fatal(err)
	}
	if len(scan.cancelled) != 1 || scan.cancelled[0] != l.ID {
		t.Fatal("scan not cancelled")
	}
	if _, err = os.Stat(generated); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("generated art remained")
	}
	content, err := os.ReadFile(media)
	if err != nil || string(content) != "media" {
		t.Fatal("media changed")
	}
	if _, err = s.Get(ctx, l.ID); err == nil {
		t.Fatal("deleted library exists")
	}
	for _, table := range []string{"items", "media_files", "subtitles", "user_data"} {
		var count int
		if err = s.Database.Read.QueryRowContext(ctx, "SELECT COUNT(*) FROM "+table).Scan(&count); err != nil || count != 0 {
			t.Fatalf("cascade %s count=%d err=%v", table, count, err)
		}
	}
}

func TestRefreshingRemovedLibraryReleasesPendingSearchEntry(t *testing.T) {
	service, _, _ := serviceFixture(t)
	if err := service.WarmSearch(t.Context()); err != nil {
		t.Fatal(err)
	}
	service.search.stale = map[int64]bool{17: true}
	service.RefreshSearch(17)
	if len(service.search.stale) != 0 {
		t.Fatal("removed library still needs a search refresh")
	}
}

func TestLibraryOptionChangesAndFullScanning(t *testing.T) {
	s, scan, root := serviceFixture(t)
	ctx := context.Background()
	l, err := s.Create(ctx, Input{Name: "A", Kind: "movie", Folders: []string{root}})
	if err != nil {
		t.Fatal(err)
	}
	watch, daily, local := false, true, false
	l, err = s.Update(ctx, l.ID, Input{Name: "A", Folders: []string{root}, Watch: &watch, DailyScan: &daily, LocalMeta: &local})
	if err != nil {
		t.Fatal(err)
	}
	if l.Watch || !l.DailyScan || l.LocalMeta || len(scan.queued) != 2 || len(scan.cancelled) != 1 {
		t.Fatalf("options %+v scanner %+v", l, scan)
	}
	if err = s.Scan(ctx, l.ID, true); err != nil || !scan.full {
		t.Fatalf("full scan %v %+v", err, scan)
	}
}

func TestLibraryFolderValidation(t *testing.T) {
	s, _, root := serviceFixture(t)
	ctx := context.Background()
	nested := filepath.Join(root, "nested")
	if err := os.Mkdir(nested, 0700); err != nil {
		t.Fatal(err)
	}
	for name, folders := range map[string][]string{"relative": {"relative"}, "duplicate": {root, root}, "nested": {root, nested}, "data": {s.Database.DataDir}, "missing": {filepath.Join(root, "missing")}} {
		t.Run(name, func(t *testing.T) {
			_, err := s.Create(ctx, Input{Name: "A", Kind: "movie", Folders: folders})
			var apiErr *httpx.APIError
			if !errors.As(err, &apiErr) || apiErr.Code != "validation" {
				t.Fatalf("want validation got %v", err)
			}
		})
	}
}

func TestLibraryRejectsIncompleteAndUnknownOrdering(t *testing.T) {
	s, _, root := serviceFixture(t)
	ctx := context.Background()
	l, err := s.Create(ctx, Input{Name: "A", Kind: "movie", Folders: []string{root}})
	if err != nil {
		t.Fatal(err)
	}
	for _, ids := range [][]int64{nil, {9999}, {l.ID, 9999}} {
		if err = s.Order(ctx, ids); err == nil {
			t.Fatalf("accepted %v", ids)
		}
	}
	if _, err = s.Update(ctx, 9999, Input{Name: "A", Folders: []string{root}}); err == nil {
		t.Fatal("unknown update accepted")
	}
}
