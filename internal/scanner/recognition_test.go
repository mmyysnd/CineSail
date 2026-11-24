package scanner

import (
	"bufio"
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func fixtureRows(t *testing.T, path string) [][]string {
	t.Helper()
	f, err := os.Open(filepath.Join("..", "..", "testdata", "naming", path))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var rows [][]string
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := sc.Text()
		if line != "" && !strings.HasPrefix(line, "#") {
			rows = append(rows, strings.Split(line, "\t"))
		}
	}
	if err := sc.Err(); err != nil {
		t.Fatal(err)
	}
	return rows
}

func TestCleanFixtures(t *testing.T) {
	for _, r := range fixtureRows(t, "clean.tsv") {
		t.Run(r[0], func(t *testing.T) {
			n := CleanName(r[0])
			y, _ := strconv.Atoi(r[2])
			p, _ := strconv.Atoi(r[4])
			if n.Title != r[1] || n.Year != y || n.VersionLabel != r[3] || n.PartNumber != p {
				t.Fatalf("got %+v, expected %v", n, r)
			}
		})
	}
}

func TestTechnicalFixtures(t *testing.T) {
	for _, r := range fixtureRows(t, "technical.tsv") {
		if n := CleanName(r[0]); n.Title != r[1] {
			t.Errorf("%s: %+v", r[0], n)
		}
	}
}
func TestLanguageFixtures(t *testing.T) {
	for _, r := range fixtureRows(t, "languages.tsv") {
		if got := NormalizeLanguage(r[0]); got != r[1] {
			t.Errorf("%s: %s want %s", r[0], got, r[1])
		}
	}
}

