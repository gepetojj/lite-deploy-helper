package queue

import (
	"context"
	"log/slog"
	"sync"
	"time"
)

type DeployExecutor interface {
	Deploy(ctx context.Context, req Request) error
}

type Request struct {
	ProjectName string
	Commit      string
	Source      string
	EnqueuedAt  time.Time
}

func (r Request) Key() string {
	return r.ProjectName + "@" + r.Commit
}

type Manager struct {
	log      *slog.Logger
	executor DeployExecutor

	requests chan Request
	stop     chan struct{}
	done     chan struct{}

	mu      sync.Mutex
	pending map[string]struct{}
}

func NewManager(executor DeployExecutor, logger *slog.Logger) *Manager {
	m := &Manager{
		log:      logger.With("component", "queue"),
		executor: executor,
		requests: make(chan Request, 256),
		stop:     make(chan struct{}),
		done:     make(chan struct{}),
		pending:  make(map[string]struct{}),
	}
	go m.loop()
	return m
}

func (m *Manager) Enqueue(req Request) bool {
	if req.EnqueuedAt.IsZero() {
		req.EnqueuedAt = time.Now()
	}
	key := req.Key()

	m.mu.Lock()
	if _, exists := m.pending[key]; exists {
		m.mu.Unlock()
		return false
	}
	m.pending[key] = struct{}{}
	m.mu.Unlock()

	select {
	case m.requests <- req:
		m.log.Info("request queued", "project", req.ProjectName, "commit", req.Commit, "source", req.Source)
		return true
	case <-m.stop:
		m.removePending(key)
		return false
	}
}

func (m *Manager) Stop() {
	select {
	case <-m.stop:
		return
	default:
		close(m.stop)
		<-m.done
	}
}

func (m *Manager) loop() {
	defer close(m.done)

	for {
		select {
		case <-m.stop:
			return
		case req := <-m.requests:
			key := req.Key()
			ctx := context.Background()
			err := m.executor.Deploy(ctx, req)
			if err != nil {
				m.log.Error("deploy failed", "project", req.ProjectName, "commit", req.Commit, "error", err)
			} else {
				m.log.Info("deploy finished", "project", req.ProjectName, "commit", req.Commit)
			}
			m.removePending(key)
		}
	}
}

func (m *Manager) removePending(key string) {
	m.mu.Lock()
	delete(m.pending, key)
	m.mu.Unlock()
}
