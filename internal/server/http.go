package server

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/gepetojj/lite-deploy-helper/internal/config"
	"github.com/gepetojj/lite-deploy-helper/internal/queue"
)

type Queue interface {
	Enqueue(req queue.Request) bool
}

type HTTPServer struct {
	cfg   *config.Config
	queue Queue
	log   *slog.Logger
}

type githubPushEvent struct {
	Ref        string `json:"ref"`
	After      string `json:"after"`
	Repository struct {
		FullName string `json:"full_name"`
	} `json:"repository"`
}

func NewHTTPServer(cfg *config.Config, q Queue, logger *slog.Logger) *http.Server {
	handler := &HTTPServer{
		cfg:   cfg,
		queue: q,
		log:   logger.With("component", "http"),
	}

	mux := http.NewServeMux()
	mux.HandleFunc(cfg.WebhookPath, handler.handleGitHubWebhook)
	mux.HandleFunc("/api/deploy/", handler.handleAdminDeploy)
	mux.HandleFunc("/healthz", handler.handleHealth)

	return &http.Server{
		Addr:              cfg.ListenAddress,
		Handler:           withRequestLogging(handler.log, mux),
		ReadHeaderTimeout: 10 * time.Second,
	}
}

func (h *HTTPServer) handleHealth(w http.ResponseWriter, _ *http.Request) {
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte("ok"))
}

func (h *HTTPServer) handleAdminDeploy(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	token := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	if token == "" || token != h.cfg.AdminToken {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}

	projectName := strings.TrimPrefix(r.URL.Path, "/api/deploy/")
	projectName = strings.TrimSpace(projectName)
	if projectName == "" {
		http.Error(w, "project name missing", http.StatusBadRequest)
		return
	}
	project, ok := h.cfg.ProjectByName(projectName)
	if !ok {
		http.Error(w, "project not found", http.StatusNotFound)
		return
	}

	commit := strings.TrimSpace(r.URL.Query().Get("commit"))
	queued := h.queue.Enqueue(queue.Request{
		ProjectName: project.Name,
		Commit:      commit,
		Source:      "manual",
		EnqueuedAt:  time.Now(),
	})
	if !queued {
		w.WriteHeader(http.StatusAccepted)
		_, _ = w.Write([]byte("already queued"))
		return
	}

	w.WriteHeader(http.StatusAccepted)
	_, _ = w.Write([]byte("queued"))
}

func (h *HTTPServer) handleGitHubWebhook(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if r.Header.Get("X-GitHub-Event") != "push" {
		w.WriteHeader(http.StatusNoContent)
		return
	}

	rawBody, err := io.ReadAll(io.LimitReader(r.Body, 2*1024*1024))
	if err != nil {
		http.Error(w, "invalid body", http.StatusBadRequest)
		return
	}

	payload := rawBody
	if ct := r.Header.Get("Content-Type"); strings.HasPrefix(ct, "application/x-www-form-urlencoded") {
		values, err := url.ParseQuery(string(rawBody))
		if err != nil {
			http.Error(w, "invalid form body", http.StatusBadRequest)
			return
		}
		payload = []byte(values.Get("payload"))
		if len(payload) == 0 {
			http.Error(w, "missing payload", http.StatusBadRequest)
			return
		}
	}

	var event githubPushEvent
	if err := json.Unmarshal(payload, &event); err != nil {
		http.Error(w, "invalid json", http.StatusBadRequest)
		return
	}

	project, ok := h.cfg.ProjectByGitHubRepo(event.Repository.FullName)
	if !ok {
		http.Error(w, "repository not configured", http.StatusNotFound)
		return
	}
	if !validateGitHubSignature(project.WebhookSecret, r.Header.Get("X-Hub-Signature-256"), rawBody) {
		http.Error(w, "signature mismatch", http.StatusUnauthorized)
		return
	}

	branch := strings.TrimPrefix(event.Ref, "refs/heads/")
	if branch != project.Branch {
		h.log.Info("ignoring webhook from non-tracked branch",
			"project", project.Name,
			"branch", branch,
			"expected", project.Branch,
		)
		w.WriteHeader(http.StatusNoContent)
		return
	}

	req := queue.Request{
		ProjectName: project.Name,
		Commit:      event.After,
		Source:      "github-webhook",
		EnqueuedAt:  time.Now(),
	}

	// Respond immediately so GitHub receives 202 within its timeout.
	// Enqueue runs in background to avoid blocking on channel/full queue.
	w.WriteHeader(http.StatusAccepted)
	_, _ = w.Write([]byte("queued"))
	if flusher, ok := w.(http.Flusher); ok {
		flusher.Flush()
	}

	go h.queue.Enqueue(req)
}

func validateGitHubSignature(secret, signature string, payload []byte) bool {
	if secret == "" {
		return false
	}
	if !strings.HasPrefix(signature, "sha256=") {
		return false
	}
	provided, err := hex.DecodeString(strings.TrimPrefix(signature, "sha256="))
	if err != nil {
		return false
	}
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write(payload)
	expected := mac.Sum(nil)
	return hmac.Equal(expected, provided)
}

func withRequestLogging(logger *slog.Logger, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		next.ServeHTTP(w, r)
		logger.Info("http request",
			"method", r.Method,
			"path", r.URL.Path,
			"remote", r.RemoteAddr,
			"duration", time.Since(start).String(),
		)
	})
}
