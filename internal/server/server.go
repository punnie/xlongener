// Package server exposes the longener over HTTP.
package server

import (
	"errors"
	"io/fs"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/punnie/xlongener/internal/longener"
)

// maxFormBytes bounds request bodies for /create.
const maxFormBytes = 64 << 10

// Server is the HTTP front end.
type Server struct {
	svc    *longener.Service
	static http.Handler
	log    *slog.Logger
	mux    *http.ServeMux
}

// New returns a handler that serves the API and the static site in public.
func New(svc *longener.Service, public fs.FS, logger *slog.Logger) http.Handler {
	if logger == nil {
		logger = slog.Default()
	}
	s := &Server{
		svc:    svc,
		static: http.FileServerFS(public),
		log:    logger,
		mux:    http.NewServeMux(),
	}

	s.mux.HandleFunc("GET /create", s.handleCreate)
	s.mux.HandleFunc("POST /create", s.handleCreate)
	s.mux.HandleFunc("GET /healthz", s.handleHealth)
	s.mux.HandleFunc("GET /", s.handleFetch)

	return s.middleware(s.mux)
}

func (s *Server) handleCreate(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxFormBytes)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}

	key, err := s.svc.Longen(r.Form.Get("url"))
	switch {
	case errors.Is(err, longener.ErrInvalidURL):
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	case err != nil:
		s.log.Error("longen failed", "err", err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Write([]byte(key))
}

func (s *Server) handleFetch(w http.ResponseWriter, r *http.Request) {
	key := strings.TrimPrefix(r.URL.Path, "/")
	if !longener.IsKey(key) {
		// "/", "/site.css", ... come from the embedded site.
		s.static.ServeHTTP(w, r)
		return
	}

	location, ok := s.svc.Resolve(key)
	if !ok {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	http.Redirect(w, r, location, http.StatusFound)
}

func (s *Server) handleHealth(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Write([]byte("ok\n"))
}

type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (sr *statusRecorder) WriteHeader(code int) {
	sr.status = code
	sr.ResponseWriter.WriteHeader(code)
}

func (s *Server) middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}

		defer func() {
			if v := recover(); v != nil {
				if v == http.ErrAbortHandler {
					panic(v)
				}
				s.log.Error("panic serving request", "path", r.URL.Path, "panic", v)
				http.Error(rec, "internal error", http.StatusInternalServerError)
			}
			s.log.Debug("request",
				"method", r.Method,
				"path", r.URL.Path,
				"status", rec.status,
				"duration", time.Since(start))
		}()

		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		next.ServeHTTP(rec, r)
	})
}
