package scanner

import (
	"encoding/xml"
	"fmt"
	"io"
	"math"
	"net/url"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const maxNFOBytes = 2 << 20

func nfoLocalPath(dir, path string) string {
	path = strings.TrimSpace(path)
	if path == "" {
		return ""
	}
	if strings.Contains(path, "://") {
		u, err := url.Parse(path)
		if err != nil || !strings.EqualFold(u.Scheme, "file") {
			return ""
		}
		path = u.Path
		if u.Host != "" && u.Host != "localhost" {
			path = "//" + u.Host + path
		}
		if len(path) > 3 && path[0] == '/' && path[2] == ':' {
			path = path[1:]
		}
	}
	if !filepath.IsAbs(path) && !strings.HasPrefix(path, "/") && !windowsAbsoluteRE.MatchString(path) && !strings.HasPrefix(path, `\\`) {
		path = filepath.Join(dir, filepath.FromSlash(path))
	}
	return filepath.Clean(path)
}

// NFOImagePaths lists explicit local image references for the read-only loader.
// Existence is checked by the loader, keeping NFO parsing free of filesystem IO.
func NFOImagePaths(data []byte, nfoPath string) []string {
	m, err := ParseNFO(data)
	if err != nil {
		return nil
	}
	paths := []string{m.Poster, m.Backdrop}
	for _, credit := range m.Credits {
		paths = append(paths, credit.Image)
	}
	dir := filepath.Dir(nfoPath)
	var result []string
	seen := map[string]bool{}
	for _, p := range paths {
		p = nfoLocalPath(dir, p)
		if p != "" && !seen[pathKey(p)] && IsImage(p) {
			result = append(result, p)
			seen[pathKey(p)] = true
		}
	}
	return result
}

type xmlNode struct {
	XMLName  xml.Name
	Attrs    []xml.Attr `xml:",any,attr"`
	Text     string     `xml:",chardata"`
	Children []xmlNode  `xml:",any"`
}

func (n xmlNode) child(name string) xmlNode {
	for _, c := range n.Children {
		if strings.EqualFold(c.XMLName.Local, name) {
			return c
		}
	}
	return xmlNode{}
}
func (n xmlNode) value(name string) string { return strings.TrimSpace(n.child(name).Text) }
func (n xmlNode) all(name string) []xmlNode {
	var nodes []xmlNode
	for _, c := range n.Children {
		if strings.EqualFold(c.XMLName.Local, name) {
			nodes = append(nodes, c)
		}
	}
	return nodes
}
func (n xmlNode) attr(name string) string {
	for _, a := range n.Attrs {
		if strings.EqualFold(a.Name.Local, name) {
			return a.Value
		}
	}
	return ""
}
func intValue(s string) int { n, _ := strconv.Atoi(strings.TrimSpace(s)); return n }
func textList(nodes []xmlNode, split bool) []string {
	var out []string
	seen := map[string]bool{}
	for _, n := range nodes {
		values := []string{n.Text}
		if split {
			values = strings.FieldsFunc(n.Text, func(r rune) bool { return r == '/' || r == ',' })
		}
		for _, v := range values {
			v = strings.TrimSpace(v)
			if v != "" && !seen[v] {
				out = append(out, v)
				seen[v] = true
			}
		}
	}
	return out
}
func externalFromURL(s string) map[string]string {
	ids := map[string]string{}
	if m := regexp.MustCompile(`(?i)(tt[0-9]+)`).FindString(s); m != "" {
		ids["imdb"] = strings.ToLower(m)
	}
	if m := regexp.MustCompile(`(?i)themoviedb\.org/(?:movie|tv)/([0-9]+)`).FindStringSubmatch(s); m != nil {
		ids["tmdb"] = m[1]
	}
	if m := regexp.MustCompile(`(?i)(?:thetvdb\.com/.*[?&]id=|thetvdb\.com/dereferrer/series/)([0-9]+)`).FindStringSubmatch(s); m != nil {
		ids["tvdb"] = m[1]
	}
	return ids
}

// ParseNFO accepts one Kodi root, multiple episode roots, or an external ID URL.
func ParseNFO(data []byte) (Metadata, error) {
	if len(data) > maxNFOBytes {
		return Metadata{}, fmt.Errorf("NFO exceeds 2 MiB")
	}
	text := strings.TrimSpace(strings.TrimPrefix(string(data), "\ufeff"))
	m := Metadata{Source: "nfo", ExternalIDs: map[string]string{}}
	if u, err := url.Parse(text); err == nil && (u.Scheme == "http" || u.Scheme == "https") {
		m.ExternalIDs = externalFromURL(text)
		return m, nil
	}
	dec := xml.NewDecoder(strings.NewReader(text))
	var roots []xmlNode
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			if len(roots) > 0 {
				break
			}
			return Metadata{}, fmt.Errorf("parse NFO: %w", err)
		}
		switch token := tok.(type) {
		case xml.StartElement:
			var root xmlNode
			if err := dec.DecodeElement(&root, &token); err != nil {
				return Metadata{}, fmt.Errorf("decode NFO: %w", err)
			}
			switch strings.ToLower(root.XMLName.Local) {
			case "movie", "tvshow", "season", "episodedetails":
				roots = append(roots, root)
			default:
				return Metadata{}, fmt.Errorf("unknown NFO root")
			}
		case xml.CharData:
			if strings.TrimSpace(string(token)) != "" && len(roots) > 0 {
				goto parsed
			}
		}
	}
