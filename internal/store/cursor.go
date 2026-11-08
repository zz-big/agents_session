package store

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
)

// PagedQuery is a query a cursor can be bound to.
type PagedQuery interface{ unpaged() any }

func (q SessionQuery) unpaged() any { q.Limit, q.Cursor = 0, ""; return q }
func (q SearchQuery) unpaged() any  { q.Limit, q.Cursor = 0, ""; return q }
func (q ItemQuery) unpaged() any    { q.Limit, q.Cursor = 0, ""; return q }

// EncodeCursor returns an opaque cursor holding pos, an implementation's
// position in its order, bound to q. Implementations share this format so
// that cursor validation behaves the same everywhere.
func EncodeCursor(q PagedQuery, pos any) string {
	b, err := json.Marshal(struct {
		Q string `json:"q"`
		P any    `json:"p"`
	}{queryID(q), pos})
	if err != nil {
		panic(fmt.Sprintf("store: encode cursor: %v", err)) // pos types are plain structs
	}
	return base64.RawURLEncoding.EncodeToString(b)
}

// DecodeCursor fills pos from a cursor issued by EncodeCursor for q.
func DecodeCursor(q PagedQuery, cursor string, pos any) error {
	raw, err := base64.RawURLEncoding.DecodeString(cursor)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrInvalidCursor, err)
	}
	var c struct {
		Q string          `json:"q"`
		P json.RawMessage `json:"p"`
	}
	if err = json.Unmarshal(raw, &c); err != nil {
		return fmt.Errorf("%w: %v", ErrInvalidCursor, err)
	}
	if c.Q != queryID(q) {
		return fmt.Errorf("%w: issued for another query", ErrInvalidCursor)
	}
	d := json.NewDecoder(strings.NewReader(string(c.P)))
	d.DisallowUnknownFields()
	if err = d.Decode(pos); err != nil {
		return fmt.Errorf("%w: %v", ErrInvalidCursor, err)
	}
	return nil
}

func queryID(q PagedQuery) string {
	b, err := json.Marshal(q.unpaged())
	if err != nil {
		panic(fmt.Sprintf("store: encode query: %v", err))
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:8])
}
