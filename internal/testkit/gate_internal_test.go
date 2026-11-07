package testkit

import (
	"context"
	"testing"
	"time"
)

// fatalTB records failures without stopping the real test.
type fatalTB struct {
	testing.TB
	failed bool
}

type stop struct{}

func (f *fatalTB) Helper()               {}
func (f *fatalTB) Fatal(...any)          { f.failed = true; panic(stop{}) }
func (f *fatalTB) Fatalf(string, ...any) { f.failed = true; panic(stop{}) }
func (f *fatalTB) Errorf(string, ...any) { f.failed = true }
func run(f *fatalTB, fn func()) {
	defer func() {
		if r := recover(); r != nil && r != (stop{}) {
			panic(r)
		}
	}()
	fn()
}

func TestRecvFailsOnClosedChannel(t *testing.T) {
	ch := make(chan error)
	close(ch)
	f := &fatalTB{TB: t}
	run(f, func() { Recv(f, ch, time.Second) })
	if !f.failed {
		t.Fatal("Recv accepted a closed channel as a value")
	}
}

func TestClosedFailsWhenChannelStaysOpen(t *testing.T) {
	f := &fatalTB{TB: t}
	run(f, func() { Closed(f, make(chan struct{}), 10*time.Millisecond) })
	if !f.failed {
		t.Fatal("Closed passed on an open channel")
	}
	done := make(chan struct{})
	close(done)
	Closed(t, done, time.Second)
}

// A parked caller must stay releasable even when nobody reads Arrived.
func TestWaitReturnsWhenArrivalCannotBeDelivered(t *testing.T) {
	for _, release := range []string{"cancel", "open"} {
		t.Run(release, func(t *testing.T) {
			g := NewGate()
			g.arrived = make(chan struct{}) // unbuffered and never read: delivery blocks
			g.Close()
			ctx, cancel := context.WithCancel(context.Background())
			t.Cleanup(cancel)
			done := make(chan error, 1)
			go func() { done <- g.Wait(ctx) }()
			time.Sleep(10 * time.Millisecond) // let Wait reach the delivery attempt
			if release == "cancel" {
				cancel()
			} else {
				g.Open()
			}
			err := Recv(t, done, 2*time.Second)
			if release == "open" && err != nil {
				t.Fatalf("Wait after Open = %v", err)
			}
		})
	}
}
