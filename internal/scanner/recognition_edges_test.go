package scanner

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestTechnicalWordsAreIndependent(t *testing.T) {
	for _, input := range []string{"The Webcam", "The Remuxing", "Podcast HDRadio", "X264th", "The Atmosphere"} {
		if got := CleanName(input).Title; got != input {
			t.Errorf("%q becomes %q", input, got)
		}
	}
}
func TestEveryTechnicalToken(t *testing.T) {
	tokens := []string{"2160p", "1080p", "1080i", "720p", "576p", "480p", "4k", "uhd", "8k", "bluray", "blu-ray", "bdrip", "brrip", "bdremux", "remux", "web-dl", "webdl", "webrip", "web", "hdtv", "dvdrip", "dvd", "hdrip", "hdcam", "cam", "x264", "x265", "h264", "h265", "h.264", "h.265", "hevc", "avc", "av1", "xvid", "divx", "10bit", "hdr", "hdr10", "hdr10+", "dv", "dovi", "sdr", "dts", "dts-hd", "truehd", "atmos", "ddp", "dd5.1", "aac", "ac3", "eac3", "flac", "proper", "repack", "extended", "unrated", "directors cut", "remastered", "imax", "3d"}
	for _, token := range tokens {
		if n := CleanName("Title." + token + ".GROUP"); n.Title != "Title" {
			t.Errorf("%s: %+v", token, n)
		}
	}
}
func TestEveryLanguageAlias(t *testing.T) {
	aliases := map[string]string{
		"zh chi zho": "zh",
		"chs sc zh-cn zh-sg zh-hans zh-Hans-TW gb 简 简体 简中 简体中文 簡 簡體 簡中 簡體中文":    "zh-Hans",
		"cht tc zh-tw zh-hk zh-mo zh-hant zh_Hant_CN big5 繁 繁体 繁體 繁中 繁体中文 繁體中文": "zh-Hant",
		"en eng english 英 英文": "en", "ja jpn jp 日 日文": "ja", "ko kor kr 韩 韩文": "ko",
		"chs&eng chs-eng zh+en 简英 中英 双语": "zh-Hans", "fre fra fr": "fr", "ger deu de": "de",
	}
	for group, want := range aliases {
		for _, alias := range strings.Fields(group) {
			if got := NormalizeLanguage(alias); got != want {
				t.Errorf("%s: %s want %s", alias, got, want)
			}
		}
	}
}
func TestIgnoredDirectoriesAndFiles(t *testing.T) {
	for _, name := range []string{".hidden", "@eaDir", "#recycle", "$RECYCLE.BIN", "System Volume Information", "lost+found", ".@__thumb", "extras", "extra", "featurettes", "behind the scenes", "deleted scenes", "interviews", "scenes", "shorts", "trailers", "samples", "sample", "other", "backdrops", "theme-music", "花絮", "特典", "预告", "预告片"} {
		if !IgnoreDirectory(name) {
			t.Errorf("directory %s", name)
		}
	}
	for _, name := range []string{"movie-trailer.mkv", "movie.trailer.mkv", "movie_trailer.mkv", "movie-sample.mp4", "movie.sample.mp4", "movie-behindthescenes.mkv", "movie-deleted.mkv", "movie-featurette.mkv", "movie-interview.mkv", "movie-scene.mkv", "movie-short.mkv", "movie-other.mkv", "movie sample.mkv", "movie.mp4.part", "movie.tmp", "movie.!qb", "movie.crdownload", "movie.download", "movie.aria2"} {
		if !IgnoreFile(name, 1024) {
			t.Errorf("file %s", name)
		}
	}
	if IgnoreFile("My Sample Collection.mkv", 301*1024*1024) {
		t.Error("full size film containing sample ignored")
	}
	if !IgnoreFile("Movie.mkv", 0) {
		t.Error("empty video accepted")
	}
}
func testFiles(root string, paths ...string) []File {
	var files []File
	for _, p := range paths {
		files = append(files, File{Path: filepath.Join(root, filepath.FromSlash(p)), Size: 1024})
	}
	return files
}
func TestMovieGroupingAndSubtitleOwnership(t *testing.T) {
	root := t.TempDir()
	files := testFiles(root, "Movie (2010).mkv", "Movie (2010).1080p.mkv", "Movie (2010).1080p.en.srt", "Movie (2010).zh.srt", "Movie (2010)-poster.PNG", "Movie (2010)-poster.jpg", "Movie (2010)-fanart.jpg", "Separate/Name.mkv", "Separate/arbitrary.en.srt")
	r := Recognize(root, "movie", files, true)
	if len(r.Items) != 2 {
		t.Fatalf("%+v", r)
	}
	movie := r.Items[0]
	if len(movie.Versions) != 2 || len(movie.Versions[0].Subtitles) != 1 || len(movie.Versions[1].Subtitles) != 1 {
		t.Fatalf("ownership %+v", movie)
	}
	if !strings.HasSuffix(movie.Poster, "-poster.jpg") {
		t.Fatalf("image priority %s", movie.Poster)
	}
	if r.Items[1].Title != "Separate" || len(r.Items[1].Versions[0].Subtitles) != 1 {
		t.Fatalf("dedicated %+v", r.Items[1])
	}
}
func TestMovieNFOAndBadNFOFallback(t *testing.T) {
	root := t.TempDir()
	files := testFiles(root, "Folder (2000)/Video.mkv", "Folder (2000)/Video.nfo", "Folder (2000)/movie.nfo", "Folder (2000)/NFO-poster.png")
	files[1].Data = []byte(`<movie><title>Preferred</title><year>2010</year><thumb aspect="poster">NFO-poster.png</thumb><actor><name>A</name><thumb>https://example.invalid/a.jpg</thumb></actor></movie>`)
	files[2].Data = []byte(`<movie><title>Lower priority</title></movie>`)
	r := Recognize(root, "movie", files, true)
	if len(r.Items) != 1 || r.Items[0].Title != "Preferred" || r.Items[0].Year != 2010 || r.Items[0].Poster == "" || r.Items[0].Metadata.Credits[0].Image != "" {
		t.Fatalf("%+v", r)
	}
	files[1].Data = []byte(`<movie><title>Bad`)
	files[2].Data = nil
	r = Recognize(root, "movie", files, true)
	if r.Items[0].Title != "Folder" || len(r.Warnings) != 1 {
		t.Fatalf("fallback %+v", r)
	}
	r = Recognize(root, "movie", files, false)
	if r.Items[0].Title != "Folder" || r.Items[0].Poster != "" || len(r.Warnings) != 0 {
		t.Fatalf("disabled local metadata %+v", r)
	}
}
func TestSeriesRulesAndNFOOverrides(t *testing.T) {
	root := t.TempDir()
	files := testFiles(root, "Show (2020)/Season 1/A.S02E03E04.mkv", "Show (2020)/Season 1/A.S02E03E04.nfo", "Show (2020)/Season 1/A.S02E03E04-thumb.jpg", "Show (2020)/Season 1/Unnumbered.mkv", "Show (2020)/Season 1/Zzz.mkv", "Show (2020)/Specials/S00E01.mkv", "Show (2020)/poster.jpg", "Root.Show.S01E02.mkv", "Unknown.mkv")
	files[1].Data = []byte(`<episodedetails><title>NFO title</title><season>3</season><episode>5</episode></episodedetails><episodedetails><episode>6</episode></episodedetails>`)
	r := Recognize(root, "series", files, true)
	var series, episodes, unnumbered int
	for _, i := range r.Items {
		if i.Type == "series" {
			series++
		}
		if i.Type == "season" && i.Poster == "" && i.SeriesPath == filepath.Join(root, "Show (2020)") {
			t.Error("season poster did not fall back")
		}
		if i.Type == "episode" {
			episodes++
			if i.EpisodeNumber >= 1000 {
				unnumbered++
			}
			if i.Title == "NFO title" && (i.SeasonNumber != 3 || i.EpisodeNumber != 5 || i.EpisodeEnd != 6 || i.Thumb == "") {
				t.Fatalf("NFO override %+v", i)
			}
		}
	}
	if series != 2 || episodes != 5 || unnumbered != 2 {
		t.Fatalf("series=%d episodes=%d unnumbered=%d %+v", series, episodes, unnumbered, r)
	}
}
func TestVideoIsNotCleanedOrMerged(t *testing.T) {
	root := t.TempDir()
	files := testFiles(root, "Trips/Nested/Trip_2020.1080p.mp4", "Trips/Nested/Trip_2020.1080p.mkv", "Trips/Nested/Trip_2020.1080p.nfo", "Trips/Nested/Trip_2020.1080p-thumb.jpg")
	files[2].Data = []byte(`<movie><title>Wrong</title></movie>`)
	r := Recognize(root, "video", files, true)
	if len(r.Items) != 2 {
		t.Fatal(r)
	}
	for _, i := range r.Items {
		if i.Title != "Trip 2020.1080p" || i.Metadata.Source != "filename" || len(i.Genres) != 1 || i.Genres[0] != "Trips" || i.Thumb == "" {
			t.Fatalf("%+v", i)
		}
	}
}
func TestRejectResolutionAndCodecEpisodeNumbers(t *testing.T) {
	for _, name := range []string{"720.mkv", "480.mkv", "264.mkv", "265.mkv", "Title - 720", "[1080]", "2160p.mkv", "2020.mkv"} {
		if e := ParseEpisode(name); e.Number != 0 {
			t.Errorf("%s: %+v", name, e)
		}
	}
}

