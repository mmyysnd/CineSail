package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/xml"
	"fmt"
	"hash/fnv"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

// 演示片库（showcase）：一套看起来像真实片库的虚构内容，专门用来看前台界面的效果——
// 有海报、背景图、评分、类型、演员、多版本、多季剧集，也有故意缺图的条目。
// 它和识别规则用的 testdata/library 互不相干；后者的内容固定，用来核对扫描结果。
//
// 视频是很小的样片：画面几秒才变一帧、声音只有开头二十秒，因此两小时的“电影”只有几百 KB。
// 它们的分辨率、编码、动态范围、声道数是真实的，界面上的规格标签由此而来；
// 文件大小和码率自然远小于真实影片。
//
// 样片规格写作 "<画面>:<分钟>:<声音>"：
//   画面 2160hdr（4K HEVC 10 位 HDR10）、2160（4K H.264）、1080、720
//   声音 st（AAC 双声道）、51（AC3 5.1）、71（FLAC 7.1）、
//        dual（E-AC-3 5.1 国语 + AAC 英语，另带两条内嵌字幕）

// 内容清单或画法有变化时，旧的演示片库整个重建；这个数字用来在画法调整后强制重建。
const showcaseVersion = 1

const masterMinutes = 140

var showTiers = map[string]struct {
	size, rate string
	hdr        bool
}{
	"2160hdr": {"3840x2160", "1/10", true},
	"2160":    {"3840x2160", "1/5", false},
	"1080":    {"1920x1080", "1/5", false},
	"720":     {"1280x720", "1/5", false},
}

var showAudio = map[string][]string{
	"st":  {"-ac", "2", "-c:a", "aac", "-b:a", "128k"},
	"51":  {"-ac", "6", "-c:a", "ac3", "-b:a", "384k"},
	"e51": {"-ac", "6", "-c:a", "eac3", "-b:a", "384k"},
	"71":  {"-ac", "8", "-c:a", "flac"},
}

// 每种声音方案包含的音轨：样片名与语言。
var showTracks = map[string][][2]string{
	"st":   {{"st", "zho"}},
	"51":   {{"51", "zho"}},
	"71":   {{"71", "zho"}, {"st", "eng"}},
	"dual": {{"e51", "zho"}, {"st", "eng"}},
}

type artJob struct {
	path, size string
	scene      scene
	seed       int
	title, sub string // 海报上的字；title 为空时不写字
}

type showcase struct {
	g       *generator
	root    string
	tmp     string
	cjk     string // 能显示中文的字体；找不到时海报上改写原名
	now     time.Time
	jobs    []artJob
	samples map[string]string
	texts   int
}

func (g *generator) showcase() error {
	s := &showcase{g: g, root: filepath.Join(g.root, "showcase"), now: time.Now().UTC(), samples: map[string]string{}}
	for _, font := range []string{
		"C:/Windows/Fonts/msyhbd.ttc", "C:/Windows/Fonts/msyh.ttc", "C:/Windows/Fonts/simhei.ttf",
		"/System/Library/Fonts/PingFang.ttc", "/System/Library/Fonts/STHeiti Medium.ttc", "/System/Library/Fonts/Hiragino Sans GB.ttc",
		"/usr/share/fonts/opentype/noto/NotoSansCJK-Bold.ttc", "/usr/share/fonts/opentype/noto/NotoSansCJK-Regular.ttc",
		"/usr/share/fonts/noto-cjk/NotoSansCJK-Regular.ttc", "/usr/share/fonts/truetype/wqy/wqy-zenhei.ttc", "/usr/share/fonts/wenquanyi/wqy-zenhei/wqy-zenhei.ttc",
	} {
		if info, err := os.Stat(font); err == nil && info.Mode().IsRegular() {
			s.cjk = font
			break
		}
	}
	sum := sha256.Sum256([]byte(fmt.Sprintf("%d %t %#v %#v %#v %#v %#v", showcaseVersion, s.cjk != "", showPeople, showMovies, showDocs, showSeriesList, showVideos)))
	stamp := hex.EncodeToString(sum[:])
	stampFile := filepath.Join(s.root, "stamp")
	if old, err := os.ReadFile(stampFile); err != nil || strings.TrimSpace(string(old)) != stamp {
		// 只清理本工具自己生成的目录。样片按规格命名、与内容清单无关，留着下次接着用。
		for _, dir := range []string{"movies", "docs", "series", "videos", "people"} {
			if err := os.RemoveAll(filepath.Join(s.root, dir)); err != nil {
				return err
			}
		}
		_ = os.Remove(stampFile)
	}
	s.tmp = filepath.Join(s.root, "tmp")
	if err := os.MkdirAll(s.tmp, 0700); err != nil {
		return err
	}
	defer os.RemoveAll(s.tmp)
	if err := s.build(); err != nil {
		return err
	}
	if err := os.WriteFile(stampFile, []byte(stamp+"\n"), 0600); err != nil {
		return err
	}
	fmt.Println("演示片库：", s.root)
	return nil
}

