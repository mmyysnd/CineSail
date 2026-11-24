package scanner

import (
	"context"
	"encoding/json"
	"image"
	"image/color"
	"image/jpeg"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/mmyysnd/CineSail/internal/db"
	"github.com/mmyysnd/CineSail/internal/media"
)

func fixtureArt(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	img := image.NewRGBA(image.Rect(0, 0, 320, 180))
	for y := 0; y < 180; y++ {
		for x := 0; x < 320; x++ {
			img.Set(x, y, color.RGBA{R: 30, G: 80, B: 140, A: 255})
		}
	}
	err = jpeg.Encode(f, img, nil)
	closeErr := f.Close()
	if err != nil || closeErr != nil {
		t.Fatal(err, closeErr)
	}
}
func addFixtureLibrary(t *testing.T, d *db.DB, kind, root string) int64 {
	t.Helper()
	result, err := d.Write.Exec("INSERT INTO libraries(name,kind,position,watch,created_at) VALUES(?,?,0,0,0)", kind, kind)
	if err != nil {
		t.Fatal(err)
	}
	id, err := result.LastInsertId()
	if err != nil {
		t.Fatal(err)
	}
	if _, err = d.Write.Exec("INSERT INTO library_folders(library_id,path) VALUES(?,?)", id, root); err != nil {
		t.Fatal(err)
	}
	return id
}
func stableFixtureSnapshot(t *testing.T, root string) map[string]string {
	t.Helper()
	before := snapshot(t, root)
	// NTFS can complete parent-directory timestamp updates after file creation.
	for attempt := 0; attempt < 10; attempt++ {
		time.Sleep(10 * time.Millisecond)
		next := snapshot(t, root)
		if reflect.DeepEqual(before, next) {
			return next
		}
		before = next
	}
	t.Fatal("fixture directory timestamps did not settle")
	return nil
}
func requireFixtureCount(t *testing.T, d *db.DB, id int64, query string, want int) {
	t.Helper()
	var count int
	if err := d.Read.QueryRow(query, id).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != want {
		t.Fatalf("library %d: %s = %d, want %d", id, query, count, want)
	}
}

