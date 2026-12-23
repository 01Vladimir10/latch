// Package words writes a 256-bit key as 24 English words and back, using the
// BIP-39 encoding: 256 bits plus an 8-bit checksum, 11 bits per word. The
// words are the key itself; there is no password stretching as in wallets.
package words

import (
	"crypto/sha256"
	_ "embed"
	"errors"
	"fmt"
	"sort"
	"strings"
)

const (
	KeyLen = 32
	Count  = 24
)

// english.txt is the BIP-39 list. It is sorted, and the first four letters of
// every word are unique.
//
//go:embed english.txt
var english string

var list = strings.Fields(english)

// ErrChecksum means that all words exist but do not belong together.
var ErrChecksum = errors.New("these words don't fit together. Check for a wrong word or two words in the wrong order")

// Encode returns the words for a 32-byte key.
func Encode(key []byte) ([]string, error) {
	if len(key) != KeyLen {
		return nil, errors.New("a recovery code holds exactly 32 bytes")
	}
	sum := sha256.Sum256(key)
	bits := append(append(make([]byte, 0, KeyLen+1), key...), sum[0])
	defer clear(bits)
	out := make([]string, Count)
	for i := range out {
		n := 0
		for b := i * 11; b < (i+1)*11; b++ {
			n = n<<1 | int(bits[b/8]>>(7-b%8)&1)
		}
		out[i] = list[n]
	}
	return out, nil
}

// Decode accepts what people type: any case, any spacing, numbering such as
// "1." and words shortened to their first four letters.
func Decode(text string) ([]byte, error) {
	given := strings.FieldsFunc(strings.ToLower(text), func(r rune) bool { return r < 'a' || r > 'z' })
	if len(given) != Count {
		return nil, fmt.Errorf("the recovery code has %d words, but this has %d", Count, len(given))
	}
	bits := make([]byte, KeyLen+1)
	defer clear(bits)
	for i, w := range given {
		n := index(w)
		if n < 0 {
			return nil, fmt.Errorf("word %d, “%s”, is not in the word list", i+1, w)
		}
		for b := range 11 {
			if n>>(10-b)&1 == 1 {
				at := i*11 + b
				bits[at/8] |= 1 << (7 - at%8)
			}
		}
	}
	if sum := sha256.Sum256(bits[:KeyLen]); sum[0] != bits[KeyLen] {
		return nil, ErrChecksum
	}
	return append([]byte(nil), bits[:KeyLen]...), nil
}

func index(w string) int {
	i := sort.SearchStrings(list, w)
	if i < len(list) && (list[i] == w || len(w) >= 4 && strings.HasPrefix(list[i], w)) {
		return i
	}
	return -1
}
