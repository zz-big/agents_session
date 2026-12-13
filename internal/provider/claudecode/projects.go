package claudecode

import (
	"context"
	"fmt"

	"asx/internal/model"
	"asx/internal/provider"
	"asx/internal/provider/linefile"
)

func (p *Provider) Identify(ctx context.Context, ref model.SourceRef) (provider.SourceProject, error) {
	if _, ok := (transcripts{p}).source(ref); !ok {
		return provider.SourceProject{}, fmt.Errorf("claudecode: %w: not a transcript", provider.ErrProjectUnknown)
	}
	project, err := linefile.Identify(ctx, ref, nil, transcripts{p})
	if err != nil {
		return provider.SourceProject{}, fmt.Errorf("claudecode: project metadata: %w", err)
	}
	return project, nil
}

func (transcripts) Identity(c *checkpoint) (model.Session, bool) {
	return c.Session, c.Session.Cwd != nil
}
