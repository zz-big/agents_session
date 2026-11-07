package testkit_test

import (
	"context"
	"testing"
	"time"

	"asx/internal/memstore"
	"asx/internal/model"
	"asx/internal/store"
	"asx/internal/testkit"
)

const wait = 5 * time.Second

// parkedApply starts Apply behind a closed gate; cleanup releases everything.
func parkedApply(t *testing.T, st *testkit.Store, ctx context.Context, s store.SourceState) <-chan error {
	t.Helper()
	st.Gate.Close()
	t.Cleanup(st.Gate.Open)
	done := make(chan error, 1)
	go func() { done <- st.Apply(ctx, s, model.Batch{}) }()
	st.Gate.AwaitArrival(t, wait)
	return done
}

func TestStoreFailsCommitWhenContextEndsWhileParked(t *testing.T) {
	st := testkit.NewStore(memstore.New())
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	ref := model.SourceRef{Agent: "a", Path: "/a"}
	done := parkedApply(t, st, ctx, store.SourceState{Ref: ref})
	cancel()
	if err := testkit.Recv(t, done, wait); err == nil {
		t.Fatal("Apply committed with a context cancelled while parked")
	}
	if _, ok, _ := st.SourceState(context.Background(), ref); ok {
		t.Fatal("state written despite cancelled context")
	}
}

func TestStoreCommitsAfterGateOpens(t *testing.T) {
	st := testkit.NewStore(memstore.New())
	ref := model.SourceRef{Agent: "a", Path: "/a"}
	done := parkedApply(t, st, context.Background(), store.SourceState{Ref: ref, Cursor: model.Cursor("c")})
	st.Gate.Open()
	if err := testkit.Recv(t, done, wait); err != nil {
		t.Fatal(err)
	}
	got, ok, _ := st.SourceState(context.Background(), ref)
	if !ok || string(got.Cursor) != "c" || st.Applies() != 1 {
		t.Fatalf("state=%+v ok=%v applies=%d", got, ok, st.Applies())
	}
}

func TestStoreParksAfterNCommits(t *testing.T) {
	st := testkit.NewStore(memstore.New())
	st.SetParkAfter(2)
	t.Cleanup(st.Gate.Open)
	apply := func(i int) error {
		ref := model.SourceRef{Agent: "a", Path: "/a"}
		return st.Apply(context.Background(), store.SourceState{Ref: ref, Cursor: model.Cursor{byte('0' + i)}}, model.Batch{})
	}
	for i := 1; i <= 2; i++ {
		if err := apply(i); err != nil {
			t.Fatal(err)
		}
	}
	done := make(chan error, 1)
	go func() { done <- apply(3) }()
	st.Gate.AwaitArrival(t, wait)
	got, _, _ := st.SourceState(context.Background(), model.SourceRef{Agent: "a", Path: "/a"})
	if st.Applies() != 2 || string(got.Cursor) != "2" {
		t.Fatalf("parked state: commits=%d cursor=%q, want 2 and \"2\"", st.Applies(), got.Cursor)
	}
	st.Gate.Open()
	if err := testkit.Recv(t, done, wait); err != nil || st.Applies() != 3 {
		t.Fatalf("after open: err=%v commits=%d", err, st.Applies())
	}
	if err := apply(4); err != nil || st.Applies() != 4 {
		t.Fatalf("park is one-shot, but a later Apply did not pass: err=%v commits=%d", err, st.Applies())
	}
}
