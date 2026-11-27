package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
)

func generate(output string, movies, episodes int) error {
	if movies < 0 || episodes < 0 || movies > 1_000_000 || episodes > 1_000_000 || movies+episodes == 0 {
		return fmt.Errorf("电影与分集数量须为 0–1000000，且不能同时为零")
	}
	if err := os.MkdirAll(filepath.Dir(output), 0o755); err != nil {
		return err
	}
	if err := os.Mkdir(output, 0o755); err != nil {
		return fmt.Errorf("只在新目录生成，请指定尚不存在的 --output：%w", err)
	}
	payload := make([]byte, 1024)
	write := func(folder, name string) error {
		if err := os.MkdirAll(folder, 0o755); err != nil {
			return err
		}
		return os.WriteFile(filepath.Join(folder, name), payload, 0o644)
	}
	for index := range movies {
		title := fmt.Sprintf("航线 M%06d (2024)", index+1)
		if err := write(filepath.Join(output, "movies", title), title+".mkv"); err != nil {
			return err
		}
	}
	for index := range episodes {
		title := fmt.Sprintf("航程 S%05d", index/40+1)
		season, episode := index%40/20+1, index%20+1
		if err := write(filepath.Join(output, "series", title, fmt.Sprintf("Season %02d", season)), fmt.Sprintf("%s S%02dE%02d.mkv", title, season, episode)); err != nil {
			return err
		}
	}
	return nil
}

func main() {
	output := flag.String("output", filepath.Join("testdata", "library", "scale"), "尚不存在的输出目录")
	movies := flag.Int("movies", 6000, "电影数")
	episodes := flag.Int("episodes", 4000, "分集数（每季 20 集，每剧 2 季）")
	flag.Parse()
	if flag.NArg() != 0 {
		flag.Usage()
		os.Exit(2)
	}
	if err := generate(*output, *movies, *episodes); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	fmt.Printf("%s：%d 部电影、%d 个分集；每个文件为 1024 字节的无效视频，只用于规模测量。\n", *output, *movies, *episodes)
}