func TestNFOExplicitOutsideImagesRemainReadOnlyCandidates(t *testing.T) {
	parent := t.TempDir()
	root := filepath.Join(parent, "media")
	portrait := filepath.Join(parent, "portrait.jpg")
	poster := filepath.Join(parent, "poster.jpg")
	nfoPath := filepath.Join(root, "Film.nfo")
	data := []byte(`<movie><title>Film</title><thumb aspect="poster">` + poster + `</thumb><fanart><thumb>https://example.invalid/ignored.jpg</thumb></fanart><actor><name>Actor</name><thumb>` + portrait + `</thumb></actor></movie>`)
	paths := NFOImagePaths(data, nfoPath)
	if len(paths) != 2 || paths[0] != poster || paths[1] != portrait {
		t.Fatalf("paths %v", paths)
	}
	files := testFiles(root, "Film.mkv", "Film.nfo")
	files[1].Data = data
	files = append(files, File{Path: portrait, Size: 1}, File{Path: poster, Size: 1}, File{Path: filepath.Join(parent, "NeverScan.mkv"), Size: 1})
	r := Recognize(root, "movie", files, true)
	if len(r.Items) != 1 || r.Items[0].Poster != poster || r.Items[0].Metadata.Credits[0].Image != portrait {
		t.Fatalf("%+v", r)
	}
}
func TestVersionFallbackLabels(t *testing.T) {
	cases := []struct{ paths, want []string }{{[]string{"Movie - 1080p.mkv", "Movie - 4K HDR.mkv"}, []string{"1080p", "4K HDR"}}, {[]string{"Film.1080p.mkv", "Film.720p.mkv"}, []string{"1080p", "720p"}}, {[]string{"中文影片 - 导演版.mkv", "中文影片 - 剧场版.mkv"}, []string{"导演版", "剧场版"}}, {[]string{"Movie.mkv", "Movie.mp4"}, []string{"Movie", "Movie"}}, {[]string{"Single.mkv"}, []string{"Single"}}, {[]string{"Title.Director.mkv", "Title.Directors.mkv"}, []string{"Director", "Directors"}}}
	for _, c := range cases {
		got := VersionFallbackLabels(c.paths)
		if strings.Join(got, "|") != strings.Join(c.want, "|") {
			t.Errorf("%v -> %v want %v", c.paths, got, c.want)
		}
	}
}
func TestIgnoreMarkersExcludeTheirWholeSubtree(t *testing.T) {
	root := t.TempDir()
	files := testFiles(root, "Kept.mkv", "Excluded/.ignore", "Excluded/Film.mkv", "Excluded/More/Episode.mkv", "Other/.nomedia", "Other/Film.mkv")
	r := Recognize(root, "video", files, true)
	if len(r.Items) != 1 || r.Items[0].Title != "Kept" {
		t.Fatalf("%+v", r)
	}
}