func (s *showcase) build() error {
	for _, p := range showPeople {
		if p.portrait {
			s.jobs = append(s.jobs, artJob{path: s.portraitPath(p.name), size: "400x400", scene: portrait(p.hue, seedOf(p.name)), seed: seedOf(p.name)})
		}
	}
	for i, m := range showMovies {
		if err := s.movie("movies", i, m); err != nil {
			return err
		}
	}
	for i, m := range showDocs {
		if err := s.movie("docs", i, m); err != nil {
			return err
		}
	}
	for _, show := range showSeriesList {
		if err := s.series(show); err != nil {
			return err
		}
	}
	for _, v := range showVideos {
		target, err := s.target(v.sample)
		if err != nil {
			return err
		}
		if err = s.write("videos/"+v.path+".strm", target+"\n"); err != nil {
			return err
		}
		if v.scene != "" {
			s.art("videos/"+v.path+"-thumb.jpg", "640x360", v.scene, v.hue, seedOf(v.path), "", "")
		}
	}
	return s.render()
}

func seedOf(text string) int {
	h := fnv.New32a()
	_, _ = h.Write([]byte(text))
	return int(h.Sum32() % 9973)
}

func (s *showcase) portraitPath(name string) string {
	return filepath.Join(s.root, "people", name+".jpg")
}

func (s *showcase) write(relative, text string) error {
	path := filepath.Join(s.root, filepath.FromSlash(relative))
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	if old, err := os.ReadFile(path); err == nil && string(old) == text {
		return nil
	}
	return os.WriteFile(path, []byte(text), 0600)
}

// art 登记一张待画的图；已经存在的不重画。
func (s *showcase) art(relative, size, name string, hue float64, seed int, title, sub string) {
	path := filepath.Join(s.root, filepath.FromSlash(relative))
	if info, err := os.Stat(path); err == nil && info.Size() > 0 {
		return
	}
	draw := scenes[name](hue, seed)
	if title != "" { // 海报下半部压暗，字才看得清
		draw.layers = append(draw.layers, layer{color: rgb{8, 10, 14}, alpha: scale(below(0.5, 0.5), 0.8)})
	}
	s.jobs = append(s.jobs, artJob{path: path, size: size, scene: draw, seed: seed, title: title, sub: sub})
}

// poster 的字：有中文字体时写片名，下面一行小字写原名（季海报写第几季）；
// 没有中文字体时改写原名。
func (s *showcase) poster(relative, name string, hue float64, seed int, title, original, note string) {
	main, sub := title, original
	if s.cjk == "" {
		main, sub = original, ""
	}
	if note != "" {
		sub = note
	}
	s.art(relative, "600x900", name, hue, seed, main, sub)
}

func (s *showcase) textFile(text string) (string, error) {
	s.texts++
	path := filepath.Join(s.tmp, "text-"+strconv.Itoa(s.texts)+".txt")
	return path, os.WriteFile(path, []byte(text), 0600)
}

