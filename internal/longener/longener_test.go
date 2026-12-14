package longener

import (
	"crypto/sha256"
	"errors"
	"strings"
	"testing"
)

// legacyTransform is the original implementation, kept to prove keys are
// unchanged so existing links keep working.
func legacyTransform(message string) string {
	h := sha256.New()
	h.Write([]byte(message))
	x := h.Sum(nil)
	k := ""
	for i := uint(0); i < uint(8*len(x)); i++ {
		if (x[i/8]>>(i%8))%2 == 0 {
			k += "x"
		} else {
			k += "X"
		}
	}
	return k
}

func TestTransformMatchesLegacy(t *testing.T) {
	for _, s := range []string{"", "hello", "bye", "http://pokemon.com", "http://a.b/ünï,cødé!#"} {
		if got, want := Transform(s), legacyTransform(s); got != want {
			t.Errorf("Transform(%q) differs from legacy:\n got %s\nwant %s", s, got, want)
		}
	}
}

func TestTransform(t *testing.T) {
	k := Transform("hello")
	if len(k) != KeyLength || !IsKey(k) {
		t.Fatalf("bad key %q", k)
	}
	if Transform("bye") == k {
		t.Error("distinct inputs produced the same key")
	}
}

func TestIsKey(t *testing.T) {
	if IsKey("") || IsKey("site.css") || IsKey(strings.Repeat("x", KeyLength-1)) || IsKey(strings.Repeat("y", KeyLength)) {
		t.Error("IsKey accepted a non-key")
	}
}

func TestNormalize(t *testing.T) {
	ok := map[string]string{
		"pokemon.com":             "http://pokemon.com",
		"pokemon.com ":            "http://pokemon.com",
		"pokemon.com\n":           "http://pokemon.com",
		"http://pokemon.com":      "http://pokemon.com",
		"  http://pokemon.com  ":  "http://pokemon.com",
		"https://a.b/c?d=e,f#!/g": "https://a.b/c?d=e,f#!/g",
	}
	for in, want := range ok {
		got, err := Normalize(in)
		if err != nil || got != want {
			t.Errorf("Normalize(%q) = %q, %v; want %q", in, got, err, want)
		}
	}

	bad := []string{
		"", "   ",
		"javascript:alert(1)",
		"javascript://%0aalert(1)",
		"ftp://example.com",
		"http://",
		"http://a.b/\x00",
		"http://a.b/" + strings.Repeat("a", MaxURLLength),
	}
	for _, in := range bad {
		if got, err := Normalize(in); !errors.Is(err, ErrInvalidURL) {
			t.Errorf("Normalize(%q) = %q, %v; want ErrInvalidURL", in, got, err)
		}
	}
}

type mapStore map[string]string

func (m mapStore) Get(k string) (string, bool) { v, ok := m[k]; return v, ok }
func (m mapStore) Put(k, v string) error       { m[k] = v; return nil }

func TestService(t *testing.T) {
	svc := New(mapStore{})
	key, err := svc.Longen(" example.com/x ")
	if err != nil {
		t.Fatal(err)
	}
	// Stored synchronously: resolvable immediately.
	if u, ok := svc.Resolve(key); !ok || u != "http://example.com/x" {
		t.Fatalf("Resolve = %q, %v", u, ok)
	}
	if _, ok := svc.Resolve(Transform("nope")); ok {
		t.Error("resolved unknown key")
	}
}
