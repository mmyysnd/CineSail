package playback

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"io"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

const maxPlaylistBytes = 2 << 20

var (
	uriAttribute = regexp.MustCompile(`(?:^|[,:])(?:[A-Z0-9-]*-)?URI="([^"\r\n]*)"`)
	playlistTags = []string{"#EXT-X-MEDIA", "#EXT-X-I-FRAME-STREAM-INF", "#EXT-X-RENDITION-REPORT", "#EXT-X-IMAGE-STREAM-INF"}
)

func (s *Service) relayCipher() (cipher.AEAD, error) {
	s.relayKeyOnce.Do(func() {
		var secret [32]byte
		rand.Read(secret[:])
		block, err := aes.NewCipher(secret[:])
		if err != nil {
			s.relayKeyErr = err
			return
		}
		s.relayKey, s.relayKeyErr = cipher.NewGCMWithRandomNonce(block)
	})
	return s.relayKey, s.relayKeyErr
}

func relayScope(id string, revision uint64) []byte {
	return []byte(id + ":" + strconv.FormatUint(revision, 10))
}

func (s *Service) ServeRelayHLS(w http.ResponseWriter, r *http.Request, owner Owner, id, name string) error {
	src, err := s.touch(owner, id)
	if err != nil {
		return err
	}
	if !src.hls || !src.proxied || src.job != nil {
		return sessionNotFound()
	}
	if name == "index.m3u8" {
		return s.relay(w, r, id, src, src.target, true, true)
	}
	encoded, ext, _ := strings.Cut(name, ".")
	if encoded == "" || (ext != "m3u8" && ext != "bin") || len(name) > 16<<10 {
		return sessionNotFound()
	}
	sealed, err := base64.RawURLEncoding.Strict().DecodeString(encoded)
	if err != nil {
		return sessionNotFound()
	}
	key, err := s.relayCipher()
	if err != nil {
		return err
	}
	plain, err := key.Open(nil, nil, sealed, relayScope(id, src.revision))
	if err != nil || len(plain) < 2 || (plain[0] == 1) != (ext == "m3u8") {
		return sessionNotFound()
	}
	return s.relay(w, r, id, src, string(plain[1:]), plain[0] == 1, true)
}

func (s *Service) writePlaylist(w http.ResponseWriter, r *http.Request, id string, src source, resp *http.Response) error {
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxPlaylistBytes+1))
	if err != nil || len(raw) > maxPlaylistBytes || !strings.HasPrefix(strings.TrimPrefix(string(raw), "\uFEFF"), "#EXTM3U") {
		return playError(502, "source_unreachable", "invalid remote HLS playlist")
	}
	key, err := s.relayCipher()
	if err != nil {
		return err
	}
	rewrite := func(relative string, playlist bool) (string, error) {
		if len(relative) == 0 || len(relative) > 8192 || strings.Contains(relative, "{$") {
			return "", errors.New("invalid HLS URI")
		}
		address, err := resp.Request.URL.Parse(relative)
		if err != nil || address.Hostname() == "" || (address.Scheme != "http" && address.Scheme != "https") {
			return "", errors.New("unsupported HLS URI")
		}
		address.Fragment = ""
		kind, ext := byte(0), ".bin"
		if playlist || strings.HasSuffix(strings.ToLower(address.Path), ".m3u8") {
			kind, ext = 1, ".m3u8"
		}
		sealed := key.Seal(nil, nil, append([]byte{kind}, address.String()...), relayScope(id, src.revision))
		return "/api/stream/" + id + "/proxy/hls/" + base64.RawURLEncoding.EncodeToString(sealed) + ext, nil
	}
	text, err := rewritePlaylist(string(raw), rewrite)
	if err != nil {
		return playError(502, "source_unreachable", "unsupported remote HLS playlist")
	}
	w.Header().Set("Content-Type", "application/vnd.apple.mpegurl")
	w.Header().Set("Cache-Control", "private, no-store")
	if r.Method != http.MethodHead {
		_, _ = io.WriteString(w, text)
	}
	return nil
}

func rewritePlaylist(text string, rewrite func(string, bool) (string, error)) (string, error) {
	var out strings.Builder
	child := false
	for line := range strings.SplitSeq(strings.TrimPrefix(text, "\uFEFF"), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if strings.HasPrefix(line, "#") {
			if !strings.HasPrefix(line, "#EXT") {
				continue
			}
			tag, _, _ := strings.Cut(line, ":")
			if tag == "#EXT-X-DEFINE" || tag == "#EXT-X-CONTENT-STEERING" {
				return "", errors.New("unsupported indirect playlist target")
			}
			if tag == "#EXT-X-STREAM-INF" {
				child = true
			}
			attrs := uriAttribute.FindAllStringSubmatchIndex(line, -1)
			last := 0
			for _, pos := range attrs {
				out.WriteString(line[last:pos[2]])
				target, err := rewrite(line[pos[2]:pos[3]], slices.Contains(playlistTags, tag))
				if err != nil {
					return "", err
				}
				out.WriteString(target)
				last = pos[3]
			}
			out.WriteString(line[last:])
		} else {
			uri, err := rewrite(line, child)
			if err != nil {
				return "", err
			}
			out.WriteString(uri)
			child = false
		}
		out.WriteByte('\n')
		if out.Len() > 8*maxPlaylistBytes {
			return "", errors.New("remote HLS playlist too large")
		}
	}
	return out.String(), nil
}
