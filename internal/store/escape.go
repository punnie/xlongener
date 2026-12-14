package store

import (
	"errors"
	"strings"
)

// Escape encodes s so that it contains no ',' characters:
//
//	'!' -> "#!"
//	',' -> "!!"
//
// This is the format used by earlier versions of xlongener, kept so old data
// files load unchanged. Newlines are not escaped; Store.Put rejects them.
func Escape(s string) string {
	s = strings.ReplaceAll(s, "!", "#!")
	s = strings.ReplaceAll(s, ",", "!!")
	return s
}

var errBadEscape = errors.New("store: malformed escape sequence")

// Unescape reverses Escape.
//
// Encoded text consists of the tokens "#!" ('!'), "!!" (',') and any other
// single byte. A '!' only ever appears inside one of the two-byte tokens, so
// every maximal run of '!' is decoded as pairs, with a preceding '#' taking
// the first '!' when the run has odd length. (Earlier versions decoded with
// two blind ReplaceAll calls, which corrupted inputs such as "#," or "!,".)
func Unescape(s string) (string, error) {
	if !strings.Contains(s, "!") {
		return s, nil
	}

	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); {
		c := s[i]
		hash := c == '#' && i+1 < len(s) && s[i+1] == '!'
		if c != '!' && !hash {
			b.WriteByte(c)
			i++
			continue
		}

		j := i
		if hash {
			j++
		}
		n := 0
		for j+n < len(s) && s[j+n] == '!' {
			n++
		}
		next := j + n

		switch {
		case n%2 == 1 && hash:
			b.WriteByte('!')
			n--
		case n%2 == 1:
			return "", errBadEscape
		case hash:
			b.WriteByte('#')
		}
		for k := 0; k < n/2; k++ {
			b.WriteByte(',')
		}
		i = next
	}
	return b.String(), nil
}
