package deepseek

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"asx/internal/model"
	"asx/internal/provider"
	"asx/internal/provider/filesource"
	"asx/internal/provider/linefile"
)

const Agent model.Agent = "deepseek"

const (
	sessionSource filesource.Kind = "session"
	newerSource   filesource.Kind = "newer-session"
	sessionPrefix                 = "session-"
	logVersion                    = 4
)

var logName = regexp.MustCompile(`^session\.v([1-9][0-9]*)\.jsonl\.zstd$`)

var _ provider.Provider = (*Provider)(nil)

type Provider struct {
	filesource.Layout
	sessions string
	objects  string
}

func New(home string) *Provider {
	dataDir := filepath.Join(home, ".dsh")
	p := &Provider{sessions: filepath.Join(dataDir, "sessions"), objects: filepath.Join(dataDir, "attachments", "v1", "objects")}
	sessions := linefile.NewSource(transcripts{p}, linefile.Options{Decoder: appendedZstd, Catalog: Catalog})
	p.Layout = filesource.Layout{
		Agent:   Agent,
		DataDir: dataDir,
		Watch:   p.sessions,
		Roots:   []string{p.sessions},
		Descend: func(_, rel string) bool { return len(strings.Split(rel, string(filepath.Separator))) <= 2 },
		Match: func(_, rel string) (filesource.Kind, bool) {
			_, version, ok := sessionFrom(rel)
			if version > logVersion {
				return newerSource, ok
			}
			return sessionSource, ok && version == logVersion
		},
		Sources: map[filesource.Kind]filesource.Source{sessionSource: {Parser: sessions}, newerSource: {Parser: newerLog{sessions}}},
	}
	return p
}

func (*Provider) Info() provider.Info {
	return provider.Info{Agent: Agent, DisplayName: "DeepSeek Harness", ParserVersion: 1, Verified: strconv.Itoa(logVersion), Coverage: coverage, SkillDir: filepath.Join(".agents", "skills")}
}

type newerLog struct{ linefile.Source }

func (newerLog) Parse(_ context.Context, ref model.SourceRef, _ model.Cursor, _ provider.Limits) (provider.ParseResult, error) {
	return provider.ParseResult{}, fmt.Errorf("deepseek: %s is newer than log version %d: %w: %w", filepath.Base(ref.Path), logVersion, errors.ErrUnsupported, provider.ErrBroken)
}

func sessionFrom(rel string) (id string, version int, ok bool) {
	parts := strings.Split(rel, string(filepath.Separator))
	if len(parts) != 3 || parts[0] == "" || !strings.HasPrefix(parts[1], sessionPrefix) || len(parts[1]) == len(sessionPrefix) {
		return "", 0, false
	}
	name := logName.FindStringSubmatch(parts[2])
	if name == nil {
		return "", 0, false
	}
	version, err := strconv.Atoi(name[1])
	return parts[1], version, err == nil
}

func (p *Provider) sessionID(ref model.SourceRef) (string, bool) {
	_, rel, ok := p.Locate(ref)
	if !ok {
		return "", false
	}
	id, _, ok := sessionFrom(rel)
	return id, ok
}
