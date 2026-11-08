// Package readview selects, redacts and renders stored history for agents.
// It reads through the service-shaped Reader and never opens files or agents.
package readview

import (
	"context"

	"asx/internal/model"
	"asx/internal/store"
)

const DefaultItemBytes = 4096
const DefaultSessionBytes = 32768
const TurnCost = 64

type Reader interface {
	Get(context.Context, model.SessionKey) (store.SessionDetail, error)
	Items(context.Context, store.ItemQuery) (store.ItemPage, error)
}

// Options uses Turn=-1 for all turns. Full requires a selected turn.
type Options struct {
	Turn                               int
	Full, AllReplies, Tools, Raw, JSON bool
	ItemBytes, SessionBytes            int
}

type Header struct {
	Agent        string  `json:"agent"`
	SessionID    string  `json:"session_id"`
	Title        *string `json:"title"`
	RepoID       *string `json:"repo_id"`
	Branch       *string `json:"branch"`
	Cwd          *string `json:"cwd"`
	LastActiveAt *string `json:"last_active_at"`
	TurnCount    int     `json:"turn_count"`
}
type Item struct {
	Seq           int     `json:"seq"`
	Kind          string  `json:"kind"`
	Text          *string `json:"text"`
	Bytes         int64   `json:"bytes"`
	OriginalBytes int     `json:"original_bytes"`
	Truncated     bool    `json:"truncated"`
	ReadCommand   *string `json:"read_command"`
}
type Turn struct {
	Seq     int     `json:"seq"`
	End     *string `json:"end"`
	Model   *string `json:"model"`
	NoReply bool    `json:"no_reply"`
	Items   []Item  `json:"items"`
}
type Omission struct {
	First       int     `json:"first"`
	Last        int     `json:"last"`
	Count       int     `json:"count"`
	ReadCommand *string `json:"read_command"`
}
type turnView struct {
	Turn
	cost   int
	counts map[string]int
}
type selection struct {
	detail  store.SessionDetail
	turns   []turnView
	omitted *Omission
	changed bool
}
