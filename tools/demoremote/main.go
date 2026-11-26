// demoremote 是验证脚本用的临时文件服务：把一个目录用 HTTP 提供出来（支持按范围读取），
// 用来扮演 .strm 指向的"远端地址"。只在本机验证时使用，不属于 CineSail 本身。
package main

import (
	"flag"
	"fmt"
	"net/http"
	"os"
	"time"
)

func main() {
	dir := flag.String("dir", "", "directory to serve")
	addr := flag.String("addr", "127.0.0.1:7247", "listen address")
	flag.Parse()
	if *dir == "" {
		fmt.Fprintln(os.Stderr, "usage: demoremote --dir <directory> [--addr host:port]")
		os.Exit(2)
	}
	server := &http.Server{Addr: *addr, Handler: http.FileServer(http.Dir(*dir)), ReadHeaderTimeout: 10 * time.Second}
	if err := server.ListenAndServe(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
