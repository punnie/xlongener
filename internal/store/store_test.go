package store

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestEscapeRoundtrip(t *testing.T) {
	cases := []string{"", "hello", "hello!", "hello#!", "hello, world!", "#,", "!,", "##!!,,#", "!!!", "#", ",#!", "http://x/#!/a,b"}
	for _, c := range cases {
		e := Escape(c)
		if strings.Contains(e, ",") {
			t.Errorf("Escape(%q) = %q contains a comma", c, e)
		}
		got, err := Unescape(e)
		if err != nil || got != c {
			t.Errorf("Unescape(Escape(%q)) = %q, %v", c, got, err)
		}
	}
	if _, err := Unescape("a!b"); err == nil {
		t.Error("lone '!' should be rejected")
	}
}

func open(t *testing.T, path string, interval time.Duration) *Store {
	t.Helper()
	s, err := Open(path, interval, nil)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestPersistence(t *testing.T) {
	for _, interval := range []time.Duration{0, time.Hour} {
		t.Run(fmt.Sprint(interval), func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "data.txt") // does not exist yet
			s := open(t, path, interval)
			if err := s.Put("first", "primeiro"); err != nil {
				t.Fatal(err)
			}
			if err := s.Put("second", "a,b!#,c"); err != nil {
				t.Fatal(err)
			}
			if err := s.Put("first", "primeiro"); err != nil { // no-op
				t.Fatal(err)
			}
			if v, _ := s.Get("first"); v != "primeiro" {
				t.Errorf("Get(first) = %q", v)
			}
			if err := s.Close(); err != nil {
				t.Fatal(err)
			}
			if err := s.Put("x", "y"); err != ErrClosed {
				t.Errorf("Put after Close = %v", err)
			}

			s = open(t, path, interval)
			defer s.Close()
			if s.Len() != 2 {
				t.Errorf("Len = %d, want 2", s.Len())
			}
			if v, _ := s.Get("second"); v != "a,b!#,c" {
				t.Errorf("Get(second) = %q", v)
			}
		})
	}
}

func TestLoadsLegacyFileAndRecovers(t *testing.T) {
	path := filepath.Join(t.TempDir(), "zimbabwe.txt")
	legacy := "k1," + Escape("http://a.b/?x=1,2") + "\n" +
		"garbage-without-comma\n" +
		"k2,http://c.d\n" +
		"k3,http://trunc" // crash mid-append
	if err := os.WriteFile(path, []byte(legacy), 0o644); err != nil {
		t.Fatal(err)
	}

	s := open(t, path, 0)
	if v, _ := s.Get("k1"); v != "http://a.b/?x=1,2" {
		t.Errorf("k1 = %q", v)
	}
	if _, ok := s.Get("k3"); ok {
		t.Error("incomplete record was loaded")
	}
	if err := s.Put("k4", "http://e.f"); err != nil {
		t.Fatal(err)
	}
	s.Close()

	s = open(t, path, 0)
	defer s.Close()
	for _, k := range []string{"k1", "k2", "k4"} {
		if _, ok := s.Get(k); !ok {
			t.Errorf("%s missing after reopen", k)
		}
	}
}

func TestPutRejectsNewlines(t *testing.T) {
	s := open(t, filepath.Join(t.TempDir(), "d"), 0)
	defer s.Close()
	if err := s.Put("k", "a\nb"); err != ErrInvalid {
		t.Errorf("Put = %v", err)
	}
}

func TestConcurrent(t *testing.T) {
	path := filepath.Join(t.TempDir(), "d")
	s := open(t, path, 10*time.Millisecond)
	var wg sync.WaitGroup
	for g := 0; g < 8; g++ {
		wg.Add(1)
		go func(g int) {
			defer wg.Done()
			for i := 0; i < 200; i++ {
				k := fmt.Sprintf("k%d", i%50)
				if err := s.Put(k, "v"+k); err != nil {
					t.Error(err)
				}
				s.Get(k)
			}
		}(g)
	}
	wg.Wait()
	s.Close()

	data, _ := os.ReadFile(path)
	if n := strings.Count(string(data), "\n"); n != 50 {
		t.Errorf("log has %d records, want 50 (duplicates should not be appended)", n)
	}
}