func TestSelfContainedDemoScanProbeArtAndReadOnly(t *testing.T) {
	e, d, movies, movieID := scanTest(t, "movie")
	ctx := context.Background()
	series, videos := t.TempDir(), t.TempDir()
	seriesID := addFixtureLibrary(t, d, "series", series)
	videoID := addFixtureLibrary(t, d, "video", videos)
	p := media.NewProber("")
	withFFmpeg := p.Available() && p.FFmpeg != ""
	source := filepath.Join(t.TempDir(), "signal.mp4")
	if withFFmpeg {
		cmd := exec.Command(p.FFmpeg, "-hide_banner", "-loglevel", "error", "-f", "lavfi", "-i", "testsrc2=size=320x180:rate=10", "-f", "lavfi", "-i", "sine=frequency=440:sample_rate=48000", "-t", "8", "-c:v", "libx264", "-preset", "ultrafast", "-c:a", "aac", "-ac", "2", source)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("generate signal: %v %s", err, out)
		}
		e.options.DisableMedia = false
	} else {
		put(t, source, "local file without optional FFmpeg")
		t.Log("FFmpeg unavailable: scan and associations remain tested; probe/thumbnail checks skipped")
	}
	for _, tc := range []struct{ root, path string }{
		{movies, "Film (2020)/Film (2020) - A.strm"}, {movies, "Film (2020)/Film (2020) - B.strm"}, {movies, "Root Film (2021).strm"},
		{series, "Show/Season 01/Show.S01E01.strm"}, {series, "Show/Season 01/Show.S01E01 - Alt.strm"}, {series, "Show/Season 01/Show.S01E02E03.strm"}, {series, "Show/Specials/Show.S00E01.strm"},
		{videos, "Trips/Walk.strm"}, {videos, "Note.strm"},
	} {
		put(t, filepath.Join(tc.root, filepath.FromSlash(tc.path)), source+"\n")
	}
	for _, root := range []string{movies, videos} {
		put(t, filepath.Join(root, "Remote.strm"), "https://example.invalid/video.mp4?credential=must-not-be-read\n")
	}
	put(t, filepath.Join(movies, "Film (2020)", "movie.nfo"), `<movie><title>Film</title><year>2020</year><genre>Drama</genre><actor><name>Fixture Person</name></actor></movie>`)
	put(t, filepath.Join(series, "Show", "tvshow.nfo"), `<tvshow><title>Show</title><genre>Science Fiction</genre></tvshow>`)
	put(t, filepath.Join(videos, "Note.nfo"), `<movie><title>Must be ignored</title></movie>`)
	for _, tc := range []struct{ root, path string }{{movies, "Film (2020)/Film (2020) - A.zh.srt"}, {movies, "Film (2020)/Subs/Film (2020) - B.en.forced.ass"}, {series, "Show/Season 01/Show.S01E01.zh.srt"}, {videos, "Trips/Walk.zh.srt"}} {
		put(t, filepath.Join(tc.root, filepath.FromSlash(tc.path)), "subtitle signal")
	}
	for _, tc := range []struct{ root, path string }{{movies, "Film (2020)/poster.jpg"}, {movies, "Film (2020)/fanart.jpg"}, {series, "Show/poster.jpg"}, {series, "Show/fanart.jpg"}, {series, "Show/season01-poster.jpg"}, {series, "Show/Season 01/Show.S01E01-thumb.jpg"}, {videos, "Trips/Walk-thumb.jpg"}} {
		fixtureArt(t, filepath.Join(tc.root, filepath.FromSlash(tc.path)))
	}
	for _, tc := range []struct {
		root               string
		id                 int64
		items, files, subs int
	}{{movies, movieID, 3, 4, 2}, {series, seriesID, 6, 4, 1}, {videos, videoID, 3, 3, 1}} {
		before := stableFixtureSnapshot(t, tc.root)
		if _, err := e.Scan(ctx, tc.id, false); err != nil {
			t.Fatal(err)
		}
		after := snapshot(t, tc.root)
		if !reflect.DeepEqual(before, after) {
			t.Fatalf("scan changed media tree %s", tc.root)
		}
		requireFixtureCount(t, d, tc.id, "SELECT count(*) FROM items WHERE library_id=?", tc.items)
		requireFixtureCount(t, d, tc.id, "SELECT count(*) FROM media_files f JOIN items i ON i.id=f.item_id WHERE i.library_id=?", tc.files)
		requireFixtureCount(t, d, tc.id, "SELECT count(*) FROM subtitles s JOIN media_files f ON f.id=s.media_file_id JOIN items i ON i.id=f.item_id WHERE i.library_id=?", tc.subs)
		requireFixtureCount(t, d, tc.id, "SELECT count(*) FROM media_files f JOIN items i ON i.id=f.item_id WHERE i.library_id=? AND f.is_default=1", map[int64]int{movieID: 3, seriesID: 3, videoID: 3}[tc.id])
		if _, err := e.Scan(ctx, tc.id, true); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(before, snapshot(t, tc.root)) {
			t.Fatal("full scan changed media tree")
		}
	}
	requireFixtureCount(t, d, seriesID, "SELECT count(*) FROM items WHERE library_id=? AND type='episode' AND episode_number=2 AND episode_end=3", 1)
	requireFixtureCount(t, d, videoID, "SELECT count(*) FROM items WHERE library_id=? AND title='Note'", 1)
	if withFFmpeg {
		requireFixtureCount(t, d, movieID, "SELECT count(*) FROM media_files f JOIN items i ON i.id=f.item_id WHERE i.library_id=? AND f.target_kind='local' AND video_codec='h264' AND audio_channels=2 AND duration_ms>7000", 3)
		requireFixtureCount(t, d, seriesID, "SELECT count(*) FROM items WHERE library_id=? AND thumb LIKE '%metadata%'", 2)
		requireFixtureCount(t, d, videoID, "SELECT count(*) FROM items WHERE library_id=? AND thumb LIKE '%metadata%'", 1)
		rows, err := d.Read.Query("SELECT thumb FROM items WHERE thumb LIKE '%metadata%'")
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		for rows.Next() {
			var path string
			if err = rows.Scan(&path); err != nil {
				t.Fatal(err)
			}
			if !strings.HasPrefix(path, d.DataDir+string(filepath.Separator)) {
				t.Fatalf("thumbnail escaped data directory: %s", path)
			}
			f, err := os.Open(path)
			if err != nil {
				t.Fatal(err)
			}
			cfg, _, err := image.DecodeConfig(f)
			_ = f.Close()
			if err != nil || cfg.Width != 640 {
				t.Fatalf("thumbnail dimensions: %+v %v", cfg, err)
			}
		}
	}
}

