package server

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/gepetojj/lite-deploy-helper/internal/config"
	"github.com/gepetojj/lite-deploy-helper/internal/queue"
)

func mustConfig(t *testing.T) *config.Config {
	t.Helper()
	cfg := &config.Config{
		ListenAddress: ":0",
		WebhookPath:    "/webhook/github",
		AdminToken:     "secret-admin-token",
		Projects: []config.Project{
			{
				Name:             "proj-a",
				RootPath:         "/srv/ldh/proj-a",
				GitHubRepository: "org/proj-a",
				WebhookSecret:    "webhook-secret",
				Branch:          "main",
				Image:           "org/proj-a",
			},
		},
	}
	return cfg
}

type mockQueue struct {
	enqueued []queue.Request
}

func (m *mockQueue) Enqueue(req queue.Request) bool {
	m.enqueued = append(m.enqueued, req)
	return true
}

func (m *mockQueue) EnqueueReject(req queue.Request) bool {
	return false
}

func TestHandleHealth(t *testing.T) {
	cfg := mustConfig(t)
	q := &mockQueue{}
	srv := NewHTTPServer(cfg, q, slog.Default())

	req := httptest.NewRequest(http.MethodGet, "/healthz", nil)
	rec := httptest.NewRecorder()
	srv.Handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Errorf("status = %d, want 200", rec.Code)
	}
	if body := rec.Body.String(); body != "ok" {
		t.Errorf("body = %q, want ok", body)
	}
	if len(q.enqueued) != 0 {
		t.Error("health should not enqueue")
	}
}

func TestHandleAdminDeploy(t *testing.T) {
	cfg := mustConfig(t)
	q := &mockQueue{}
	srv := NewHTTPServer(cfg, q, slog.Default())

	tests := []struct {
		name       string
		method     string
		path       string
		token      string
		wantStatus int
		wantBody   string
		wantEnqueue bool
	}{
		{
			"success",
			http.MethodPost,
			"/api/deploy/proj-a",
			"secret-admin-token",
			http.StatusAccepted,
			"queued",
			true,
		},
		{
			"with commit",
			http.MethodPost,
			"/api/deploy/proj-a?commit=abc123",
			"secret-admin-token",
			http.StatusAccepted,
			"queued",
			true,
		},
		{
			"wrong method",
			http.MethodGet,
			"/api/deploy/proj-a",
			"secret-admin-token",
			http.StatusMethodNotAllowed,
			"",
			false,
		},
		{
			"no token",
			http.MethodPost,
			"/api/deploy/proj-a",
			"",
			http.StatusUnauthorized,
			"",
			false,
		},
		{
			"wrong token",
			http.MethodPost,
			"/api/deploy/proj-a",
			"wrong-token",
			http.StatusUnauthorized,
			"",
			false,
		},
		{
			"project not found",
			http.MethodPost,
			"/api/deploy/nonexistent",
			"secret-admin-token",
			http.StatusNotFound,
			"",
			false,
		},
		{
			"empty project name",
			http.MethodPost,
			"/api/deploy/",
			"secret-admin-token",
			http.StatusBadRequest,
			"",
			false,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			q.enqueued = nil
			req := httptest.NewRequest(tt.method, tt.path, nil)
			if tt.token != "" {
				req.Header.Set("Authorization", "Bearer "+tt.token)
			}
			rec := httptest.NewRecorder()
			srv.Handler.ServeHTTP(rec, req)

			if rec.Code != tt.wantStatus {
				t.Errorf("status = %d, want %d", rec.Code, tt.wantStatus)
			}
			if tt.wantBody != "" && !strings.Contains(rec.Body.String(), tt.wantBody) {
				t.Errorf("body = %q, want containing %q", rec.Body.String(), tt.wantBody)
			}
			if tt.wantEnqueue && len(q.enqueued) != 1 {
				t.Errorf("enqueued = %d, want 1", len(q.enqueued))
			}
			if !tt.wantEnqueue && len(q.enqueued) != 0 {
				t.Errorf("enqueued = %d, want 0", len(q.enqueued))
			}
		})
	}
}

