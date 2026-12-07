package scanner

import (
	"fmt"
	"path/filepath"
	"sort"
	"strings"

	"github.com/mmyysnd/CineSail/internal/plugin"
)

// Override 让媒体识别插件改写一个视频文件的文件名识别结果；返回 nil 表示不改。
type Override func(kind string, file File, guess plugin.Guess) *plugin.Guess

type recognitionInventory struct {
	root      string
	files     []File
	byPath    map[string]File
	subtitles map[string][]File
	warnings  []Warning
	localMeta bool
	kind      string
	override  Override
	guesses   map[string]*plugin.Guess
}

// guess 返回插件对这个文件的改写（每个文件只问一次）。
func (inv *recognitionInventory) guess(path string) *plugin.Guess {
	if inv.override == nil {
		return nil
	}
	key := pathKey(path)
	if g, ok := inv.guesses[key]; ok {
		return g
	}
	file, ok := inv.find(path)
	if !ok {
		file = File{Path: path}
	}
	var base plugin.Guess
	if inv.kind == "series" {
		episode := ParseEpisode(path)
		show := CleanName(episode.ShowTitle)
		if rel, err := filepath.Rel(inv.root, path); err == nil {
			if parts := strings.Split(rel, string(filepath.Separator)); len(parts) > 1 {
				show = CleanName(parts[0])
			}
		}
		base = plugin.Guess{Title: show.Title, Year: show.Year, VersionLabel: CleanName(path).VersionLabel}
		if episode.Season >= 0 {
			base.Season = &episode.Season
		}
		if episode.Number > 0 {
			base.Episode = &episode.Number
		}
		if episode.End > 0 {
			base.EpisodeEnd = &episode.End
		}
	} else {
		name := CleanName(path)
		base = plugin.Guess{Title: name.Title, Year: name.Year, VersionLabel: name.VersionLabel}
	}
	g := inv.override(inv.kind, file, base)
	if inv.guesses == nil {
		inv.guesses = map[string]*plugin.Guess{}
	}
	inv.guesses[key] = g
	return g
}

// clean 是 CleanName 加上插件的改写。
func (inv *recognitionInventory) clean(path string) Name {
	name := CleanName(path)
	if g := inv.guess(path); g != nil {
		if g.Title != "" && inv.kind != "series" {
			name.Title = g.Title
		}
		if g.Year != 0 && inv.kind != "series" {
			name.Year = g.Year
		}
		if g.VersionLabel != "" {
			name.VersionLabel = g.VersionLabel
		}
	}
	return name
}

// mergeIDs 把插件给出的外部编号并进条目（已有的键不覆盖）。
func mergeIDs(item *Item, ids map[string]string) {
	for key, value := range ids {
		if item.Metadata.ExternalIDs == nil {
			item.Metadata.ExternalIDs = map[string]string{}
		}
		if item.Metadata.ExternalIDs[key] == "" {
			item.Metadata.ExternalIDs[key] = value
		}
	}
}

