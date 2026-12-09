package transcode

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"sort"
	"strconv"
	"strings"
	"time"
)

const (
	segmentMs     = 6000
	maxDurationMs = 7 * 24 * 3600 * 1000
	maxCueCount   = 1_000_000
)

type timeline struct {
	atoms  []int64
	cuts   []int
	cued   bool
	origin int64
}

func makeTimeline(duration int64, cues []int64) *timeline {
	line := &timeline{}
	if len(cues) > 0 && len(cues) <= maxCueCount && cues[0] >= 0 {
		origin := cues[0]
		line.origin = origin
		line.cued = true
		for _, stamp := range cues {
			at := stamp - origin
			if at < 0 || at >= duration || len(line.atoms) > 0 && at <= line.atoms[len(line.atoms)-1] {
				line.atoms, line.cued = nil, false
				break
			}
			line.atoms = append(line.atoms, at)
		}
	}
	if !line.cued {
		for at := int64(0); at < duration; at += segmentMs {
			line.atoms = append(line.atoms, at)
		}
	}
	line.cuts = append(line.cuts, 0)
	for index, at := range line.atoms[1:] {
		if at >= int64(len(line.cuts))*segmentMs {
			line.cuts = append(line.cuts, index+1)
		}
	}
	line.cuts = append(line.cuts, len(line.atoms))
	line.atoms = append(line.atoms, duration)
	return line
}

func (line *timeline) playlist() string {
	var body strings.Builder
	target := int64(1)
	for index := 1; index < len(line.cuts); index++ {
		duration := line.atoms[line.cuts[index]] - line.atoms[line.cuts[index-1]]
		target = max(target, (duration+999)/1000)
	}
	fmt.Fprintf(&body, "#EXTM3U\n#EXT-X-VERSION:7\n#EXT-X-TARGETDURATION:%d\n#EXT-X-MEDIA-SEQUENCE:0\n#EXT-X-PLAYLIST-TYPE:VOD\n#EXT-X-INDEPENDENT-SEGMENTS\n#EXT-X-MAP:URI=\"init.mp4\"\n", target)
	for index := 1; index < len(line.cuts); index++ {
		duration := line.atoms[line.cuts[index]] - line.atoms[line.cuts[index-1]]
		fmt.Fprintf(&body, "#EXTINF:%d.%03d,\nseg-%05d.m4s\n", duration/1000, duration%1000, index-1)
	}
	body.WriteString("#EXT-X-ENDLIST\n")
	return body.String()
}

func (line *timeline) atomAt(position int64) int {
	index := sort.Search(len(line.cuts)-1, func(index int) bool { return line.atoms[line.cuts[index+1]] > position })
	return line.cuts[min(index, len(line.cuts)-2)]
}

const (
	ebmlHeader            = 0x1a45dfa3
	ebmlVoid              = 0xec
	ebmlSegment           = 0x18538067
	ebmlSeekHead          = 0x114d9b74
	ebmlSeek              = 0x4dbb
	ebmlSeekID            = 0x53ab
	ebmlSeekPosition      = 0x53ac
	ebmlInfo              = 0x1549a966
	ebmlTimestampScale    = 0x2ad7b1
	ebmlTracks            = 0x1654ae6b
	ebmlTrackEntry        = 0xae
	ebmlTrackType         = 0x83
	ebmlTrackNumber       = 0xd7
	ebmlCues              = 0x1c53bb6b
	ebmlCluster           = 0x1f43b675
	ebmlCuePoint          = 0xbb
	ebmlCueTime           = 0xb3
	ebmlCueTrackPositions = 0xb7
	ebmlCueTrack          = 0xf7
)

type ebmlElement struct {
	id         uint64
	start, end int64
}

func vint(data []byte, identifier bool) (value uint64, length int, ok bool) {
	if len(data) == 0 || data[0] == 0 {
		return 0, 0, false
	}
	marker := byte(0x80)
	for marker&data[0] == 0 {
		length++
		marker >>= 1
	}
	length++
	if len(data) < length || identifier && length > 4 {
		return 0, 0, false
	}
	value = uint64(data[0] &^ marker)
	if identifier {
		value = uint64(data[0])
	}
	for _, next := range data[1:length] {
		value = value<<8 | uint64(next)
	}
	return value, length, true
}

