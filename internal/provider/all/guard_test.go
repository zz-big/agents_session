package all

import (
	"context"
	"strings"
	"testing"

	"asx/internal/model"
	"asx/internal/provider"
)

type exploding struct{ provider.Provider }

func (exploding) Info() provider.Info { return provider.Info{Agent: "boom"} }
func (exploding) Detect(context.Context) (provider.Detection, error) {
	panic("detect")
}
func (exploding) WatchRoots(context.Context) ([]string, error) { panic("roots") }
func (exploding) Discover(context.Context) ([]model.SourceRef, error) {
	panic("discover")
}
func (exploding) Fingerprint(context.Context, model.SourceRef) (model.Fingerprint, error) {
	panic("fingerprint")
}
func (exploding) DescribeProject(context.Context, model.SourceRef) (provider.SourceProject, error) {
	panic("describe")
}
func (exploding) Parse(context.Context, model.SourceRef, model.Cursor, provider.Limits) (provider.ParseResult, error) {
	panic("parse")
}

func TestGuardTurnsProviderPanicsIntoErrorsNamingAgentAndMethod(t *testing.T) {
	p := guard(exploding{})
	ctx := context.Background()
	ref := model.SourceRef{Agent: "boom", Path: "/Users/me/.boom/a.log"}
	calls := map[string]func() error{
		"Detect":          func() error { _, err := p.Detect(ctx); return err },
		"WatchRoots":      func() error { _, err := p.WatchRoots(ctx); return err },
		"Discover":        func() error { _, err := p.Discover(ctx); return err },
		"Fingerprint":     func() error { _, err := p.Fingerprint(ctx, ref); return err },
		"DescribeProject": func() error { _, err := p.DescribeProject(ctx, ref); return err },
		"Parse":           func() error { _, err := p.Parse(ctx, ref, nil, provider.Limits{}); return err },
	}
	for method, call := range calls {
		err := call()
		if err == nil || !strings.Contains(err.Error(), "boom: "+method+" panicked") {
			t.Errorf("%s: error %v", method, err)
		}
	}
}

func TestRegisteredProvidersAreGuarded(t *testing.T) {
	for _, p := range Providers("/Users/me") {
		if _, ok := p.(guarded); !ok {
			t.Errorf("%s is not guarded", p.Info().Agent)
		}
	}
}