func pathKey(path string) string { return strings.ToLower(filepath.Clean(path)) }
func newInventory(root string, files []File, localMeta bool) *recognitionInventory {
	inv := &recognitionInventory{root: filepath.Clean(root), byPath: map[string]File{}, subtitles: map[string][]File{}, localMeta: localMeta}
	var excluded []string
	for _, f := range files {
		if strings.EqualFold(filepath.Base(f.Path), ".ignore") || strings.EqualFold(filepath.Base(f.Path), ".nomedia") {
			excluded = append(excluded, filepath.Dir(f.Path))
		}
	}
	for _, f := range files {
		rel, err := filepath.Rel(root, f.Path)
		if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			if IsImage(f.Path) {
				inv.files = append(inv.files, f)
				inv.byPath[pathKey(f.Path)] = f
			}
			continue
		}
		skip := false
		for _, dir := range excluded {
			rel, err := filepath.Rel(dir, f.Path)
			if err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
				skip = true
				break
			}
		}
		components := strings.Split(rel, string(filepath.Separator))
		for _, part := range components[:len(components)-1] {
			if IgnoreDirectory(part) {
				skip = true
				break
			}
		}
		if skip || IgnoreFile(filepath.Base(f.Path), f.Size) {
			continue
		}
		switch ext(f.Path) {
		case "iso", "sup", "idx", "sub":
			inv.warnings = append(inv.warnings, Warning{Code: "unsupported_format", Path: f.Path})
			continue
		}
		inv.files = append(inv.files, f)
		inv.byPath[pathKey(f.Path)] = f
	}
	sort.Slice(inv.files, func(i, j int) bool { return inv.files[i].Path < inv.files[j].Path })
	for _, file := range inv.files {
		if IsSubtitle(file.Path) {
			dir := pathKey(filepath.Dir(file.Path))
			inv.subtitles[dir] = append(inv.subtitles[dir], file)
			parent := filepath.Dir(dir)
			if dir != parent && subtitleDirectory(parent, dir) {
				inv.subtitles[parent] = append(inv.subtitles[parent], file)
			}
		}
	}
	return inv
}
func (inv *recognitionInventory) find(path string) (File, bool) {
	f, ok := inv.byPath[pathKey(path)]
	return f, ok
}
func (inv *recognitionInventory) nfo(dir string, candidates ...string) Metadata {
	if !inv.localMeta {
		return Metadata{Source: "filename"}
	}
	for _, candidate := range candidates {
		f, ok := inv.find(filepath.Join(dir, candidate))
		if !ok || len(f.Data) == 0 {
			continue
		}
		m, err := ParseNFO(f.Data)
		if err != nil {
			inv.warnings = append(inv.warnings, Warning{Code: "nfo_invalid", Path: f.Path})
			continue
		}
		m.Poster = inv.localPath(dir, m.Poster)
		m.Backdrop = inv.localPath(dir, m.Backdrop)
		for i := range m.Credits {
			m.Credits[i].Image = inv.localPath(dir, m.Credits[i].Image)
		}
		return m
	}
	return Metadata{Source: "filename"}
}
func (inv *recognitionInventory) localPath(dir, path string) string {
	path = nfoLocalPath(dir, path)
	if f, ok := inv.find(path); ok && IsImage(f.Path) {
		return f.Path
	}
	return ""
}
func (inv *recognitionInventory) image(dir string, names ...string) string {
	if !inv.localMeta {
		return ""
	}
	for _, name := range names {
		for _, extension := range []string{"jpg", "jpeg", "png", "webp"} {
			if f, ok := inv.find(filepath.Join(dir, name+"."+extension)); ok {
				return f.Path
			}
		}
	}
	return ""
}
func (inv *recognitionInventory) version(f File) (Version, bool) {
	v := Version{Path: f.Path, Size: f.Size, Mtime: f.Mtime}
	if inv.kind != "video" {
		n := inv.clean(f.Path)
		v.VersionLabel = n.VersionLabel
		v.PartNumber = n.PartNumber
	}
	if ext(f.Path) == "strm" {
		target, kind, err := ParseSTRM(f.Data)
		if err != nil {
			inv.warnings = append(inv.warnings, Warning{Code: "strm_invalid", Path: f.Path})
			return Version{}, false
		}
		v.IsStrm = true
		v.Target = target
		v.TargetKind = kind
	}
	return v, true
}

// folderVersionLabel 识别专属电影文件夹内形如 "<文件夹名> - <版本标注>" 的 Jellyfin 风格命名。
func folderVersionLabel(folderName, filePath string) string {
	base := stem(filePath)
	prefix := folderName + " - "
	if len(base) <= len(prefix) || !strings.EqualFold(base[:len(prefix)], prefix) {
		return ""
	}
	return parseExplicitLabel(base[len(prefix):])
}
func applyMetadata(item *Item, m Metadata) {
	item.Metadata = m
	if m.Title != "" {
		item.Title = m.Title
	}
	if m.Year != 0 {
		item.Year = m.Year
	}
	if len(m.Genres) > 0 {
		item.Genres = m.Genres
	}
	if item.Poster == "" {
		item.Poster = m.Poster
	}
	if item.Backdrop == "" {
		item.Backdrop = m.Backdrop
	}
}
func (inv *recognitionInventory) assignSubtitles(versions []Version, dedicated bool) {
	if len(versions) == 1 {
		associateSubtitles(versions, inv.subtitles[pathKey(filepath.Dir(versions[0].Path))], dedicated)
		return
	}
	byDir := map[string]bool{}
	unique := map[string]File{}
	for _, version := range versions {
		dir := pathKey(filepath.Dir(version.Path))
		if byDir[dir] {
			continue
		}
		byDir[dir] = true
		for _, file := range inv.subtitles[dir] {
			unique[file.Path] = file
		}
	}
	files := make([]File, 0, len(unique))
	for _, file := range unique {
		files = append(files, file)
	}
	sort.Slice(files, func(i, j int) bool { return files[i].Path < files[j].Path })
	associateSubtitles(versions, files, dedicated)
}

