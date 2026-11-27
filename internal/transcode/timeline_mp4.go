package transcode

import (
	"bufio"
	"context"
	"encoding/binary"
	"io"
	"math"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/mmyysnd/CineSail/internal/media"
)

type mp4Box struct {
	name       string
	start, end int64
}

func boxes(reader io.ReaderAt, parent mp4Box, visit func(mp4Box) bool) {
	var header [16]byte
	for at, count := parent.start, 0; at+8 <= parent.end && count < 100_000; count++ {
		if _, err := reader.ReadAt(header[:8], at); err != nil {
			return
		}
		size, headerSize := int64(binary.BigEndian.Uint32(header[:4])), int64(8)
		if size == 1 {
			if _, err := reader.ReadAt(header[8:16], at+8); err != nil {
				return
			}
			size, headerSize = int64(binary.BigEndian.Uint64(header[8:16])), 16
		} else if size == 0 {
			size = parent.end - at
		}
		if size < headerSize || size > parent.end-at {
			return
		}
		if !visit(mp4Box{string(header[4:8]), at + headerSize, at + size}) {
			return
		}
		at += size
	}
}

func childBox(reader io.ReaderAt, parent mp4Box, name string) mp4Box {
	var result mp4Box
	boxes(reader, parent, func(box mp4Box) bool {
		if box.name == name {
			result = box
			return false
		}
		return true
	})
	return result
}

func boxBytes(reader io.ReaderAt, box mp4Box, maximum int64) []byte {
	size := box.end - box.start
	if box.name == "" || size < 1 || size > maximum {
		return nil
	}
	data := make([]byte, size)
	if _, err := reader.ReadAt(data, box.start); err != nil {
		return nil
	}
	return data
}

func mp4Cues(ctx context.Context, reader io.ReaderAt, size int64, ordinal int) []int64 {
	moov := childBox(reader, mp4Box{end: size}, "moov")
	if moov.name == "" {
		return nil
	}
	var times []int64
	boxes(reader, moov, func(box mp4Box) bool {
		if box.name != "trak" {
			return true
		}
		mdia := childBox(reader, box, "mdia")
		handler := childBox(reader, mdia, "hdlr")
		var header [12]byte
		if handler.end-handler.start < 12 {
			return true
		}
		if _, err := reader.ReadAt(header[:], handler.start); err != nil || string(header[8:12]) != "vide" {
			return true
		}
		if ordinal > 0 {
			ordinal--
			return true
		}
		clock := boxBytes(reader, childBox(reader, mdia, "mdhd"), 256)
		position := 12
		if len(clock) > 0 && clock[0] == 1 {
			position = 20
		}
		if len(clock) < position+4 {
			return false
		}
		scale := int64(binary.BigEndian.Uint32(clock[position:]))
		table := childBox(reader, childBox(reader, mdia, "minf"), "stbl")
		sync := boxBytes(reader, childBox(reader, table, "stss"), maxCueCount*4+8)
		delta := boxBytes(reader, childBox(reader, table, "stts"), 32<<20)
		composition := childBox(reader, table, "ctts")
		offsets := boxBytes(reader, composition, 32<<20)
		if composition.name != "" && len(offsets) == 0 {
			return false
		}
		times = decodeMP4Cues(ctx, scale, sync, delta, offsets)
		return false
	})
	return times
}

func tableCount(data []byte, stride int) int {
	if len(data) < 8 {
		return 0
	}
	count := int64(binary.BigEndian.Uint32(data[4:8]))
	if count == 0 || count*int64(stride) != int64(len(data)-8) {
		return 0
	}
	return int(count)
}