func elements(reader io.ReaderAt, parent ebmlElement, visit func(ebmlElement) bool) {
	for offset, count := parent.start, 0; offset < parent.end && count <= maxCueCount; count++ {
		var header [12]byte
		length, _ := reader.ReadAt(header[:], offset)
		id, idWidth, ok := vint(header[:length], true)
		if !ok {
			return
		}
		size, width, ok := vint(header[idWidth:length], false)
		start := offset + int64(idWidth+width)
		if !ok || start > parent.end {
			return
		}
		end := parent.end
		if size != (uint64(1)<<(7*width))-1 {
			if size > uint64(parent.end-start) {
				return
			}
			end = start + int64(size)
		}
		if !visit(ebmlElement{id, start, end}) {
			return
		}
		offset = end
	}
}

func decodeUint(data []byte) int64 {
	if len(data) == 0 || len(data) > 8 {
		return -1
	}
	var value int64
	for _, octet := range data {
		value = value<<8 | int64(octet)
	}
	return value
}

func number(reader io.ReaderAt, el ebmlElement) int64 {
	var buf [8]byte
	length := el.end - el.start
	if length <= 0 || length > 8 {
		return -1
	}
	if _, err := reader.ReadAt(buf[:length], el.start); err != nil {
		return -1
	}
	return decodeUint(buf[:length])
}

func childNumber(reader io.ReaderAt, parent ebmlElement, id uint64) int64 {
	value := int64(-1)
	elements(reader, parent, func(child ebmlElement) bool {
		if child.id == id {
			value = number(reader, child)
			return false
		}
		return true
	})
	return value
}

