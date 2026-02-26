package queue

import (
	"context"
	"log/slog"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestRequest_Key(t *testing.T) {
	tests := []struct {
		req  Request
		want string
	}{
		{Request{ProjectName: "a", Commit: "abc"}, "a@abc"},
		{Request{ProjectName: "proj", Commit: "1234567890"}, "proj@1234567890"},
		{Request{ProjectName: "x", Commit: ""}, "x@"},
	}
	for _, tt := range tests {
		got := tt.req.Key()
		if got != tt.want {
			t.Errorf("Key() = %q, want %q", got, tt.want)
		}
	}
}

func TestManager_Enqueue_ProcessesOneAtATime(t *testing.T) {
	var execCount atomic.Int32
	executor := &mockExecutor{
		fn: func(ctx context.Context, req Request) error {
			execCount.Add(1)
			time.Sleep(50 * time.Millisecond)
			return nil
		},
	}
	logger := slog.Default()
	m := NewManager(executor, logger)
	defer m.Stop()

	m.Enqueue(Request{ProjectName: "p", Commit: "1", Source: "test"})
	m.Enqueue(Request{ProjectName: "p", Commit: "2", Source: "test"})

	time.Sleep(30 * time.Millisecond)
	if n := execCount.Load(); n != 1 {
		t.Errorf("after 30ms expected 1 execution, got %d", n)
	}

	time.Sleep(80 * time.Millisecond)
	if n := execCount.Load(); n != 2 {
		t.Errorf("after 110ms expected 2 executions, got %d", n)
	}
}

func TestManager_Enqueue_Deduplication(t *testing.T) {
	var execCount atomic.Int32
	unblock := make(chan struct{})
	started := make(chan struct{})
	executor := &mockExecutor{
		fn: func(ctx context.Context, req Request) error {
			execCount.Add(1)
			close(started)
			<-unblock
			return nil
		},
	}
	logger := slog.Default()
	m := NewManager(executor, logger)
	defer m.Stop()

	req := Request{ProjectName: "p", Commit: "abc", Source: "test"}
	ok1 := m.Enqueue(req)
	<-started

	ok2 := m.Enqueue(req)

	if !ok1 {
		t.Error("first Enqueue should succeed")
	}
	if ok2 {
		t.Error("second Enqueue (same project@commit) should be deduplicated")
	}

	close(unblock)
	time.Sleep(100 * time.Millisecond)
	if n := execCount.Load(); n != 1 {
		t.Errorf("expected 1 execution (dedup), got %d", n)
	}
}

func TestManager_Enqueue_DifferentCommitsSameProject(t *testing.T) {
	var execCount atomic.Int32
	executor := &mockExecutor{
		fn: func(ctx context.Context, req Request) error {
			execCount.Add(1)
			return nil
		},
	}
	logger := slog.Default()
	m := NewManager(executor, logger)
	defer m.Stop()

	m.Enqueue(Request{ProjectName: "p", Commit: "1", Source: "test"})
	m.Enqueue(Request{ProjectName: "p", Commit: "2", Source: "test"})

	time.Sleep(150 * time.Millisecond)
	if n := execCount.Load(); n != 2 {
		t.Errorf("expected 2 executions, got %d", n)
	}
}

func TestManager_Enqueue_SetsEnqueuedAtIfZero(t *testing.T) {
	var capturedReq Request
	executor := &mockExecutor{
		fn: func(ctx context.Context, req Request) error {
			capturedReq = req
			return nil
		},
	}
	logger := slog.Default()
	m := NewManager(executor, logger)
	defer m.Stop()

	before := time.Now()
	m.Enqueue(Request{ProjectName: "p", Commit: "1", Source: "test"})
	time.Sleep(100 * time.Millisecond)
	after := time.Now()

	if capturedReq.EnqueuedAt.IsZero() {
		t.Error("EnqueuedAt should be set")
	}
	if capturedReq.EnqueuedAt.Before(before) || capturedReq.EnqueuedAt.After(after) {
		t.Errorf("EnqueuedAt %v outside [%v, %v]", capturedReq.EnqueuedAt, before, after)
	}
}

func TestManager_Stop_WaitsForCurrentDeploy(t *testing.T) {
	started := make(chan struct{})
	finish := make(chan struct{})
	executor := &mockExecutor{
		fn: func(ctx context.Context, req Request) error {
			close(started)
			<-finish
			return nil
		},
	}
	logger := slog.Default()
	m := NewManager(executor, logger)

	m.Enqueue(Request{ProjectName: "p", Commit: "1", Source: "test"})
	<-started

	done := make(chan struct{})
	go func() {
		m.Stop()
		close(done)
	}()

	select {
	case <-done:
		t.Fatal("Stop() should block until deploy finishes")
	case <-time.After(100 * time.Millisecond):
	}
	close(finish)
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("Stop() did not return after deploy finished")
	}
}

func TestManager_Stop_CanBeCalledMultipleTimes(t *testing.T) {
	executor := &mockExecutor{fn: func(ctx context.Context, req Request) error { return nil }}
	logger := slog.Default()
	m := NewManager(executor, logger)

	m.Stop()
	m.Stop()
	m.Stop()
}

func TestManager_ConcurrentEnqueues(t *testing.T) {
	var execCount atomic.Int32
	executor := &mockExecutor{
		fn: func(ctx context.Context, req Request) error {
			execCount.Add(1)
			time.Sleep(10 * time.Millisecond)
			return nil
		},
	}
	logger := slog.Default()
	m := NewManager(executor, logger)
	defer m.Stop()

	var wg sync.WaitGroup
	enqueued := 0
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			if m.Enqueue(Request{ProjectName: "p", Commit: string(rune('a' + i)), Source: "test"}) {
				enqueued++
			}
		}(i)
	}
	wg.Wait()

	time.Sleep(500 * time.Millisecond)
	if n := execCount.Load(); n != int32(enqueued) {
		t.Errorf("executions %d != enqueued %d", n, enqueued)
	}
}

type mockExecutor struct {
	fn func(ctx context.Context, req Request) error
}

func (m *mockExecutor) Deploy(ctx context.Context, req Request) error {
	return m.fn(ctx, req)
}