func TestMultiversionEpisodeTriesEveryThumbnailAndNFO(t *testing.T) {
	root := t.TempDir()
	files := testFiles(root, "Show/Season 1/Show.S01E01.strm", "Show/Season 1/Show.S01E01 - Alt.strm", "Show/Season 1/Show.S01E01-thumb.jpg", "Show/Season 1/Show.S01E01.nfo")
	files[0].Data = []byte("https://example.invalid/one.mp4")
	files[1].Data = []byte("https://example.invalid/alt.mp4")
	files[3].Data = []byte(`<episodedetails><title>Shared metadata</title></episodedetails>`)
	r := Recognize(root, "series", files, true)
	if len(r.Items) != 3 {
		t.Fatal(r)
	}
	episode := r.Items[2]
	if len(episode.Versions) != 2 || episode.Thumb != files[2].Path || episode.Title != "Shared metadata" {
		t.Fatalf("%+v", episode)
	}
}

func TestLanguageISOCodesAndRegions(t *testing.T) {
	for input, want := range map[string]string{"kaz": "kk", "arm": "hy", "wel": "cy", "eus": "eu", "ast": "ast", "en-us": "en-US", "pt-br": "pt-BR", "sr-latn-rs": "sr-Latn-RS", "und": "", "xx": "", "unknown": ""} {
		if got := NormalizeLanguage(input); got != want {
			t.Errorf("%s: got %s want %s", input, got, want)
		}
	}
}
func TestNonfiniteNFOValuesDoNotPoisonScanJSON(t *testing.T) {
	m, err := ParseNFO([]byte(`<movie><title>Valid title</title><rating>NaN</rating><runtime>+Inf</runtime></movie>`))
	if err != nil || m.Title != "Valid title" || m.Rating != 0 || m.RuntimeMs != 0 {
		t.Fatalf("%+v %v", m, err)
	}
}

