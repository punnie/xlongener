// Command xlongener serves the URL longener.
package main

import (
	"context"
	"embed"
	"errors"
	"flag"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/punnie/xlongener/internal/longener"
	"github.com/punnie/xlongener/internal/server"
	"github.com/punnie/xlongener/internal/store"
)

//go:embed public
var publicFiles embed.FS

func main() {
	var (
		filename = flag.String("filename", envOr("XLONGENER_FILENAME", "zimbabwe.txt"), "path to the data store")
		interval = secondsOrDuration(0)
		port     = flag.String("port", envOr("PORT", "4242"), "port for the web server")
		listen   = flag.String("listen", envOr("XLONGENER_LISTEN", ""), "address to listen on (overrides -port), e.g. 127.0.0.1:4242 or unix:/run/xlongener.sock")
		verbose  = flag.Bool("v", false, "log every request")
	)
	flag.Var(&interval, "interval", "how often to fsync the data store, e.g. 1s or 500ms (a bare number means seconds); 0 fsyncs on every write")
	flag.Parse()

	level := slog.LevelInfo
	if *verbose {
		level = slog.LevelDebug
	}
	logger := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: level}))
	slog.SetDefault(logger)

	addr := *listen
	if addr == "" {
		addr = ":" + *port
	}
	if err := run(*filename, time.Duration(interval), addr, logger); err != nil {
		logger.Error("fatal", "err", err)
		os.Exit(1)
	}
}

func run(filename string, interval time.Duration, addr string, logger *slog.Logger) error {
	st, err := store.Open(filename, interval, logger)
	if err != nil {
		return err
	}
	defer func() {
		if err := st.Close(); err != nil {
			logger.Error("closing store", "err", err)
		}
	}()

	public, err := fs.Sub(publicFiles, "public")
	if err != nil {
		return err
	}

	srv := &http.Server{
		Handler:           server.New(longener.New(st), public, logger),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      10 * time.Second,
		IdleTimeout:       120 * time.Second,
		MaxHeaderBytes:    64 << 10,
		ErrorLog:          slog.NewLogLogger(logger.Handler(), slog.LevelWarn),
	}

	ln, err := listener(addr)
	if err != nil {
		return err
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	errc := make(chan error, 1)
	go func() { errc <- srv.Serve(ln) }()
	logger.Info("listening", "addr", ln.Addr().String(), "store", filename)

	select {
	case err := <-errc:
		return err
	case <-ctx.Done():
	}

	logger.Info("shutting down")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		return err
	}
	if err := <-errc; !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

func listener(addr string) (net.Listener, error) {
	if path, ok := strings.CutPrefix(addr, "unix:"); ok {
		_ = os.Remove(path) // stale socket from an earlier run
		return net.Listen("unix", path)
	}
	return net.Listen("tcp", addr)
}

// secondsOrDuration is a flag value that accepts a Go duration ("1s") or, for
// compatibility with earlier versions, a bare number of seconds ("30").
type secondsOrDuration time.Duration

func (d *secondsOrDuration) String() string { return time.Duration(*d).String() }

func (d *secondsOrDuration) Set(s string) error {
	if n, err := strconv.Atoi(s); err == nil {
		*d = secondsOrDuration(time.Duration(n) * time.Second)
		return nil
	}
	v, err := time.ParseDuration(s)
	if err != nil {
		return err
	}
	*d = secondsOrDuration(v)
	return nil
}

func envOr(key, fallback string) string {
	if v, ok := os.LookupEnv(key); ok && v != "" {
		return v
	}
	return fallback
}