func (s *showcase) render() error {
	todo := []artJob{}
	for _, job := range s.jobs {
		if info, err := os.Stat(job.path); err != nil || info.Size() == 0 {
			todo = append(todo, job)
		}
	}
	if len(todo) == 0 {
		return nil
	}
	fmt.Printf("生成演示图片 %d 张\n", len(todo))
	type prepared struct {
		job    artJob
		filter string
	}
	ready := []prepared{}
	for _, job := range todo {
		if err := os.MkdirAll(filepath.Dir(job.path), 0700); err != nil {
			return err
		}
		filter := job.scene.filter() + ",noise=alls=6:allf=u:all_seed=" + strconv.Itoa(job.seed+1)
		if job.title != "" {
			font, width := s.cjk, 1.0
			if font == "" {
				font, width = s.g.font, 0.56
			}
			size := min(84, int(504/(width*float64(utf8.RuneCountInString(job.title)))))
			titleFile, err := s.textFile(job.title)
			if err != nil {
				return err
			}
			text := "drawtext=fontfile='" + escapeFilterPath(font) + "':expansion=none:fontcolor=white"
			filter += ",drawbox=x=48:y=ih-250:w=44:h=4:color=white@0.9:t=fill"
			filter += "," + text + ":textfile='" + escapeFilterPath(titleFile) + "':fontsize=" + strconv.Itoa(size) + ":x=48:y=h-226"
			if job.sub != "" {
				subFile, err := s.textFile(job.sub)
				if err != nil {
					return err
				}
				filter += "," + text + "@0.74:textfile='" + escapeFilterPath(subFile) + "':fontsize=25:x=50:y=h-226+" + strconv.Itoa(size+22)
			}
		}
		ready = append(ready, prepared{job, filter + ",format=yuvj420p"})
	}
	limit := make(chan struct{}, 4)
	failed := make(chan error, len(ready))
	var wait sync.WaitGroup
	for _, item := range ready {
		wait.Add(1)
		limit <- struct{}{}
		go func(item prepared) {
			defer wait.Done()
			defer func() { <-limit }()
			if err := s.g.command("-f", "lavfi", "-i", "color=c=black:s="+item.job.size, "-vf", item.filter, "-frames:v", "1", "-update", "1", "-q:v", "3", item.job.path); err != nil {
				failed <- fmt.Errorf("%s: %w", filepath.Base(item.job.path), err)
			}
		}(item)
	}
	wait.Wait()
	close(failed)
	return <-failed
}

// target 返回写进 .strm 的内容：远端地址原样写入，样片规格换成样片的绝对路径。
func (s *showcase) target(spec string) (string, error) {
	if strings.HasPrefix(spec, "http") {
		return spec, nil
	}
	if path, ok := s.samples[spec]; ok {
		return path, nil
	}
	parts := strings.Split(spec, ":")
	if len(parts) != 3 {
		return "", fmt.Errorf("invalid sample %q", spec)
	}
	tier, tracks := parts[0], showTracks[parts[2]]
	minutes, err := strconv.Atoi(parts[1])
	if _, known := showTiers[tier]; !known || tracks == nil || err != nil || minutes < 1 || minutes > masterMinutes {
		return "", fmt.Errorf("invalid sample %q", spec)
	}
	extension := ".mkv"
	if tier == "720" && parts[2] == "st" {
		extension = ".mp4"
	}
	path := filepath.Join(s.g.mediaDir, "show-"+strings.Join(parts, "-")+extension)
	s.samples[spec] = path
	if info, err := os.Stat(path); err == nil && info.Size() > 0 {
		return path, nil
	}
	master, err := s.master(tier)
	if err != nil {
		return "", err
	}
	args := []string{"-i", master}
	maps := []string{"-map", "0:v:0"}
	meta := []string{}
	for i, track := range tracks {
		audio, err := s.audio(track[0])
		if err != nil {
			return "", err
		}
		args = append(args, "-i", audio)
		maps = append(maps, "-map", strconv.Itoa(i+1)+":a:0")
		disposition := "0"
		if i == 0 {
			disposition = "default"
		}
		meta = append(meta, "-metadata:s:a:"+strconv.Itoa(i), "language="+track[1], "-disposition:a:"+strconv.Itoa(i), disposition)
	}
	if parts[2] == "dual" {
		for i, sub := range [][2]string{{"ext-utf8.zh.srt", "zho"}, {"ext.en.ass", "eng"}} {
			args = append(args, "-i", filepath.Join(s.g.mediaDir, sub[0]))
			maps = append(maps, "-map", strconv.Itoa(len(tracks)+1+i)+":s:0")
			meta = append(meta, "-metadata:s:s:"+strconv.Itoa(i), "language="+sub[1], "-disposition:s:"+strconv.Itoa(i), "0")
		}
	}
	args = append(append(append(args, maps...), meta...), "-c", "copy", "-t", strconv.Itoa(minutes*60))
	if extension == ".mp4" {
		args = append(args, "-movflags", "+faststart")
	}
	fmt.Println("生成", filepath.Base(path))
	return path, s.g.command(append(args, path)...)
}