parsed:
	if len(roots) == 0 {
		return Metadata{}, fmt.Errorf("no NFO root")
	}
	n := roots[0]
	m.Title = n.value("title")
	m.OriginalTitle = n.value("originaltitle")
	m.SortTitle = n.value("sorttitle")
	m.Year = intValue(n.value("year"))
	for _, key := range []string{"premiered", "releasedate", "aired"} {
		if m.Premiered = n.value(key); m.Premiered != "" {
			break
		}
	}
	if m.Year == 0 && len(m.Premiered) >= 4 {
		m.Year = intValue(m.Premiered[:4])
	}
	m.Overview = n.value("plot")
	if m.Overview == "" {
		m.Overview = n.value("outline")
	}
	m.Tagline = n.value("tagline")
	m.ContentRating = n.value("mpaa")
	if m.ContentRating == "" {
		m.ContentRating = n.value("certification")
	}
	runtime, _ := strconv.ParseFloat(n.value("runtime"), 64)
	if runtime > 0 && !math.IsNaN(runtime) && !math.IsInf(runtime, 0) && runtime < float64(math.MaxInt64)/60000 {
		m.RuntimeMs = int64(runtime * 60000)
	}
	m.Genres = textList(n.all("genre"), true)
	m.Studios = textList(n.all("studio"), false)
	m.Countries = textList(n.all("country"), false)
	m.Collection = n.child("set").value("name")
	if m.Collection == "" {
		m.Collection = n.value("set")
	}
	m.Rating, _ = strconv.ParseFloat(n.value("rating"), 64)
	best := -1
	for _, r := range n.child("ratings").all("rating") {
		priority := 0
		switch strings.ToLower(r.attr("name")) {
		case "imdb":
			priority = 1
		case "themoviedb":
			priority = 2
		}
		if strings.EqualFold(r.attr("default"), "true") {
			priority = 3
		}
		if priority > best {
			value, _ := strconv.ParseFloat(r.value("value"), 64)
			max, _ := strconv.ParseFloat(r.attr("max"), 64)
			if max > 0 {
				value = value / max * 10
			}
			m.Rating = value
			best = priority
		}
	}
	if math.IsNaN(m.Rating) || math.IsInf(m.Rating, 0) {
		m.Rating = 0
	}
	if m.Rating < 0 {
		m.Rating = 0
	}
	if m.Rating > 10 {
		m.Rating = 10
	}
	for _, a := range n.all("actor") {
		name := a.value("name")
		if name == "" {
			continue
		}
		m.Credits = append(m.Credits, Credit{Name: name, Kind: "actor", Role: a.value("role"), Position: intValue(a.value("order")), Image: a.value("thumb")})
	}
	for _, kind := range []struct{ tag, kind string }{{"director", "director"}, {"credits", "writer"}, {"writer", "writer"}} {
		for p, a := range n.all(kind.tag) {
			if name := strings.TrimSpace(a.Text); name != "" {
				m.Credits = append(m.Credits, Credit{Name: name, Kind: kind.kind, Position: p})
			}
		}
	}
	for _, id := range n.all("uniqueid") {
		kind := strings.ToLower(id.attr("type"))
		if kind == "imdb" || kind == "tmdb" || kind == "tvdb" {
			m.ExternalIDs[kind] = strings.TrimSpace(id.Text)
		}
	}
	for _, kind := range []string{"imdb", "tmdb", "tvdb"} {
		if v := n.value(kind + "id"); v != "" {
			m.ExternalIDs[kind] = v
		}
	}
	for _, root := range roots {
		season := root.value("season")
		if v := root.value("displayseason"); v != "" {
			season = v
		}
		episode := root.value("episode")
		if v := root.value("displayepisode"); v != "" {
			episode = v
		}
		if season != "" && m.SeasonNumber == nil {
			s := intValue(season)
			m.SeasonNumber = &s
		}
		if episode != "" {
			e := intValue(episode)
			if m.EpisodeNumber == nil {
				m.EpisodeNumber = &e
			} else if e > *m.EpisodeNumber && e > m.EpisodeEnd {
				m.EpisodeEnd = e
			}
		}
	}
	status := strings.ToLower(n.value("status"))
	if status == "ended" {
		m.Status = "ended"
	} else if status != "" {
		m.Status = "continuing"
	}
	for _, layout := range []string{"2006-01-02 15:04:05", time.RFC3339, "2006-01-02"} {
		if dt, err := time.Parse(layout, n.value("dateadded")); err == nil && dt.Before(time.Now()) {
			m.AddedAt = dt.Unix()
			break
		}
	}
	for _, thumb := range n.all("thumb") {
		if strings.EqualFold(thumb.attr("aspect"), "poster") {
			m.Poster = strings.TrimSpace(thumb.Text)
			break
		}
	}
	m.Backdrop = n.child("fanart").value("thumb")
	return m, nil
}
