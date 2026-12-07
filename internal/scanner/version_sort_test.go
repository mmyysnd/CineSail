package scanner

import (
	"context"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestVersionFallbackLabelsExtended(t *testing.T) {
	cases := []struct {
		paths []string
		want  []string
	}{
		{[]string{"晨钟暮鼓1.mp4", "晨钟暮鼓2.mp4", "晨钟暮鼓3.mp4"}, []string{"晨钟暮鼓1", "晨钟暮鼓2", "晨钟暮鼓3"}},
		{[]string{"晨钟暮鼓 1.mp4", "晨钟暮鼓 2.mp4", "晨钟暮鼓 3.mp4"}, []string{"1", "2", "3"}},
		{[]string{"Film (2010).mkv", "Film (2010) - 4K HDR.mkv"}, []string{"Film (2010)", "4K HDR"}},
		{[]string{"Film (2010).mkv", "Film (2010).1080p.mkv"}, []string{"Film (2010)", "1080p"}},
	}
	for _, c := range cases {
		got := VersionFallbackLabels(c.paths)
		if !slices.Equal(got, c.want) {
			t.Errorf("VersionFallbackLabels(%v) = %v, want %v", c.paths, got, c.want)
		}
	}
}

func TestDedicatedFolderExplicitVersionLabel(t *testing.T) {
	root := t.TempDir()
	files := testFiles(
		root,
		"片名A/片名A - [1080p].mp4",
		"片名B/片名B - 特别剪辑.mp4",
		"片名C/片名C.mp4",
		"晨钟暮鼓/晨钟暮鼓1.mp4",
		"晨钟暮鼓/晨钟暮鼓2.mp4",
		"晨钟暮鼓/晨钟暮鼓3.mp4",
	)
	res := Recognize(root, "movie", files, true)
	byTitle := map[string]Item{}
	for _, item := range res.Items {
		byTitle[item.Title] = item
	}
	if v := byTitle["片名A"].Versions; len(v) != 1 || v[0].VersionLabel != "1080p" {
		t.Fatalf("片名A versions = %+v", v)
	}
	if v := byTitle["片名B"].Versions; len(v) != 1 || v[0].VersionLabel != "特别剪辑" {
		t.Fatalf("片名B versions = %+v", v)
	}
	if v := byTitle["片名C"].Versions; len(v) != 1 || v[0].VersionLabel != "" {
		t.Fatalf("片名C versions = %+v", v)
	}
	if v := byTitle["晨钟暮鼓"].Versions; len(v) != 3 {
		t.Fatalf("晨钟暮鼓 versions = %+v", v)
	} else {
		for _, ver := range v {
			if ver.VersionLabel != "" {
				t.Errorf("expected unlabeled version for %s, got %q", ver.Path, ver.VersionLabel)
			}
		}
	}
}

func TestVersionComparatorFixedOrder(t *testing.T) {
	sortLabels := func(list []VersionSortKey) []string {
		SortVersions(list, func(v VersionSortKey) VersionSortKey { return v })
		out := make([]string, len(list))
		for i, v := range list {
			out[i] = v.Label
		}
		return out
	}

	t.Run("parts-before-quality-and-ascending", func(t *testing.T) {
		got := sortLabels([]VersionSortKey{
			{ID: 1, Path: "/media/M/M - 4K.mp4", Label: "4K"},
			{ID: 2, Path: "/media/M/M - part10.mp4", Label: "Part 10", PartNumber: 10},
			{ID: 3, Path: "/media/M/M - part2.mp4", Label: "Part 2", PartNumber: 2},
			{ID: 4, Path: "/media/M/M - part1.mp4", Label: "Part 1", PartNumber: 1},
		})
		want := []string{"Part 1", "Part 2", "Part 10", "4K"}
		if !slices.Equal(got, want) {
			t.Fatalf("got %v, want %v", got, want)
		}
	})

	t.Run("declared-resolution-and-hdr-tiers", func(t *testing.T) {
		got := sortLabels([]VersionSortKey{
			{ID: 1, Path: "/media/M/M - 导演版.mp4", Label: "导演版"},
			{ID: 2, Path: "/media/M/M - SD.mp4", Label: "SD"},
			{ID: 3, Path: "/media/M/M - 480p.mp4", Label: "480p"},
			{ID: 4, Path: "/media/M/M - 720p.mp4", Label: "720p"},
			{ID: 5, Path: "/media/M/M - 1080p.mp4", Label: "1080p"},
			{ID: 6, Path: "/media/M/M - 1080p HDR.mp4", Label: "1080p HDR"},
			{ID: 7, Path: "/media/M/M - 4K.mp4", Label: "4K"},
			{ID: 8, Path: "/media/M/M - 4K HDR.mp4", Label: "4K HDR"},
			{ID: 9, Path: "/media/M/M - 4K HDR10+.mp4", Label: "4K HDR10+"},
			{ID: 10, Path: "/media/M/M - 4K DV.mp4", Label: "4K DV"},
			{ID: 11, Path: "/media/M/M - 8K.mp4", Label: "8K"},
		})
		want := []string{"8K", "4K DV", "4K HDR10+", "4K HDR", "4K", "1080p HDR", "1080p", "720p", "480p", "SD", "导演版"}
		if !slices.Equal(got, want) {
			t.Fatalf("got %v, want %v", got, want)
		}
	})

	t.Run("ignores-parent-folder-and-false-tokens", func(t *testing.T) {
		// 父目录名为 "4K Movies" 或文件名含 DVD / HDRip / USD / DTS-HD 不应被误判为清晰度/HDR 档位。
		got := sortLabels([]VersionSortKey{
			{ID: 1, Path: "/media/4K Movies/晨钟暮鼓/晨钟暮鼓10.mp4", Label: "晨钟暮鼓10"},
			{ID: 2, Path: "/media/4K Movies/晨钟暮鼓/晨钟暮鼓2.mp4", Label: "晨钟暮鼓2"},
			{ID: 3, Path: "/media/4K Movies/晨钟暮鼓/晨钟暮鼓1.mp4", Label: "晨钟暮鼓1"},
			{ID: 4, Path: "/media/4K Movies/晨钟暮鼓/晨钟暮鼓3.mp4", Label: "晨钟暮鼓3"},
		})
		want := []string{"晨钟暮鼓1", "晨钟暮鼓2", "晨钟暮鼓3", "晨钟暮鼓10"}
		if !slices.Equal(got, want) {
			t.Fatalf("got %v, want %v", got, want)
		}
		for _, tok := range []string{"DVD", "HDRip", "USD", "SSD", "DTS-HD", "Blade Runner 2049"} {
			if r, h := declaredQualityTiers(tok, tok+".mkv"); r != 0 || h != 0 {
				t.Errorf("false positive quality tier for %q: res=%d hdr=%d", tok, r, h)
			}
		}
	})

	t.Run("multilingual-universal-natural-sort", func(t *testing.T) {
		got := sortLabels([]VersionSortKey{
			{ID: 1, Path: "/m/Beta 10.mp4", Label: "Beta 10"},
			{ID: 2, Path: "/m/alpha 2.mp4", Label: "alpha 2"},
			{ID: 3, Path: "/m/Alpha 10.mp4", Label: "Alpha 10"},
			{ID: 4, Path: "/m/alpha 1.mp4", Label: "alpha 1"},
			{ID: 5, Path: "/m/beta 2.mp4", Label: "beta 2"},
		})
		want := []string{"alpha 1", "alpha 2", "Alpha 10", "beta 2", "Beta 10"}
		if !slices.Equal(got, want) {
			t.Fatalf("got %v, want %v", got, want)
		}

		// 日文与韩文带数字同样按数值自然排序。
		ja := sortLabels([]VersionSortKey{
			{ID: 1, Path: "/m/バージョン10.mp4", Label: "バージョン10"},
			{ID: 2, Path: "/m/バージョン2.mp4", Label: "バージョン2"},
			{ID: 3, Path: "/m/バージョン1.mp4", Label: "バージョン1"},
		})
		if !slices.Equal(ja, []string{"バージョン1", "バージョン2", "バージョン10"}) {
			t.Fatalf("japanese natural sort = %v", ja)
		}

		ko := sortLabels([]VersionSortKey{
			{ID: 1, Path: "/m/버전10.mp4", Label: "버전10"},
			{ID: 2, Path: "/m/버전2.mp4", Label: "버전2"},
		})
		if !slices.Equal(ko, []string{"버전2", "버전10"}) {
			t.Fatalf("korean natural sort = %v", ko)
		}
	})
}

func TestScanPreservesOriginalNamesAfterProbingAndTracksExplicitFlag(t *testing.T) {
	e, d, root, id := scanTest(t, "movie")
	ctx := context.Background()

	// 1. 多文件未打标签（含同名 .mp4 与 .strm）。
	dir := filepath.Join(root, "晨钟暮鼓")
	put(t, filepath.Join(dir, "晨钟暮鼓1.mp4"), "video-1")
	put(t, filepath.Join(dir, "晨钟暮鼓2.mp4"), "video-2")
	put(t, filepath.Join(dir, "晨钟暮鼓3.mp4"), "video-3")
	put(t, filepath.Join(dir, "晨钟暮鼓1.strm"), "https://example.invalid/1.mp4\n")
	put(t, filepath.Join(dir, "晨钟暮鼓2.strm"), "https://example.invalid/2.mp4\n")
	put(t, filepath.Join(dir, "晨钟暮鼓3.strm"), "https://example.invalid/3.mp4\n")

	// 2. 单文件打 Jellyfin 风格标签 vs 单文件未打标签。
	put(t, filepath.Join(root, "单文件方括号", "单文件方括号 - [1080p].mp4"), "bracket-single")
	put(t, filepath.Join(root, "单文件导演", "单文件导演 - 导演版.mp4"), "director-single")
	put(t, filepath.Join(root, "单文件无标", "单文件无标.mp4"), "plain-single")

	if _, err := e.Scan(ctx, id, false); err != nil {
		t.Fatal(err)
	}

	// 模拟探测结果（包括把 晨钟暮鼓3.strm 探测成最高码率 4K、把单文件无标探测成 1080p），再扫一次确认不会被改名。
	if _, err := d.Write.ExecContext(ctx, `UPDATE media_files SET width=1920,height=1080,bitrate=8000000,video_codec='h264',probed_at=100 WHERE path LIKE '%晨钟暮鼓1.mp4' OR path LIKE '%单文件无标.mp4'`); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Write.ExecContext(ctx, `UPDATE media_files SET width=3840,height=2160,bitrate=30000000,video_codec='hevc',hdr='hdr10',probed_at=100 WHERE path LIKE '%晨钟暮鼓3.strm'`); err != nil {
		t.Fatal(err)
	}
	if _, err := e.Scan(ctx, id, false); err != nil {
		t.Fatal(err)
	}

	type row struct {
		path      string
		label     string
		explicit  bool
		isDefault bool
	}
	readMovie := func(title string) []row {
		t.Helper()
		rows, err := d.Read.QueryContext(ctx, `SELECT f.path,f.version_label,f.version_explicit,f.is_default FROM media_files f JOIN items i ON i.id=f.item_id WHERE i.title=? AND f.missing_since IS NULL ORDER BY f.id`, title)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		var out []row
		for rows.Next() {
			var r row
			if err := rows.Scan(&r.path, &r.label, &r.explicit, &r.isDefault); err != nil {
				t.Fatal(err)
			}
			out = append(out, r)
		}
		return out
	}

	bell := readMovie("晨钟暮鼓")
	if len(bell) != 6 {
		t.Fatalf("晨钟暮鼓 count = %d, want 6", len(bell))
	}
	labels := map[string]row{}
	for _, r := range bell {
		labels[filepath.Base(r.path)] = r
		if r.explicit {
			t.Errorf("unlabeled %s marked explicit", r.path)
		}
	}
	wantLabels := map[string]string{
		"晨钟暮鼓1.mp4":  "晨钟暮鼓1",
		"晨钟暮鼓1.strm": "晨钟暮鼓1 (2)",
		"晨钟暮鼓2.mp4":  "晨钟暮鼓2",
		"晨钟暮鼓2.strm": "晨钟暮鼓2 (2)",
		"晨钟暮鼓3.mp4":  "晨钟暮鼓3",
		"晨钟暮鼓3.strm": "晨钟暮鼓3 (2)",
	}
	for base, want := range wantLabels {
		if got := labels[base].label; got != want {
			t.Errorf("%s label = %q, want %q", base, got, want)
		}
	}
	// 默认版本仍选已探测画质最高的 晨钟暮鼓3.strm，供直接点「播放」使用。
	if !labels["晨钟暮鼓3.strm"].isDefault {
		t.Errorf("expected 晨钟暮鼓3.strm to be default version, got %+v", labels)
	}

	if v := readMovie("单文件方括号"); len(v) != 1 || v[0].label != "1080p" || !v[0].explicit {
		t.Fatalf("单文件方括号 = %+v", v)
	}
	if v := readMovie("单文件导演"); len(v) != 1 || v[0].label != "导演版" || !v[0].explicit {
		t.Fatalf("单文件导演 = %+v", v)
	}
	if v := readMovie("单文件无标"); len(v) != 1 || v[0].label != "单文件无标" || v[0].explicit || strings.Contains(v[0].label, "1080p") {
		t.Fatalf("单文件无标 = %+v", v)
	}
}