// master 是某一档画面的无声长片，各种时长的样片都从它截取，不必重复编码。
func (s *showcase) master(tier string) (string, error) {
	path := filepath.Join(s.g.mediaDir, "show-master-"+tier+".mkv")
	if info, err := os.Stat(path); err == nil && info.Size() > 0 {
		return path, nil
	}
	still := filepath.Join(s.tmp, "still.jpg")
	if _, err := os.Stat(still); err != nil {
		if err = s.g.command("-f", "lavfi", "-i", "color=c=black:s=1280x720", "-vf", sceneRidges(20, 7).filter()+",format=yuvj420p", "-frames:v", "1", "-update", "1", "-q:v", "3", still); err != nil {
			return "", err
		}
	}
	spec := showTiers[tier]
	font := escapeFilterPath(s.g.font)
	filter := "scale=" + strings.Replace(spec.size, "x", ":", 1) + ",drawtext=fontfile='" + font + "':text='CineSail  %{pts\\:hms}':fontcolor=white:fontsize=h/18:box=1:boxcolor=black@0.55:boxborderw=h/90:x=h/16:y=h/16"
	args := []string{"-loop", "1", "-framerate", spec.rate, "-i", still, "-t", strconv.Itoa(masterMinutes * 60), "-an"}
	if spec.hdr {
		filter += ",format=yuv420p10le,setparams=color_primaries=bt2020:color_trc=smpte2084:colorspace=bt2020nc"
		args = append(args, "-vf", filter, "-c:v", "libx265", "-preset", "ultrafast", "-crf", "34", "-g", "60", "-x265-params", "log-level=error:hdr10=1:master-display=G(13250,34500)B(7500,3000)R(34000,16000)WP(15635,16450)L(10000000,1):max-cll=1000,400")
	} else {
		args = append(args, "-vf", filter+",format=yuv420p", "-c:v", "libx264", "-preset", "ultrafast", "-crf", "34", "-g", "120")
	}
	fmt.Println("生成", filepath.Base(path))
	return path, s.g.command(append(args, path)...)
}

func (s *showcase) audio(name string) (string, error) {
	path := filepath.Join(s.g.mediaDir, "show-audio-"+name+".mka")
	if info, err := os.Stat(path); err == nil && info.Size() > 0 {
		return path, nil
	}
	args := append([]string{"-f", "lavfi", "-i", "sine=frequency=330:sample_rate=48000", "-t", "20", "-af", "volume=0.15"}, showAudio[name]...)
	return path, s.g.command(append(args, path)...)
}

type nfo struct{ text strings.Builder }

func (n *nfo) tag(name, value string) {
	if value == "" {
		return
	}
	n.text.WriteString("  <" + name + ">")
	_ = xml.EscapeText(&n.text, []byte(value))
	n.text.WriteString("</" + name + ">\n")
}

func (n *nfo) number(name string, value int) {
	if value != 0 {
		n.tag(name, strconv.Itoa(value))
	}
}

func (n *nfo) wrap(root string) string {
	return "<?xml version=\"1.0\" encoding=\"UTF-8\"?>\n<" + root + ">\n" + n.text.String() + "</" + root + ">\n"
}

func (s *showcase) added(days int, earlier time.Duration) string {
	return s.now.AddDate(0, 0, -days).Add(-time.Hour - earlier).Format("2006-01-02 15:04:05")
}

func (s *showcase) credits(n *nfo, cast []showRole, director string) {
	n.tag("director", director)
	for i, role := range cast {
		n.text.WriteString("  <actor>\n  ")
		n.tag("name", role.name)
		n.text.WriteString("  ")
		n.tag("role", role.role)
		n.text.WriteString("  ")
		n.tag("order", strconv.Itoa(i))
		for _, p := range showPeople {
			if p.name == role.name && p.portrait {
				n.text.WriteString("  ")
				n.tag("thumb", s.portraitPath(p.name))
			}
		}
		n.text.WriteString("  </actor>\n")
	}
}

