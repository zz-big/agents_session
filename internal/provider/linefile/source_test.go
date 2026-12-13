package linefile_test

import (
	"context"
	"io"
	"testing"

	"asx/internal/model"
	"asx/internal/provider"
	"asx/internal/provider/linefile"
)

func TestBoundSourcePicksTheDecoderForEachPath(t *testing.T) {
	var picked []string
	plain := func(r io.Reader) (io.Reader, func(), error) { return r, func() {}, nil }
	src := linefile.Bind(counter{}, linefile.Options{
		Decoder:    func(io.Reader) (io.Reader, func(), error) { t.Fatal("fixed decoder used despite DecoderFor"); return nil, nil, nil },
		DecoderFor: func(path string) linefile.Decoder { picked = append(picked, path); return plain },
	})
	ref := model.SourceRef{Agent: "fake", Path: file(t, "cwd=/work/a\n")}
	res, err := src.Parse(context.Background(), ref, nil, provider.Limits{})
	if err != nil || len(res.Next) == 0 {
		t.Fatalf("parse %+v %v", res, err)
	}
	got, err := src.Identify(context.Background(), ref)
	if err != nil || got.Cwd != "/work/a" {
		t.Fatalf("identify %+v %v", got, err)
	}
	if len(picked) != 2 || picked[0] != ref.Path {
		t.Errorf("decoder chosen for %v", picked)
	}
}

func TestBoundSourceHasACatalogOnlyWhenGivenOne(t *testing.T) {
	if _, _, ok := linefile.Bind(counter{}, linefile.Options{}).Catalog("x"); ok {
		t.Error("catalog without one")
	}
	c := linefile.Catalog{Roles: map[string]linefile.Role{"a": linefile.Handled}}
	got, _, ok := linefile.Bind(counter{}, linefile.Options{Catalog: &c}).Catalog("x")
	if !ok || got.Roles["a"] != linefile.Handled {
		t.Errorf("catalog %+v %v", got, ok)
	}
}
