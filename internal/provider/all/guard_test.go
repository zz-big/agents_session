package all

import (
	"context"
	"strings"
	"testing"

	"asx/internal/model"
	"asx/internal/provider"
	"asx/internal/provider/linefile"
)

type exploding struct{ provider.Provider }

func (exploding) Info() provider.Info { return provider.Info{Agent: "boom"} }
func (exploding) Detect(context.Context) (provider.Detection, error) {
	panic("detect")
}
func (exploding) Inventory(context.Context) (provider.Inventory, error) { panic("inventory") }
func (exploding) Stat(context.Context, model.SourceRef) (provider.Unit, error) {
	panic("stat")
}
func (exploding) Identify(context.Context, model.SourceRef) (provider.SourceProject, error) {
	panic("identify")
}
func (exploding) Parse(context.Context, model.SourceRef, model.Cursor, provider.Limits) (provider.ParseResult, error) {
	panic("parse")
}

func TestGuardTurnsProviderPanicsIntoErrorsNamingAgentAndMethod(t *testing.T) {
	p := guard(exploding{})
	ctx := context.Background()
	ref := model.SourceRef{Agent: "boom", Path: "/Users/me/.boom/a.log"}
	calls := map[string]func() error{
		"Detect":    func() error { _, err := p.Detect(ctx); return err },
		"Inventory": func() error { _, err := p.Inventory(ctx); return err },
		"Stat":      func() error { _, err := p.Stat(ctx, ref); return err },
		"Identify":  func() error { _, err := p.Identify(ctx, ref); return err },
		"Parse":     func() error { _, err := p.Parse(ctx, ref, nil, provider.Limits{}); return err },
	}
	for method, call := range calls {
		err := call()
		if err == nil || !strings.Contains(err.Error(), "boom: "+method+" panicked") {
			t.Errorf("%s: error %v", method, err)
		}
	}
}

func TestRegisteredProvidersAreGuarded(t *testing.T) {
	for _, p := range Providers(Deps{Home: "/Users/me"}) {
		switch p.(type) {
		case guarded, guardedCatalog:
		default:
			t.Errorf("%s is not guarded", p.Info().Agent)
		}
	}
}

func TestGuardKeepsTheRecordCatalogOfTheProviderItWraps(t *testing.T) {
	for _, p := range registered(Deps{Home: "/Users/me"}) {
		_, inner := p.(linefile.Cataloged)
		_, outer := guard(p).(linefile.Cataloged)
		if inner != outer {
			t.Errorf("%s: catalog before guard %v, after %v", p.Info().Agent, inner, outer)
		}
	}
	if _, ok := guard(exploding{}).(linefile.Cataloged); ok {
		t.Error("guard added a catalog to a provider without one")
	}
}