func decodeMP4Cues(ctx context.Context, scale int64, sync, delta, offsets []byte) []int64 {
	keys, durations, compositions := tableCount(sync, 4), tableCount(delta, 8), tableCount(offsets, 8)
	if scale <= 0 || keys == 0 || durations == 0 || keys > maxCueCount || len(offsets) > 0 && compositions == 0 {
		return nil
	}
	var timeline []int64
	var ticks, previousKey, runStart, compStart int64
	var run, comp int
	for index := range keys {
		if ctx.Err() != nil {
			return nil
		}
		key := int64(binary.BigEndian.Uint32(sync[8+4*index:]))
		if key <= previousKey {
			return nil
		}
		previousKey = key
		for run < durations {
			start := 8 + run*8
			count := int64(binary.BigEndian.Uint32(delta[start:]))
			if key <= runStart+count {
				break
			}
			step := int64(binary.BigEndian.Uint32(delta[start+4:]))
			if step <= 0 || count > (math.MaxInt64-ticks)/step {
				return nil
			}
			ticks += count * step
			runStart += count
			run++
		}
		if run == durations {
			return nil
		}
		step := int64(binary.BigEndian.Uint32(delta[12+run*8:]))
		within := key - runStart - 1
		if step <= 0 || within > (math.MaxInt64-ticks)/step {
			return nil
		}
		pts := ticks + within*step
		if compositions > 0 {
			for comp < compositions {
				count := int64(binary.BigEndian.Uint32(offsets[8+8*comp:]))
				if key <= compStart+count {
					break
				}
				compStart += count
				comp++
			}
			if comp == compositions {
				return nil
			}
			value := binary.BigEndian.Uint32(offsets[12+8*comp:])
			offset := int64(value)
			if offsets[0] == 1 {
				offset = int64(int32(value))
			}
			if offset > 0 && pts > math.MaxInt64-offset {
				return nil
			}
			pts += offset
		}
		if pts < 0 || pts > math.MaxInt64/1000 {
			return nil
		}
		timeline = append(timeline, int64(math.Round(float64(pts)*1000/float64(scale))))
	}
	if len(timeline) > 0 {
		origin := timeline[0]
		for index := range timeline {
			timeline[index] -= origin
		}
	}
	return timeline
}

func localMP4Cues(ctx context.Context, input string, ordinal int) []int64 {
	file, err := os.Open(input)
	if err != nil {
		return nil
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() {
		return nil
	}
	return mp4Cues(ctx, file, info.Size(), ordinal)
}

func (engine *Engine) packetCues(ctx context.Context, spec Spec) []int64 {
	if engine.ffprobe == "" {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	release, err := engine.ProbeBudget.AcquireProbe(ctx)
	if err != nil {
		return nil
	}
	defer release()
	stream := "V:0"
	if spec.HasVideoIndex {
		stream = strconv.Itoa(spec.VideoIndex)
	}
	cmd := media.BackgroundCommand(ctx, engine.ffprobe, "-v", "error", "-protocol_whitelist", "file", "-select_streams", stream, "-show_packets", "-show_entries", "packet=pts_time,flags", "-of", "csv=p=0", spec.Input)
	output, err := cmd.StdoutPipe()
	if err != nil {
		return nil
	}
	if err = cmd.Start(); err != nil {
		return nil
	}
	var times []int64
	scanner := bufio.NewScanner(output)
	for scanner.Scan() {
		stamp, flags, ok := strings.Cut(scanner.Text(), ",")
		if !ok || !strings.Contains(flags, "K") {
			continue
		}
		seconds, err := strconv.ParseFloat(stamp, 64)
		if err != nil || math.IsNaN(seconds) || seconds < 0 || seconds*1000 > maxDurationMs {
			continue
		}
		times = append(times, int64(math.Round(seconds*1000)))
		if len(times) >= maxCueCount {
			cancel()
			break
		}
	}
	if scanner.Err() != nil {
		cancel()
	}
	if err := cmd.Wait(); err != nil || ctx.Err() != nil {
		return nil
	}
	if len(times) > 0 {
		origin := times[0]
		for index := range times {
			times[index] -= origin
		}
	}
	return times
}
