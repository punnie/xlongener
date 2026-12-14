// Package store implements a durable, concurrency-safe key/value store backed
// by an append-only log file.
//
// Every Put is appended to the log immediately, so a crash of the process
// never loses acknowledged writes; the log is fsynced to stable storage every
// sync interval (and on Close), bounding what an OS crash can lose. Reads are
// served from an in-memory map guarded by a RWMutex, so they scale with cores.
//
// The on-disk format is one "key,value" record per line, with both fields
// escaped by Escape. It is compatible with data files written by earlier
// versions of xlongener.
package store

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"strings"
	"sync"
	"time"
)

// ErrClosed is returned by Put after Close.
var ErrClosed = errors.New("store: closed")

// ErrInvalid is returned by Put for keys or values that cannot be stored.
var ErrInvalid = errors.New("store: key and value must be non-empty and contain no line breaks")

// Store is a durable map from string keys to string values.
type Store struct {
	mu    sync.RWMutex
	data  map[string]string
	file  *os.File
	dirty bool

	syncEveryPut bool

	syncMu sync.Mutex // serialises fsyncs against Close
	stop   chan struct{}
	done   chan struct{}
	log    *slog.Logger
}

// Open loads the log at path, creating it if needed, and returns a Store that
// appends to it. If syncInterval is positive the log is fsynced at that
// interval; otherwise every Put is fsynced before it returns.
func Open(path string, syncInterval time.Duration, logger *slog.Logger) (*Store, error) {
	if logger == nil {
		logger = slog.Default()
	}

	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0o644)
	if err != nil {
		return nil, fmt.Errorf("store: open %s: %w", path, err)
	}

	s := &Store{
		data: make(map[string]string),
		file: f,
		stop: make(chan struct{}),
		done: make(chan struct{}),
		log:  logger,
	}

	if err := s.load(); err != nil {
		f.Close()
		return nil, err
	}

	s.syncEveryPut = syncInterval <= 0
	if s.syncEveryPut {
		close(s.done)
	} else {
		go s.syncLoop(syncInterval)
	}

	return s, nil
}

// load replays the log into memory. A partial trailing record (left by a
// crash mid-write) is truncated away; malformed lines are skipped.
func (s *Store) load() error {
	if _, err := s.file.Seek(0, io.SeekStart); err != nil {
		return fmt.Errorf("store: seek: %w", err)
	}

	r := bufio.NewReaderSize(s.file, 64*1024)
	var good int64 // offset just past the last complete line
	skipped := 0

	for {
		line, err := r.ReadBytes('\n')
		if err != nil && !errors.Is(err, io.EOF) {
			return fmt.Errorf("store: read: %w", err)
		}
		if errors.Is(err, io.EOF) {
			// Anything after the last newline is an incomplete record.
			if len(line) > 0 {
				s.log.Warn("store: discarding incomplete trailing record", "bytes", len(line))
			}
			break
		}
		good += int64(len(line))

		key, value, ok := parseRecord(bytes.TrimRight(line, "\r\n"))
		if !ok {
			skipped++
			continue
		}
		s.data[key] = value
	}

	if skipped > 0 {
		s.log.Warn("store: skipped malformed records", "count", skipped)
	}

	if err := s.file.Truncate(good); err != nil {
		return fmt.Errorf("store: truncate: %w", err)
	}
	if _, err := s.file.Seek(good, io.SeekStart); err != nil {
		return fmt.Errorf("store: seek: %w", err)
	}
	s.log.Info("store: loaded", "records", len(s.data))
	return nil
}

func parseRecord(line []byte) (key, value string, ok bool) {
	k, v, found := bytes.Cut(line, []byte{','})
	if !found || len(k) == 0 {
		return "", "", false
	}
	key, err1 := Unescape(string(k))
	value, err2 := Unescape(string(v))
	if err1 != nil || err2 != nil {
		return "", "", false
	}
	return key, value, true
}

// Get returns the value stored under key.
func (s *Store) Get(key string) (string, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	v, ok := s.data[key]
	return v, ok
}

// Len returns the number of stored keys.
func (s *Store) Len() int {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return len(s.data)
}

// Put stores value under key. When it returns nil the record is in the log
// (and, with no sync interval, on stable storage). Re-putting an identical
// pair is a cheap no-op.
func (s *Store) Put(key, value string) error {
	if key == "" || strings.ContainsAny(key, "\r\n") || strings.ContainsAny(value, "\r\n") {
		return ErrInvalid
	}
	s.mu.RLock()
	existing, ok := s.data[key]
	s.mu.RUnlock()
	if ok && existing == value {
		return nil
	}

	record := Escape(key) + "," + Escape(value) + "\n"

	s.mu.Lock()
	defer s.mu.Unlock()
	if s.file == nil {
		return ErrClosed
	}
	if existing, ok := s.data[key]; ok && existing == value {
		return nil
	}
	if _, err := s.file.WriteString(record); err != nil {
		return fmt.Errorf("store: append: %w", err)
	}
	if s.syncEveryPut {
		if err := s.file.Sync(); err != nil {
			return fmt.Errorf("store: sync: %w", err)
		}
	} else {
		s.dirty = true
	}
	s.data[key] = value
	return nil
}

func (s *Store) syncLoop(interval time.Duration) {
	defer close(s.done)
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		select {
		case <-s.stop:
			return
		case <-t.C:
			if err := s.Sync(); err != nil {
				s.log.Error("store: periodic sync failed", "err", err)
			}
		}
	}
}

// Sync flushes appended records to stable storage.
func (s *Store) Sync() error {
	s.mu.Lock()
	f, dirty := s.file, s.dirty
	s.dirty = false
	s.mu.Unlock()
	if f == nil || !dirty {
		return nil
	}

	s.syncMu.Lock()
	defer s.syncMu.Unlock()
	if err := f.Sync(); err != nil {
		s.mu.Lock()
		s.dirty = true
		s.mu.Unlock()
		return err
	}
	return nil
}

// Close syncs and closes the log. Subsequent Puts fail with ErrClosed;
// Gets keep working from memory.
func (s *Store) Close() error {
	select {
	case <-s.stop:
	default:
		close(s.stop)
	}
	<-s.done

	s.syncMu.Lock()
	defer s.syncMu.Unlock()
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.file == nil {
		return nil
	}
	err := errors.Join(s.file.Sync(), s.file.Close())
	s.file = nil
	return err
}