func TestImageCandidateFixtures(t *testing.T) {
	for _, r := range fixtureRows(t, "images.tsv") {
		t.Run(strings.Join(r, "/"), func(t *testing.T) {
			root := t.TempDir()
			kind := "series"
			dir := filepath.Join(root, "Show")
			itemType := "series"
			video := filepath.Join(dir, "Season 1", "Show.S01E01.mkv")
			image := filepath.Join(dir, filepath.FromSlash(r[2]))
			switch r[0] {
			case "movie-dedicated":
				kind = "movie"
				itemType = "movie"
				dir = filepath.Join(root, "Folder (2020)")
				video = filepath.Join(dir, "Movie (2020).mkv")
				image = filepath.Join(dir, filepath.FromSlash(r[2]))
			case "movie-mixed":
				kind = "movie"
				itemType = "movie"
				video = filepath.Join(root, "Movie (2020).mkv")
				image = filepath.Join(root, filepath.FromSlash(r[2]))
			case "season":
				itemType = "season"
			case "special":
				itemType = "season"
				video = filepath.Join(dir, "Specials", "Show.S00E01.mkv")
			case "episode":
				itemType = "episode"
				image = filepath.Join(filepath.Dir(video), filepath.FromSlash(r[2]))
			case "video":
				kind = "video"
				itemType = "video"
				video = filepath.Join(root, "Video.mkv")
				image = filepath.Join(root, filepath.FromSlash(r[2]))
			}
			result := Recognize(root, kind, []File{{Path: video, Size: 1}, {Path: image, Size: 1}}, true)
			found := false
			for _, item := range result.Items {
				if item.Type != itemType {
					continue
				}
				got := ""
				switch r[1] {
				case "poster":
					got = item.Poster
				case "backdrop":
					got = item.Backdrop
				case "thumb":
					got = item.Thumb
				}
				if got == image {
					found = true
				}
			}
			if !found {
				t.Fatalf("candidate %v missing: %+v", r, result)
			}
		})
	}
}
func TestEpisodeFixtures(t *testing.T) {
	for _, r := range fixtureRows(t, "episodes.tsv") {
		t.Run(r[0], func(t *testing.T) {
			e := ParseEpisode(r[0])
			s, _ := strconv.Atoi(r[1])
			n, _ := strconv.Atoi(r[2])
			end, _ := strconv.Atoi(r[3])
			if e.Season != s || e.Number != n || e.End != end || e.Title != r[4] || e.ShowTitle != r[5] {
				t.Fatalf("got %+v, expected %v", e, r)
			}
		})
	}
}
func TestSeasonFixtures(t *testing.T) {
	for _, r := range fixtureRows(t, "seasons.tsv") {
		n, _ := strconv.Atoi(r[1])
		if got := ParseSeason(r[0]); got != n {
			t.Errorf("%s: got %d want %d", r[0], got, n)
		}
	}
}
func TestSubtitleFixtures(t *testing.T) {
	for _, r := range fixtureRows(t, "subtitles.tsv") {
		s, ok := MatchSubtitle(r[0], r[1])
		if strconv.FormatBool(ok) != r[2] || s.Language != r[3] || strconv.FormatBool(s.IsDefault) != r[4] || strconv.FormatBool(s.IsForced) != r[5] || strconv.FormatBool(s.IsSDH) != r[6] || s.Title != r[7] {
			t.Errorf("%v: got %+v match %v", r, s, ok)
		}
	}
}
func TestSTRMFixtures(t *testing.T) {
	for _, r := range fixtureRows(t, "strm.tsv") {
		var content string
		if err := json.Unmarshal([]byte(r[0]), &content); err != nil {
			t.Fatal(err)
		}
		target, kind, err := ParseSTRM([]byte(content))
		if target != r[1] || kind != r[2] || strconv.FormatBool(err == nil) != r[3] {
			t.Errorf("%s: got %q %q %v", r[0], target, kind, err)
		}
	}
	if _, _, err := ParseSTRM(make([]byte, 16385)); err == nil {
		t.Fatal("oversized STRM accepted")
	}
}
func TestNFOFixtures(t *testing.T) {
	read := func(n string) []byte {
		b, e := os.ReadFile(filepath.Join("..", "..", "testdata", "naming", "nfo", n))
		if e != nil {
			t.Fatal(e)
		}
		return b
	}
	m, e := ParseNFO(read("movie.nfo"))
	if e != nil {
		t.Fatal(e)
	}
	if m.Title != "盗梦空间" || m.Year != 2010 || m.Rating != 9 || m.RuntimeMs != 8880000 || m.ExternalIDs["imdb"] != "tt1375666" || len(m.Genres) != 3 || len(m.Credits) != 3 || m.Collection != "梦境" {
		t.Fatalf("movie %+v", m)
	}
	m, e = ParseNFO(read("episodes.nfo"))
	if e != nil || m.Title != "起点" || m.Year != 2023 || m.SeasonNumber == nil || *m.SeasonNumber != 1 || m.EpisodeNumber == nil || *m.EpisodeNumber != 2 || m.EpisodeEnd != 3 {
		t.Fatalf("episodes %+v %v", m, e)
	}
	m, e = ParseNFO(read("url.nfo"))
	if e != nil || m.ExternalIDs["imdb"] != "tt1375666" {
		t.Fatalf("URL %+v %v", m, e)
	}
	if _, e = ParseNFO(read("broken.nfo")); e == nil {
		t.Fatal("broken XML accepted")
	}
	m, e = ParseNFO(read("tvshow.nfo"))
	if e != nil || m.Title != "Three Body" || m.Year != 2023 || m.Status != "ended" || m.ExternalIDs["tvdb"] != "12345" || m.Poster != "poster.jpg" || m.Backdrop != "fanart.jpg" {
		t.Fatalf("tvshow %+v %v", m, e)
	}
	m, e = ParseNFO(read("season.nfo"))
	if e != nil || m.Title != "First season" || m.SeasonNumber == nil || *m.SeasonNumber != 1 {
		t.Fatalf("season %+v %v", m, e)
	}
	m, e = ParseNFO(read("url-tmdb.nfo"))
	if e != nil || m.ExternalIDs["tmdb"] != "27205" {
		t.Fatalf("tmdb URL %+v %v", m, e)
	}
	m, e = ParseNFO(read("url-tvdb.nfo"))
	if e != nil || m.ExternalIDs["tvdb"] != "12345" {
		t.Fatalf("tvdb URL %+v %v", m, e)
	}
}
func TestTreeFixtures(t *testing.T) {
	for _, kind := range []string{"movies", "series"} {
		paths, e := filepath.Glob(filepath.Join("..", "..", "testdata", "naming", kind, "*.txt"))
		if e != nil {
			t.Fatal(e)
		}
		for _, p := range paths {
			t.Run(p, func(t *testing.T) {
				b, e := os.ReadFile(p)
				if e != nil {
					t.Fatal(e)
				}
				parts := strings.Split(string(b), "-- EXPECT --")
				var files []File
				root := filepath.Join(t.TempDir(), "library")
				for _, line := range strings.Split(parts[0], "\n") {
					if line == "" || strings.HasPrefix(line, "#") {
						continue
					}
					f := File{Path: filepath.Join(root, filepath.FromSlash(line)), Size: 1024}
					if strings.HasSuffix(line, ".strm") {
						f.Data = []byte("https://example.invalid/movie.mp4")
					}
					files = append(files, f)
				}
				k := "movie"
				if kind == "series" {
					k = "series"
				}
				result := Recognize(root, k, files, true)
				var got []string
				for _, i := range result.Items {
					got = append(got, i.Type+"|"+i.Title+"|"+strconv.Itoa(i.Year)+"|"+strconv.Itoa(len(i.Versions)))
				}
				expected := strings.TrimSpace(parts[1])
				if strings.Join(got, "\n") != expected {
					t.Fatalf("got:\n%s\nwant:\n%s", strings.Join(got, "\n"), expected)
				}
			})
		}
	}
}