func readCues(ctx context.Context, input string, ordinal int) []int64 {
	file, err := os.Open(input)
	if err != nil {
		return nil
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() {
		return nil
	}
	return parseCues(ctx, file, info.Size(), ordinal)
}

func parseCues(ctx context.Context, file io.ReaderAt, size int64, ordinal int) []int64 {
	var root ebmlElement
	elements(file, ebmlElement{end: size}, func(el ebmlElement) bool {
		if el.id == ebmlSegment {
			root = el
			return false
		}
		return el.id == ebmlHeader || el.id == ebmlVoid
	})
	if root.id == 0 {
		return nil
	}
	var cues ebmlElement
	videoTrack, scale := int64(-1), int64(1_000_000)
	elements(file, root, func(top ebmlElement) bool {
		switch top.id {
		case ebmlSeekHead:
			elements(file, top, func(seek ebmlElement) bool {
				if seek.id == ebmlSeek && childNumber(file, seek, ebmlSeekID) == ebmlCues {
					relative := childNumber(file, seek, ebmlSeekPosition)
					if relative >= 0 && relative < root.end-root.start {
						elements(file, ebmlElement{start: root.start + relative, end: root.end}, func(el ebmlElement) bool {
							if el.id == ebmlCues {
								cues = el
							}
							return false
						})
					}
				}
				return cues.id == 0
			})
		case ebmlInfo:
			if value := childNumber(file, top, ebmlTimestampScale); value > 0 {
				scale = value
			}
		case ebmlTracks:
			elements(file, top, func(track ebmlElement) bool {
				if track.id == ebmlTrackEntry && childNumber(file, track, ebmlTrackType) == 1 {
					if ordinal == 0 {
						videoTrack = childNumber(file, track, ebmlTrackNumber)
					}
					ordinal--
				}
				return videoTrack < 0
			})
		case ebmlCues:
			cues = top
		}
		return (cues.id == 0 || videoTrack < 0 || top.id != ebmlCluster) && ctx.Err() == nil
	})
	if cues.end-cues.start > 32<<20 || cues.id == 0 || videoTrack < 0 || ctx.Err() != nil {
		return nil
	}
	data := make([]byte, cues.end-cues.start)
	if _, err := file.ReadAt(data, cues.start); err != nil {
		return nil
	}
	return cueTimes(ctx, data, scale, videoTrack)
}

type rangeReader struct {
	ctx       context.Context
	input     string
	headers   string
	client    *http.Client
	size      int64
	start     int64
	page      []byte
	remaining int
}

func remoteCues(ctx context.Context, input, headers string, ordinal int) []int64 {
	target, err := url.Parse(input)
	if err != nil || (target.Scheme != "http" && target.Scheme != "https") || target.Host == "" {
		return nil
	}
	extension := strings.ToLower(path.Ext(target.Path))
	switch extension {
	case ".mkv", ".webm", ".mov", ".mp4", ".m4v":
	default:
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	client := &http.Client{CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if len(via) > 5 || (req.URL.Scheme != "http" && req.URL.Scheme != "https") {
			return http.ErrUseLastResponse
		}
		return nil
	}}
	reader := &rangeReader{ctx: ctx, input: input, headers: headers, client: client, remaining: 24}
	if err := reader.fetch(0, 32<<10); err != nil {
		return nil
	}
	if extension == ".mkv" || extension == ".webm" {
		return parseCues(ctx, reader, reader.size, ordinal)
	}
	return mp4Cues(ctx, reader, reader.size, ordinal)
}

func (reader *rangeReader) fetch(offset int64, length int) error {
	if reader.remaining <= 0 || length > 32<<20 {
		return io.EOF
	}
	reader.remaining--
	req, err := http.NewRequestWithContext(reader.ctx, http.MethodGet, reader.input, nil)
	if err != nil {
		return err
	}
	// 与启动 FFmpeg 时一致地带上解析插件要求的请求头（格式见 Spec.Headers，插件层已保证名称不含冒号、
	// 值不含换行）；Range 与 Accept-Encoding 始终由这里决定。
	for line := range strings.SplitSeq(reader.headers, "\r\n") {
		if name, value, ok := strings.Cut(line, ": "); ok && name != "" {
			req.Header.Set(name, value)
		}
	}
	req.Header.Set("Range", fmt.Sprintf("bytes=%d-%d", offset, offset+int64(length)-1))
	req.Header.Set("Accept-Encoding", "identity")
	resp, err := reader.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	interval, total, ok := strings.Cut(strings.TrimPrefix(resp.Header.Get("Content-Range"), "bytes "), "/")
	from, _, bounds := strings.Cut(interval, "-")
	size, err := strconv.ParseInt(total, 10, 64)
	if resp.StatusCode != http.StatusPartialContent || !ok || !bounds || from != strconv.FormatInt(offset, 10) || err != nil || size <= offset || (reader.size != 0 && reader.size != size) {
		return io.EOF
	}
	reader.size, reader.start = size, offset
	reader.page = make([]byte, min(size-offset, int64(length)))
	_, err = io.ReadFull(resp.Body, reader.page)
	return err
}

func (reader *rangeReader) ReadAt(dest []byte, offset int64) (int, error) {
	if offset < 0 || offset >= reader.size {
		return 0, io.EOF
	}
	if offset < reader.start || offset+int64(len(dest)) > reader.start+int64(len(reader.page)) {
		if err := reader.fetch(offset, max(32<<10, len(dest))); err != nil {
			return 0, err
		}
	}
	count := copy(dest, reader.page[offset-reader.start:])
	if count < len(dest) {
		return count, io.EOF
	}
	return count, nil
}

func cueTimes(ctx context.Context, data []byte, scale, track int64) []int64 {
	var times []int64
	walk := func(block []byte, visit func(uint64, []byte)) {
		for len(block) > 0 && ctx.Err() == nil {
			id, idWidth, ok := vint(block, true)
			if !ok {
				return
			}
			size, width, ok := vint(block[idWidth:], false)
			block = block[idWidth+width:]
			if !ok || size > uint64(len(block)) {
				return
			}
			visit(id, block[:size])
			block = block[size:]
		}
	}
	walk(data, func(id uint64, block []byte) {
		if id != ebmlCuePoint || len(times) >= maxCueCount {
			return
		}
		video, ticks := false, int64(-1)
		walk(block, func(id uint64, value []byte) {
			switch id {
			case ebmlCueTime:
				ticks = decodeUint(value)
			case ebmlCueTrackPositions:
				walk(value, func(id uint64, value []byte) {
					if id == ebmlCueTrack && decodeUint(value) == track {
						video = true
					}
				})
			}
		})
		if video && ticks >= 0 && ticks <= maxDurationMs*1_000_000/scale {
			times = append(times, (ticks*scale+500_000)/1_000_000)
		}
	})
	if ctx.Err() != nil || len(times) >= maxCueCount {
		return nil
	}
	return times
}
