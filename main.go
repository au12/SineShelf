// SineShelf plays, labels and files a folder of recordings. The folder is the library.
package main

import (
	"context"
	"embed"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	_ "time/tzdata"
)

//go:embed VERSION
var versionFile string
var version = strings.TrimSpace(versionFile)

//go:embed web
var webFS embed.FS

func env(k, d string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return d
}

func main() {
	if len(os.Args) > 1 && os.Args[1] == "health" {
		c := http.Client{Timeout: 4 * time.Second}
		r, err := c.Get("http://127.0.0.1:" + env("PORT", "7463") + "/api/state")
		if err != nil || r.StatusCode != 200 {
			os.Exit(1)
		}
		return
	}
	syscall.Umask(0) // folders and files stay usable from the share, as Unraid expects
	dir, data := env("RECORDINGS", "/recordings"), env("DATA", "/data")
	fail := func(err error) {
		fmt.Fprintln(os.Stderr, "SineShelf can't start:", err)
		os.Exit(1)
	}
	if err := os.MkdirAll(data, 0o755); err != nil {
		fail(err)
	}
	set, err := loadSettings(data)
	if err != nil {
		fail(fmt.Errorf("settings.json can't be read: %w", err))
	}
	log := &Trace{file: filepath.Join(data, "debug.log"), start: time.Now(), debug: func() bool { return time.Now().Before(set.get().Debug) }}
	lib, err := openLibrary(dir, data, set, log)
	if err != nil {
		fail(fmt.Errorf("the recordings folder can't be opened: %w", err))
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go func() {
		if err := lib.scan(); err != nil {
			log.Warn("scan", plainErr(err))
		}
		lib.work(ctx)
	}()
	go func() {
		for range time.Tick(20 * time.Second) {
			lib.save()
		}
	}()
	srv := &http.Server{Addr: ":" + env("PORT", "7463"), Handler: (&Server{lib: lib, set: set, log: log}).handler(), ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 2 * time.Minute, MaxHeaderBytes: 32 << 10, BaseContext: nil}
	fmt.Printf("SineShelf %s on port %s\n", version, env("PORT", "7463"))
	go func() {
		<-ctx.Done()
		lib.write.Lock() // let a save finish
		c, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		srv.Shutdown(c)
		srv.Close()
	}()
	if err := srv.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
		fail(err)
	}
	lib.save()
}