func TestHandleAdminDeploy_CommitInQuery(t *testing.T) {
	cfg := mustConfig(t)
	q := &mockQueue{}
	srv := NewHTTPServer(cfg, q, slog.Default())

	req := httptest.NewRequest(http.MethodPost, "/api/deploy/proj-a?commit=abc123def", nil)
	req.Header.Set("Authorization", "Bearer secret-admin-token")
	rec := httptest.NewRecorder()
	srv.Handler.ServeHTTP(rec, req)

	if len(q.enqueued) != 1 {
		t.Fatalf("enqueued = %d, want 1", len(q.enqueued))
	}
	if q.enqueued[0].Commit != "abc123def" {
		t.Errorf("commit = %q, want abc123def", q.enqueued[0].Commit)
	}
	if q.enqueued[0].Source != "manual" {
		t.Errorf("source = %q, want manual", q.enqueued[0].Source)
	}
}

func computeGitHubSignature(secret string, payload []byte) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(payload)
	return "sha256=" + hex.EncodeToString(mac.Sum(nil))
}

func TestHandleGitHubWebhook(t *testing.T) {
	cfg := mustConfig(t)
	q := &mockQueue{}
	srv := NewHTTPServer(cfg, q, slog.Default())

	payload := []byte(`{"ref":"refs/heads/main","after":"abc123","repository":{"full_name":"org/proj-a"}}`)
	sig := computeGitHubSignature("webhook-secret", payload)

	formBody := []byte("payload=" + url.QueryEscape(string(payload)))
	formSig := computeGitHubSignature("webhook-secret", formBody)

	tests := []struct {
		name         string
		method       string
		body         []byte
		contentType  string
		event        string
		signature    string
		wantStatus   int
		wantEnqueue  bool
	}{
		{
			"success",
			http.MethodPost,
			payload,
			"",
			"push",
			sig,
			http.StatusAccepted,
			true,
		},
		{
			"wrong method",
			http.MethodGet,
			payload,
			"",
			"push",
			sig,
			http.StatusMethodNotAllowed,
			false,
		},
		{
			"non-push event",
			http.MethodPost,
			payload,
			"",
			"ping",
			sig,
			http.StatusNoContent,
			false,
		},
		{
			"invalid json",
			http.MethodPost,
			[]byte("not json"),
			"",
			"push",
			sig,
			http.StatusBadRequest,
			false,
		},
		{
			"unknown repo",
			http.MethodPost,
			[]byte(`{"ref":"refs/heads/main","after":"abc","repository":{"full_name":"org/unknown"}}`),
			"",
			"push",
			computeGitHubSignature("webhook-secret", []byte(`{"ref":"refs/heads/main","after":"abc","repository":{"full_name":"org/unknown"}}`)),
			http.StatusNotFound,
			false,
		},
		{
			"signature mismatch",
			http.MethodPost,
			payload,
			"",
			"push",
			"sha256=invalid",
			http.StatusUnauthorized,
			false,
		},
		{
			"wrong branch",
			http.MethodPost,
			[]byte(`{"ref":"refs/heads/develop","after":"abc","repository":{"full_name":"org/proj-a"}}`),
			"",
			"push",
			computeGitHubSignature("webhook-secret", []byte(`{"ref":"refs/heads/develop","after":"abc","repository":{"full_name":"org/proj-a"}}`)),
			http.StatusNoContent,
			false,
		},
		{
			"success form-urlencoded",
			http.MethodPost,
			formBody,
			"application/x-www-form-urlencoded",
			"push",
			formSig,
			http.StatusAccepted,
			true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			q.enqueued = nil
			req := httptest.NewRequest(tt.method, "/webhook/github", strings.NewReader(string(tt.body)))
			if tt.contentType != "" {
				req.Header.Set("Content-Type", tt.contentType)
			}
			req.Header.Set("X-GitHub-Event", tt.event)
			req.Header.Set("X-Hub-Signature-256", tt.signature)
			rec := httptest.NewRecorder()
			srv.Handler.ServeHTTP(rec, req)

			if rec.Code != tt.wantStatus {
				t.Errorf("status = %d, want %d", rec.Code, tt.wantStatus)
			}
			if tt.wantEnqueue {
				// Enqueue runs in goroutine; allow it to complete
				time.Sleep(50 * time.Millisecond)
				if len(q.enqueued) != 1 {
					t.Errorf("enqueued = %d, want 1", len(q.enqueued))
				}
			} else if len(q.enqueued) != 0 {
				t.Errorf("enqueued = %d, want 0", len(q.enqueued))
			}
		})
	}
}