func (s *showcase) movie(library string, index int, m showMovie) error {
	name := fmt.Sprintf("%s (%d)", m.title, m.year)
	folder := library + "/" + name + "/"
	bare := m.plot == "" // 没有资料的影片直接放在根目录，标题靠文件名识别
	if bare {
		folder = library + "/"
	}
	for _, v := range m.versions {
		target, err := s.target(v.sample)
		if err != nil {
			return err
		}
		file := name
		if v.label != "" {
			file += " - " + v.label
		}
		if err = s.write(folder+file+".strm", target+"\n"); err != nil {
			return err
		}
		if m.subtitles {
			zh := "1\n00:00:02,000 --> 00:00:08,000\n这里是演示字幕。\n\n2\n00:00:10,000 --> 00:00:16,000\n片库里的内容都是为演示虚构的。\n"
			en := "1\n00:00:02,000 --> 00:00:08,000\nThis is a sample subtitle.\n\n2\n00:00:10,000 --> 00:00:16,000\nEverything in this library is made up for the demo.\n"
			if err = s.write(folder+file+".zh.srt", zh); err != nil {
				return err
			}
			if err = s.write(folder+file+".en.srt", en); err != nil {
				return err
			}
		}
	}
	n := &nfo{}
	if !bare {
		n.tag("title", m.title)
		n.tag("originaltitle", m.original)
		n.number("year", m.year)
		n.tag("premiered", fmt.Sprintf("%d-%02d-%02d", m.year, 1+index*5%12, 1+index*7%28))
		if m.rating > 0 {
			n.tag("rating", strconv.FormatFloat(m.rating, 'f', 1, 64))
		}
		n.tag("tagline", m.tagline)
		n.tag("plot", m.plot)
		n.tag("mpaa", m.mpaa)
		n.tag("studio", m.studio)
		n.number("runtime", m.runtime)
		for _, genre := range m.genres {
			n.tag("genre", genre)
		}
		s.credits(n, m.cast, m.director)
	}
	n.tag("dateadded", s.added(m.days, time.Duration(index)*time.Minute))
	nfoName := "movie.nfo"
	if bare {
		nfoName = name + ".nfo"
	}
	if err := s.write(folder+nfoName, n.wrap("movie")); err != nil {
		return err
	}
	if m.scene != "" {
		seed := seedOf(m.title)
		s.poster(folder+"poster.jpg", m.scene, m.hue, seed, m.title, m.original, "")
		if !m.noBackdrop {
			s.art(folder+"fanart.jpg", "1600x900", m.scene, m.hue, seed, "", "")
		}
	}
	return nil
}

var seasonNames = []string{"特别篇", "第一季", "第二季", "第三季", "第四季", "第五季"}

func (s *showcase) series(show showSeries) error {
	folder := fmt.Sprintf("series/%s (%d)/", show.title, show.year)
	seed := seedOf(show.title)
	n := &nfo{}
	n.tag("title", show.title)
	n.tag("originaltitle", show.original)
	n.number("year", show.year)
	n.tag("premiered", fmt.Sprintf("%d-%02d-%02d", show.year, 1+seed%12, 1+seed%28))
	if show.rating > 0 {
		n.tag("rating", strconv.FormatFloat(show.rating, 'f', 1, 64))
	}
	n.tag("plot", show.plot)
	n.tag("studio", show.studio)
	n.tag("status", show.status)
	for _, genre := range show.genres {
		n.tag("genre", genre)
	}
	s.credits(n, show.cast, "")
	if err := s.write(folder+"tvshow.nfo", n.wrap("tvshow")); err != nil {
		return err
	}
	if show.scene != "" {
		s.poster(folder+"poster.jpg", show.scene, show.hue, seed, show.title, show.original, "")
		s.art(folder+"fanart.jpg", "1600x900", show.scene, show.hue, seed, "", "")
	}
	target, err := s.target(show.sample)
	if err != nil {
		return err
	}
	remaining := 0
	for _, season := range show.seasons {
		remaining += len(season.episodes)
	}
	for _, season := range show.seasons {
		dir := fmt.Sprintf("Season %d/", season.number)
		if season.number == 0 {
			dir = "Specials/"
		}
		if season.poster && show.scene != "" {
			note := fmt.Sprintf("Season %d", season.number)
			if s.cjk != "" {
				note = seasonNames[season.number]
			}
			s.poster(fmt.Sprintf("%sseason%02d-poster.jpg", folder, season.number), show.scene, show.hue+28*float64(season.number), seed+season.number, show.title, show.original, note)
		}
		for i, title := range season.episodes {
			remaining--
			file := fmt.Sprintf("%s%s%s - S%02dE%02d", folder, dir, show.title, season.number, i+1)
			if err = s.write(file+".strm", target+"\n"); err != nil {
				return err
			}
			episode := &nfo{}
			if show.scene != "" { // 没有图片的那部剧也不写分集标题，界面按“第 N 集”显示
				episode.tag("title", title)
			}
			episode.tag("season", strconv.Itoa(season.number))
			episode.number("episode", i+1)
			if i < len(season.plots) {
				episode.tag("plot", season.plots[i])
			}
			year := show.year + max(season.number-1, 0)
			episode.tag("aired", fmt.Sprintf("%d-%02d-%02d", year, 1+seed%12, 1+(seed+i*7)%28))
			episode.tag("dateadded", s.added(show.days, time.Duration(remaining)*time.Hour))
			if err = s.write(file+".nfo", episode.wrap("episodedetails")); err != nil {
				return err
			}
			if show.thumbs && show.scene != "" {
				s.art(file+"-thumb.jpg", "640x360", show.scene, show.hue+float64((i*23+season.number*11)%44-22), seed+season.number*31+i+1, "", "")
			}
		}
	}
	return nil
}
