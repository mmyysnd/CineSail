// scanreport is a development-only, read-only media recognition report.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/mmyysnd/CineSail/internal/scanner"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
func run() error {
	kind := flag.String("kind", "movie", "movie / series / video")
	path := flag.String("path", "", "媒体根文件夹")
	format := flag.String("format", "text", "text / json")
	flag.Parse()
	if *path == "" && flag.NArg() == 1 {
		*path = flag.Arg(0)
	}
	if *path == "" {
		return fmt.Errorf("请指定媒体文件夹：go run ./tools/scanreport --kind movie --path <文件夹>")
	}
	if *kind != "movie" && *kind != "series" && *kind != "video" {
		return fmt.Errorf("内容形态必须为 movie、series 或 video")
	}
	if *format != "text" && *format != "json" {
		return fmt.Errorf("输出格式必须为 text 或 json")
	}
	root, err := filepath.Abs(*path)
	if err != nil {
		return err
	}
	files, warnings, err := scanner.Inventory(context.Background(), root)
	if err != nil {
		return err
	}
	result := scanner.Recognize(root, *kind, files, true)
	result.Warnings = append(warnings, result.Warnings...)
	for i := range result.Items {
		for j := range result.Items[i].Versions {
			v := &result.Items[i].Versions[j]
			if v.IsStrm && v.TargetKind != "local" {
				v.Target = ""
			}
		}
	}
	if *format == "json" {
		encoder := json.NewEncoder(os.Stdout)
		encoder.SetIndent("", "  ")
		return encoder.Encode(result)
	}
	versions, subtitles := 0, 0
	for _, item := range result.Items {
		prefix := ""
		label := item.Type
		switch item.Type {
		case "movie":
			label = "电影"
		case "series":
			label = "剧集"
		case "season":
			label = fmt.Sprintf("第 %d 季", item.SeasonNumber)
			prefix = "  "
		case "episode":
			label = fmt.Sprintf("第 %d 集", item.EpisodeNumber)
			if item.EpisodeEnd > item.EpisodeNumber {
				label = fmt.Sprintf("第 %d–%d 集", item.EpisodeNumber, item.EpisodeEnd)
			}
			prefix = "    "
		case "video":
			label = "视频"
		}
		year := ""
		if item.Year > 0 {
			year = fmt.Sprintf(" (%d)", item.Year)
		}
		fmt.Printf("%s[%s] %s%s\n", prefix, label, item.Title, year)
		rel, _ := filepath.Rel(root, item.Path)
		fmt.Printf("%s  路径：%s\n", prefix, rel)
		for _, v := range item.Versions {
			versions++
			name := v.VersionLabel
			if v.PartNumber > 0 {
				name = fmt.Sprintf("第 %d 段", v.PartNumber)
			}
			if name == "" {
				name = filepath.Base(v.Path)
			}
			target := "本地文件"
			if v.IsStrm {
				target = "链接：" + v.TargetKind
				if v.TargetKind == "" {
					target = "链接：待插件解析"
				}
			}
			fmt.Printf("%s  版本：%s（%s）\n", prefix, name, target)
			for _, s := range v.Subtitles {
				subtitles++
				flags := []string{}
				if s.IsDefault {
					flags = append(flags, "默认")
				}
				if s.IsForced {
					flags = append(flags, "强制")
				}
				if s.IsSDH {
					flags = append(flags, "听障")
				}
				fmt.Printf("%s    字幕：%s · %s · %s %s\n", prefix, filepath.Base(s.Path), s.Language, s.Title, strings.Join(flags, "、"))
			}
		}
		for _, art := range []struct{ name, path string }{{"海报", item.Poster}, {"背景", item.Backdrop}, {"缩略图", item.Thumb}} {
			if art.path != "" {
				rel, _ := filepath.Rel(root, art.path)
				fmt.Printf("%s  %s：%s\n", prefix, art.name, rel)
			}
		}
	}
	fmt.Printf("\n共 %d 个条目、%d 个版本、%d 个外挂字幕、%d 条提示。\n", len(result.Items), versions, subtitles, len(result.Warnings))
	for _, warning := range result.Warnings {
		fmt.Printf("提示：%s · %s\n", warning.Code, warning.Path)
	}
	return nil
}