func TestGeneratedDemoLibraryMatchesManifest(t *testing.T) {
	base, err := filepath.Abs(filepath.Join("..", "..", "testdata", "library"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err = os.Stat(base); os.IsNotExist(err) {
		t.Skip("generated demo absent; run bash scripts/gen-fixtures.sh --quick to verify the complete demo library")
	}
	manifestPath := filepath.Join("..", "..", "testdata", "library-expected.json")
	raw, err := os.ReadFile(manifestPath)
	if err != nil {
		t.Fatal(err)
	}
	var manifest map[string]json.RawMessage
	if err = json.Unmarshal(raw, &manifest); err != nil {
		t.Fatal(err)
	}
	e, d, _, _ := scanTest(t, "movie")
	e.options.DisableMedia = false
	ctx := context.Background()
	for _, kind := range []string{"movies", "series", "videos"} {
		root := filepath.Join(base, kind)
		id := addFixtureLibrary(t, d, map[string]string{"movies": "movie", "series": "series", "videos": "video"}[kind], root)
		before := stableFixtureSnapshot(t, root)
		report, err := e.Scan(ctx, id, false)
		if err != nil {
			t.Fatalf("demo %s: %v", kind, err)
		}
		if !reflect.DeepEqual(before, snapshot(t, root)) {
			t.Fatalf("demo media directory was changed: %s", kind)
		}
		var expected struct{ Items, Versions, Subtitles int }
		if err = json.Unmarshal(manifest[kind], &expected); err != nil {
			t.Fatal(err)
		}
		requireFixtureCount(t, d, id, "SELECT count(*) FROM items WHERE library_id=?", expected.Items)
		requireFixtureCount(t, d, id, "SELECT count(*) FROM media_files f JOIN items i ON i.id=f.item_id WHERE i.library_id=?", expected.Versions)
		requireFixtureCount(t, d, id, "SELECT count(*) FROM subtitles s JOIN media_files f ON f.id=s.media_file_id JOIN items i ON i.id=f.item_id WHERE i.library_id=?", expected.Subtitles)
		t.Logf("%s: items=%d versions=%d subtitles=%d warnings=%d duration=%dms", kind, expected.Items, expected.Versions, expected.Subtitles, len(report.Warnings), report.DurationMs)
	}
	var probedRemote int
	if err = d.Read.QueryRow("SELECT count(*) FROM media_files WHERE target_kind IN ('http','hls','live') AND probed_at IS NOT NULL").Scan(&probedRemote); err != nil {
		t.Fatal(err)
	}
	if probedRemote != 0 {
		t.Fatal("scan probed a remote URL")
	}
	var hidden int
	if err = d.Read.QueryRow("SELECT count(*) FROM items WHERE type='video' AND title='Broken target' AND missing_since IS NOT NULL").Scan(&hidden); err != nil || hidden != 1 {
		t.Fatalf("missing local target remains visible: %d %v", hidden, err)
	}
	var counts string
	if err = d.Read.QueryRow("SELECT printf('%d/%d',(SELECT count(*) FROM items WHERE type='series'),(SELECT count(*) FROM items WHERE type='episode'))").Scan(&counts); err != nil {
		t.Fatal(err)
	}
	if counts != "4/8" {
		t.Fatalf("series/episodes %s", counts)
	}
}
