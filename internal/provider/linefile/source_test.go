package linefile_test

import (
	"context"
	"io"
	"testing"

	"asx/internal/model"
	"asx/internal/provider"
	"asx/internal/provider/linefile"
)

func TestSourceReadsParseAndIdentifyThroughItsDecoder(t *testing.T) {
	calls := 0
	plain := func(r io.Reader) (io.Reader, func(), error) { calls++; return r, func() {}, nil }
	src := linefile.NewSource(counter{}, linefile.Options{Decoder: plain})
	ref := model.SourceRef{Agent: "fake", Path: file(t, "cwd=/work/a\n")}
	res, err := src.Parse(context.Background(), ref, nil, provider.Limits{})
	if err != nil || len(res.Next) == 0 {
		t.Fatalf("parse %+v %v", res, err)
	}
	got, err := src.Identify(context.Background(), ref)
	if err != nil || got.Cwd != "/work/a" {
		t.Fatalf("identify %+v %v", got, err)
	}
	if calls != 2 {
		t.Errorf("decoder used %d times", calls)
	}
}

func TestSourceHasACatalogOnlyWhenGivenOne(t *testing.T) {
	if _, _, ok := linefile.NewSource(counter{}, linefile.Options{}).Catalog(); ok {
		t.Error("catalog without one")
	}
	c := linefile.Catalog{Kind: func([]byte) (string, bool) { return "a", true }, Roles: map[string]linefile.Role{"a": linefile.Handled}}
	got, _, ok := linefile.NewSource(counter{}, linefile.Options{Catalog: c}).Catalog()
	if !ok || got.Roles["a"] != linefile.Handled {
		t.Errorf("catalog %+v %v", got, ok)
	}
}