func TestMovieYearsFallBackFromGroupedFiles(t *testing.T) {
	cases := []struct {
		name      string
		paths     []string
		wantTitle string
		wantYear  int
	}{{"mixed-first-version-has-no-year", []string{"Film.1080p.mkv", "Film.2010.720p.mkv"}, "Film", 2010}, {"dedicated-folder-has-no-year", []string{"Film/Movie.2010.720p.mkv"}, "Film", 2010}}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			root := t.TempDir()
			r := Recognize(root, "movie", testFiles(root, c.paths...), true)
			if len(r.Items) != 1 || r.Items[0].Title != c.wantTitle || r.Items[0].Year != c.wantYear {
				t.Fatalf("%+v", r)
			}
		})
	}
}
func TestDedicatedWildcardYearCannotMergeTwoKnownYears(t *testing.T) {
	root := t.TempDir()
	r := Recognize(root, "movie", testFiles(root, "Collection/Film.1080p.mkv", "Collection/Film.2010.720p.mkv", "Collection/Film.2020.720p.mkv"), true)
	if len(r.Items) != 2 || r.Items[0].Year != 2010 || r.Items[1].Year != 2020 || len(r.Items[0].Versions) != 2 || len(r.Items[1].Versions) != 1 {
		t.Fatalf("%+v", r)
	}
}

func TestChineseNumbersUpToHundreds(t *testing.T) {
	for _, tc := range []struct {
		input string
		want  int
	}{
		{"第三十集.mkv", 30},
		{"第四十五话.mkv", 45},
		{"第九十九回.mkv", 99},
		{"第一百集.mkv", 100},
		{"第一百零一集.mkv", 101},
		{"第一百一十集.mkv", 110},
		{"第一百一集.mkv", 110},
		{"第一百十五集.mkv", 115},
		{"第二百二十三话.mkv", 223},
		{"第两百集.mkv", 200},
		{"第九百九十九回.mkv", 999},
	} {
		if ep := ParseEpisode(tc.input); ep.Number != tc.want {
			t.Errorf("ParseEpisode(%q) = %d, want %d", tc.input, ep.Number, tc.want)
		}
	}
	if got := ParseSeason("第三十季"); got != 30 {
		t.Errorf("ParseSeason(第三十季) = %d, want 30", got)
	}
	for _, invalid := range []string{"", "百", "十百", "二十十", "一百百", "零一", "零十", "二十零", "一百零", "一百零十", "一百零零一", "一二"} {
		if got := chineseNumber(invalid); got != -1 {
			t.Errorf("chineseNumber(%q) = %d, want -1", invalid, got)
		}
	}
}
