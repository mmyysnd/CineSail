package scanner

// File is a read-only inventory entry. Data is supplied only for NFO and STRM.
type File struct {
	Path  string `json:"path"`
	Size  int64  `json:"size"`
	Mtime int64  `json:"mtime"`
	Data  []byte `json:"-"`
}

// Warning identifies an isolated recognition problem without aborting a scan.
type Warning struct {
	Code string `json:"code"`
	Path string `json:"path"`
}

// Result is a parent-first item tree flattened for transactional persistence.
type Result struct {
	Items    []Item    `json:"items"`
	Warnings []Warning `json:"warnings"`
}

// Item carries a stable identity and its local metadata, before database IDs exist.
type Item struct {
	Path          string    `json:"path"`
	Type          string    `json:"type"`
	ParentPath    string    `json:"parentPath,omitempty"`
	SeriesPath    string    `json:"seriesPath,omitempty"`
	Title         string    `json:"title"`
	Year          int       `json:"year,omitempty"`
	SeasonNumber  int       `json:"seasonNumber,omitempty"`
	EpisodeNumber int       `json:"episodeNumber,omitempty"`
	EpisodeEnd    int       `json:"episodeEnd,omitempty"`
	Metadata      Metadata  `json:"metadata"`
	Poster        string    `json:"poster,omitempty"`
	Backdrop      string    `json:"backdrop,omitempty"`
	Thumb         string    `json:"thumb,omitempty"`
	Genres        []string  `json:"genres,omitempty"`
	Versions      []Version `json:"versions,omitempty"`
}

// Version describes a local file or the server-known target of a STRM file.
type Version struct {
	Path         string     `json:"path"`
	Size         int64      `json:"size"`
	Mtime        int64      `json:"mtime"`
	IsStrm       bool       `json:"isStrm"`
	Target       string     `json:"target,omitempty"`
	TargetKind   string     `json:"targetKind,omitempty"`
	VersionLabel string     `json:"versionLabel,omitempty"`
	PartNumber   int        `json:"partNumber,omitempty"`
	Subtitles    []Subtitle `json:"subtitles,omitempty"`
}

// Subtitle is a matched external subtitle and its normalized flags.
type Subtitle struct {
	Path      string `json:"path"`
	Format    string `json:"format"`
	Language  string `json:"language,omitempty"`
	Title     string `json:"title,omitempty"`
	IsDefault bool   `json:"isDefault"`
	IsForced  bool   `json:"isForced"`
	IsSDH     bool   `json:"isSdh"`
}

// Credit contains a local person credit; network portraits are discarded.
type Credit struct {
	Name     string `json:"name"`
	Kind     string `json:"kind"`
	Role     string `json:"role,omitempty"`
	Position int    `json:"position"`
	Image    string `json:"image,omitempty"`
}

// Metadata is the tolerant Kodi NFO field mapping.
type Metadata struct {
	Title         string            `json:"title,omitempty"`
	OriginalTitle string            `json:"originalTitle,omitempty"`
	SortTitle     string            `json:"sortTitle,omitempty"`
	Year          int               `json:"year,omitempty"`
	Premiered     string            `json:"premiered,omitempty"`
	Overview      string            `json:"overview,omitempty"`
	Tagline       string            `json:"tagline,omitempty"`
	Rating        float64           `json:"rating,omitempty"`
	ContentRating string            `json:"contentRating,omitempty"`
	RuntimeMs     int64             `json:"runtimeMs,omitempty"`
	Genres        []string          `json:"genres,omitempty"`
	Studios       []string          `json:"studios,omitempty"`
	Countries     []string          `json:"countries,omitempty"`
	Collection    string            `json:"collection,omitempty"`
	Credits       []Credit          `json:"credits,omitempty"`
	ExternalIDs   map[string]string `json:"externalIds,omitempty"`
	SeasonNumber  *int              `json:"seasonNumber,omitempty"`
	EpisodeNumber *int              `json:"episodeNumber,omitempty"`
	EpisodeEnd    int               `json:"episodeEnd,omitempty"`
	Status        string            `json:"status,omitempty"`
	AddedAt       int64             `json:"addedAt,omitempty"`
	Poster        string            `json:"poster,omitempty"`
	Backdrop      string            `json:"backdrop,omitempty"`
	Source        string            `json:"source,omitempty"`
}