func TestHandleGitHubWebhook_EnqueuedPayload(t *testing.T) {
	cfg := mustConfig(t)
	q := &mockQueue{}
	srv := NewHTTPServer(cfg, q, slog.Default())

	payload := []byte(`{"ref":"refs/heads/main","after":"deadbeef123","repository":{"full_name":"org/proj-a"}}`)
	sig := computeGitHubSignature("webhook-secret", payload)

	req := httptest.NewRequest(http.MethodPost, "/webhook/github", strings.NewReader(string(payload)))
	req.Header.Set("X-GitHub-Event", "push")
	req.Header.Set("X-Hub-Signature-256", sig)
	rec := httptest.NewRecorder()
	srv.Handler.ServeHTTP(rec, req)

	// Enqueue runs in goroutine; allow it to complete
	time.Sleep(50 * time.Millisecond)
	if len(q.enqueued) != 1 {
		t.Fatalf("enqueued = %d, want 1", len(q.enqueued))
	}
	if q.enqueued[0].ProjectName != "proj-a" {
		t.Errorf("project = %q, want proj-a", q.enqueued[0].ProjectName)
	}
	if q.enqueued[0].Commit != "deadbeef123" {
		t.Errorf("commit = %q, want deadbeef123", q.enqueued[0].Commit)
	}
	if q.enqueued[0].Source != "github-webhook" {
		t.Errorf("source = %q, want github-webhook", q.enqueued[0].Source)
	}
}

func TestValidateGitHubSignature_EdgeCases(t *testing.T) {
	tests := []struct {
		secret    string
		signature string
		payload   []byte
		want      bool
	}{
		{"", "sha256=abc", []byte("x"), false},
		{"secret", "", []byte("x"), false},
		{"secret", "sha256=", []byte("x"), false},
		{"secret", "sha256=invalidhex", []byte("x"), false},
		{"secret", "sha1=abc", []byte("x"), false},
	}
	for _, tt := range tests {
		got := validateGitHubSignature(tt.secret, tt.signature, tt.payload)
		if got != tt.want {
			t.Errorf("validateGitHubSignature(%q, %q, %q) = %v, want %v", tt.secret, tt.signature, tt.payload, got, tt.want)
		}
	}
}

func TestValidateGitHubSignature_Valid(t *testing.T) {
	payload := []byte("hello")
	secret := "my-secret"
	sig := computeGitHubSignature(secret, payload)
	if !validateGitHubSignature(secret, sig, payload) {
		t.Error("expected valid signature")
	}
	if validateGitHubSignature(secret+"x", sig, payload) {
		t.Error("expected invalid with wrong secret")
	}
	if validateGitHubSignature(secret, sig, []byte("hello!")) {
		t.Error("expected invalid with wrong payload")
	}
}

func TestNewHTTPServer_CustomWebhookPath(t *testing.T) {
	cfg := mustConfig(t)
	cfg.WebhookPath = "/custom/hook"
	q := &mockQueue{}
	srv := NewHTTPServer(cfg, q, slog.Default())

	payload := []byte(`{"ref":"refs/heads/main","after":"abc","repository":{"full_name":"org/proj-a"}}`)
	sig := computeGitHubSignature("webhook-secret", payload)

	req := httptest.NewRequest(http.MethodPost, "/custom/hook", strings.NewReader(string(payload)))
	req.Header.Set("X-GitHub-Event", "push")
	req.Header.Set("X-Hub-Signature-256", sig)
	rec := httptest.NewRecorder()
	srv.Handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusAccepted {
		t.Errorf("custom path status = %d", rec.Code)
	}
	if len(q.enqueued) != 1 {
		t.Errorf("enqueued = %d", len(q.enqueued))
	}
}

func TestHandleAdminDeploy_AlreadyQueued(t *testing.T) {
	cfg := mustConfig(t)
	srv := NewHTTPServer(cfg, &rejectingQueue{}, slog.Default())

	req := httptest.NewRequest(http.MethodPost, "/api/deploy/proj-a", nil)
	req.Header.Set("Authorization", "Bearer secret-admin-token")
	rec := httptest.NewRecorder()
	srv.Handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusAccepted {
		t.Errorf("status = %d, want 202", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), "already queued") {
		t.Errorf("body = %q", rec.Body.String())
	}
}

type rejectingQueue struct{}

func (rejectingQueue) Enqueue(queue.Request) bool { return false }