// Recognize maps a complete read-only recognitionInventory to movie, series or video items.
func Recognize(root, kind string, files []File, localMeta bool) Result {
	return RecognizeWith(root, kind, files, localMeta, nil)
}

// RecognizeWith 与 Recognize 相同，另外在内置文件名规则之后、归组之前询问媒体识别插件。
// NFO 的内容始终优先于插件的结果；普通视频分类不询问。
func RecognizeWith(root, kind string, files []File, localMeta bool, override Override) Result {
	inv := newInventory(root, files, localMeta)
	inv.kind = kind
	if kind == "movie" || kind == "series" {
		inv.override = override
	}
	var items []Item
	switch kind {
	case "movie":
		items = inv.movies()
	case "series":
		items = inv.series()
	case "video":
		items = inv.videos()
	default:
		inv.warnings = append(inv.warnings, Warning{Code: "invalid_kind", Path: root})
	}
	return Result{Items: items, Warnings: inv.warnings}
}

func (inv *recognitionInventory) movies() []Item {
	directories := map[string][]File{}
	for _, f := range inv.files {
		if IsVideo(f.Path) {
			directories[filepath.Dir(f.Path)] = append(directories[filepath.Dir(f.Path)], f)
		}
	}
	var dirs []string
	for d := range directories {
		dirs = append(dirs, d)
	}
	sort.Strings(dirs)
	var items []Item
	for _, dir := range dirs {
		files := directories[dir]
		dedicated := pathKey(dir) != pathKey(inv.root)
		if dedicated && len(files) > 1 {
			same := true
			prefix := true
			first := inv.clean(files[0].Path)
			knownYear := first.Year
			for _, f := range files {
				parsed := inv.clean(f.Path)
				if NormalizeTitle(first.Title) != NormalizeTitle(parsed.Title) || (knownYear != 0 && parsed.Year != 0 && knownYear != parsed.Year) {
					same = false
				}
				if parsed.Year != 0 && knownYear == 0 {
					knownYear = parsed.Year
				}
				if !strings.HasPrefix(strings.ToLower(filepath.Base(f.Path)), strings.ToLower(filepath.Base(dir))) {
					prefix = false
				}
			}
			dedicated = same || prefix
		}
		var groups [][]File
		if dedicated {
			groups = [][]File{files}
		} else {
			var names []Name
			byTitle := map[string][]int{}
			for _, f := range files {
				n := inv.clean(f.Path)
				title := NormalizeTitle(n.Title)
				found := -1
				for _, i := range byTitle[title] {
					if names[i].Year == n.Year || names[i].Year == 0 || n.Year == 0 {
						found = i
						break
					}
				}
				if found < 0 {
					byTitle[title] = append(byTitle[title], len(groups))
					groups = append(groups, []File{f})
					names = append(names, n)
				} else {
					groups[found] = append(groups[found], f)
					if names[found].Year == 0 {
						names[found].Year = n.Year
					}
				}
			}
		}
		for _, group := range groups {
			first := group[0]
			name := inv.clean(first.Path)
			identity := first.Path
			if dedicated {
				name = CleanName(filepath.Base(dir))
				identity = dir
				for _, f := range group {
					if g := inv.guess(f.Path); g != nil && (g.Title != "" || g.Year != 0) {
						if g.Title != "" {
							name.Title = g.Title
						}
						if g.Year != 0 {
							name.Year = g.Year
						}
						break
					}
				}
			}
			if name.Year == 0 {
				for _, f := range group {
					if year := inv.clean(f.Path).Year; year != 0 {
						name.Year = year
						break
					}
				}
			}
			item := Item{Type: "movie", Path: identity, Title: name.Title, Year: name.Year}
			folderName := filepath.Base(dir)
			for _, f := range group {
				if v, ok := inv.version(f); ok {
					if dedicated && v.VersionLabel == "" && v.PartNumber == 0 {
						v.VersionLabel = folderVersionLabel(folderName, f.Path)
					}
					item.Versions = append(item.Versions, v)
				}
			}
			if len(item.Versions) == 0 {
				continue
			}
			var nfos []string
			var posters, backdrops []string
			for _, f := range group {
				base := stem(f.Path)
				nfos = append(nfos, base+".nfo")
				posters = append(posters, base+"-poster")
				backdrops = append(backdrops, base+"-fanart", base+"-backdrop")
				if !dedicated {
					posters = append(posters, base)
				}
			}
			if dedicated {
				nfos = append(nfos, "movie.nfo")
				posters = append([]string{"poster", "folder", "cover", "movie"}, posters...)
				posters = append(posters, filepath.Base(dir)+"-poster")
				backdrops = append([]string{"fanart", "backdrop", "background", "art"}, backdrops...)
			}
			item.Poster = inv.image(dir, posters...)
			item.Backdrop = inv.image(dir, backdrops...)
			applyMetadata(&item, inv.nfo(dir, nfos...))
			for _, f := range group {
				if g := inv.guess(f.Path); g != nil {
					mergeIDs(&item, g.ExternalIDs)
				}
			}
			inv.assignSubtitles(item.Versions, dedicated && len(item.Versions) == 1)
			items = append(items, item)
		}
	}
	sort.Slice(items, func(i, j int) bool { return items[i].Path < items[j].Path })
	return items
}

