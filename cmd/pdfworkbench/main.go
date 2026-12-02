package main

import (
	"context"
	"embed"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"pdfworkbench/internal/server"
)

//go:embed web
var assets embed.FS

func main() {
	if len(os.Args) < 2 || os.Args[1] != "serve" {
		fmt.Fprintln(os.Stderr, "用法: pdfworkbench serve [-listen 127.0.0.1:8080]")
		os.Exit(2)
	}
	flags := flag.NewFlagSet("serve", flag.ExitOnError)
	addr := flags.String("listen", "127.0.0.1:8080", "HTTP 监听地址")
	flags.Parse(os.Args[2:])
	web, err := fs.Sub(assets, "web")
	if err != nil {
		log.Fatal(err)
	}
	if _, err := fs.Stat(web, "index.html"); err != nil {
		log.Fatal("请先运行 make web 生成并嵌入 Web 客户端")
	}
	app := &http.Server{Addr: *addr, Handler: server.Router("", "", http.FileServer(http.FS(web))), ReadHeaderTimeout: 10 * time.Second, ReadTimeout: 3 * time.Minute, IdleTimeout: time.Minute}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	done := make(chan error, 1)
	go func() { done <- app.ListenAndServe() }()
	log.Printf("PDF工作台 http://%s", *addr)
	select {
	case err := <-done:
		if !errors.Is(err, http.ErrServerClosed) {
			log.Fatal(err)
		}
	case <-ctx.Done():
		shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		app.Shutdown(shutdown)
	}
}
