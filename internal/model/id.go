package model

import (
	"crypto/sha256"
	"strings"
)

const crockford = "0123456789abcdefghjkmnpqrstvwxyz"

var prefixes = map[Kind]string{
	Decision:   "dec_",
	Convention: "cnv_",
	Ownership:  "own_",
	Dependency: "dep_",
	Incident:   "inc_",
}

// NewID returns the stable ID of a fact of kind k identified by key. It is
// the kind prefix plus 10 Crockford base32 characters of SHA-256 over the
// kind and the NUL-joined key, so it never depends on file position.
func NewID(k Kind, key ...string) string {
	return prefixes[k] + hash10(string(k), key)
}

// ComponentID returns the stable ID of a component: key is its root path,
// or "name:" + its name when it has no root.
func ComponentID(key string) string {
	return "cmp_" + hash10("component", []string{key})
}

func hash10(kind string, key []string) string {
	h := sha256.Sum256([]byte(kind + "\x00" + strings.Join(key, "\x00")))
	// 10 characters × 5 bits = 50 bits, read from the first 7 bytes.
	var v uint64
	for _, b := range h[:7] {
		v = v<<8 | uint64(b)
	}
	v >>= 6 // 56 - 50
	out := make([]byte, 10)
	for i := 9; i >= 0; i-- {
		out[i] = crockford[v&31]
		v >>= 5
	}
	return string(out)
}