func (inv *recognitionInventory) videos() []Item {
	var items []Item
	for _, f := range inv.files {
		if !IsVideo(f.Path) {
			continue
		}
		v, ok := inv.version(f)
		if !ok {
			continue
		}
		item := Item{Type: "video", Path: f.Path, Title: strings.ReplaceAll(stem(f.Path), "_", " "), Metadata: Metadata{Source: "filename"}, Versions: []Version{v}}
		rel, _ := filepath.Rel(inv.root, f.Path)
		parts := strings.Split(rel, string(filepath.Separator))
		if len(parts) > 1 {
			item.Genres = []string{parts[0]}
		}
		base := stem(f.Path)
		item.Thumb = inv.image(filepath.Dir(f.Path), base+"-thumb", base, base+"-poster")
		inv.assignSubtitles(item.Versions, false)
		items = append(items, item)
	}
	return items
}

type episodeFile struct {
	file      File
	parsed    Episode
	meta      Metadata
	season    int
	seasonDir string
}

func (inv *recognitionInventory) series() []Item {
	shows := map[string][]episodeFile{}
	showNames := map[string]Name{}
	showDirs := map[string]string{}
	showIDs := map[string]map[string]string{}
	for _, f := range inv.files {
		if !IsVideo(f.Path) {
			continue
		}
		rel, _ := filepath.Rel(inv.root, f.Path)
		parts := strings.Split(rel, string(filepath.Separator))
		parsed := ParseEpisode(f.Path)
		guess := inv.guess(f.Path)
		if guess != nil {
			if guess.Season != nil && *guess.Season >= 0 {
				parsed.Season = *guess.Season
			}
			if guess.Episode != nil && *guess.Episode > 0 {
				parsed.Number, parsed.End = *guess.Episode, 0
			}
			if guess.EpisodeEnd != nil && *guess.EpisodeEnd > parsed.Number {
				parsed.End = *guess.EpisodeEnd
			}
			if guess.Title != "" && parsed.ShowTitle == "" {
				parsed.ShowTitle = guess.Title
			}
		}
		showPath := ""
		showDir := ""
		seasonDir := ""
		season := -1
		name := Name{}
		if len(parts) == 1 {
			if parsed.Season < 0 || parsed.Number == 0 || parsed.ShowTitle == "" {
				inv.warnings = append(inv.warnings, Warning{Code: "episode_unrecognized", Path: f.Path})
				continue
			}
			name = CleanName(parsed.ShowTitle)
			showPath = filepath.Join(inv.root, NormalizeTitle(name.Title))
			showDir = inv.root
		} else {
			showPath = filepath.Join(inv.root, parts[0])
			showDir = showPath
			name = CleanName(parts[0])
			if len(parts) > 2 {
				seasonDir = filepath.Join(showPath, parts[1])
				season = ParseSeason(parts[1])
			}
		}
		if parsed.Season >= 0 {
			season = parsed.Season
		}
		if season < 0 {
			season = 1
		}
		if guess != nil {
			if guess.Title != "" {
				name.Title = guess.Title
			}
			if guess.Year != 0 {
				name.Year = guess.Year
			}
			for key, value := range guess.ExternalIDs {
				if showIDs[showPath] == nil {
					showIDs[showPath] = map[string]string{}
				}
				showIDs[showPath][key] = value
			}
		}
		meta := inv.nfo(filepath.Dir(f.Path), stem(f.Path)+".nfo")
		if meta.SeasonNumber != nil {
			season = *meta.SeasonNumber
		}
		if meta.EpisodeNumber != nil {
			parsed.Number = *meta.EpisodeNumber
		}
		if meta.EpisodeEnd > 0 {
			parsed.End = meta.EpisodeEnd
		}
		showNames[showPath] = name
		showDirs[showPath] = showDir
		shows[showPath] = append(shows[showPath], episodeFile{file: f, parsed: parsed, meta: meta, season: season, seasonDir: seasonDir})
	}
	var paths []string
	for p := range shows {
		paths = append(paths, p)
	}
	sort.Strings(paths)
	var result []Item
	for _, showPath := range paths {
		records := shows[showPath]
		showDir := showDirs[showPath]
		name := showNames[showPath]
		series := Item{Type: "series", Path: showPath, Title: name.Title, Year: name.Year}
		if showDir != inv.root {
			series.Poster = inv.image(showDir, "poster", "folder", "cover", "show")
			series.Backdrop = inv.image(showDir, "fanart", "backdrop", "background", "art")
			applyMetadata(&series, inv.nfo(showDir, "tvshow.nfo"))
		} else {
			series.Metadata.Source = "filename"
		}
		mergeIDs(&series, showIDs[showPath])
		seasons := map[int][]episodeFile{}
		for _, r := range records {
			seasons[r.season] = append(seasons[r.season], r)
		}
		var numbers []int
		for n := range seasons {
			numbers = append(numbers, n)
		}
		sort.Ints(numbers)
		var children []Item
		for _, number := range numbers {
			rs := seasons[number]
			sort.Slice(rs, func(i, j int) bool { return rs[i].file.Path < rs[j].file.Path })
			seasonDir := ""
			for _, r := range rs {
				if r.seasonDir != "" && ParseSeason(filepath.Base(r.seasonDir)) == number {
					seasonDir = r.seasonDir
					break
				}
			}
			seasonPath := seasonDir
			if seasonPath == "" {
				seasonPath = filepath.Join(showPath, fmt.Sprintf("season:%d", number))
			}
			season := Item{Type: "season", Path: seasonPath, ParentPath: showPath, SeriesPath: showPath, Title: fmt.Sprintf("Season %d", number), SeasonNumber: number}
			if seasonDir != "" {
				season.Poster = inv.image(seasonDir, "poster", "folder", "cover")
				applyMetadata(&season, inv.nfo(seasonDir, "season.nfo"))
			} else {
				season.Metadata.Source = "filename"
			}
			if season.Poster == "" {
				names := []string{fmt.Sprintf("season%02d-poster", number), fmt.Sprintf("season%02d", number)}
				if number == 0 {
					names = []string{"season-specials-poster", "season00-poster"}
				}
				season.Poster = inv.image(showDir, names...)
			}
			if season.Poster == "" {
				season.Poster = series.Poster
			}
			groups := map[int][]episodeFile{}
			next := 1000
			for _, r := range rs {
				n := r.parsed.Number
				if n == 0 {
					n = next
					next++
					r.parsed.Number = n
					r.parsed.Title = CleanName(r.file.Path).Title
					inv.warnings = append(inv.warnings, Warning{Code: "episode_unnumbered", Path: r.file.Path})
				}
				groups[n] = append(groups[n], r)
			}
			var episodes []int
			for n := range groups {
				episodes = append(episodes, n)
			}
			sort.Ints(episodes)
			var episodeItems []Item
			for _, n := range episodes {
				group := groups[n]
				first := group[0]
				episode := Item{Type: "episode", Path: first.file.Path, ParentPath: seasonPath, SeriesPath: showPath, Title: first.parsed.Title, SeasonNumber: number, EpisodeNumber: n, EpisodeEnd: first.parsed.End}
				for _, r := range group {
					if v, ok := inv.version(r.file); ok {
						episode.Versions = append(episode.Versions, v)
					}
				}
				if len(episode.Versions) == 0 {
					continue
				}
				dir := filepath.Dir(first.file.Path)
				var thumbs, bases []string
				for _, r := range group {
					base := stem(r.file.Path)
					thumbs = append(thumbs, base+"-thumb")
					bases = append(bases, base)
				}
				thumbs = append(thumbs, bases...)
				episode.Thumb = inv.image(dir, thumbs...)
				if episode.Thumb == "" {
					episode.Thumb = inv.image(filepath.Join(dir, "metadata"), bases...)
				}
				meta := first.meta
				for _, r := range group {
					if r.meta.Source == "nfo" {
						meta = r.meta
						break
					}
				}
				applyMetadata(&episode, meta)
				inv.assignSubtitles(episode.Versions, false)
				episodeItems = append(episodeItems, episode)
			}
			if len(episodeItems) > 0 {
				children = append(children, season)
				children = append(children, episodeItems...)
			}
		}
		if len(children) > 0 {
			result = append(result, series)
			result = append(result, children...)
		}
	}
	return result
}
