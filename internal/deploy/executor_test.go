package deploy

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gepetojj/lite-deploy-helper/internal/config"
	"github.com/gepetojj/lite-deploy-helper/internal/queue"
)

func TestShortHash(t *testing.T) {
	tests := []struct {
		in   string
		want string
	}{
		{"abc123", "abc123"},
		{"abc123def456", "abc123def456"},
		{"abc123def45678901234567890", "abc123def456"},
		{"  abc123  ", "abc123"},
		{"", ""},
	}
	for _, tt := range tests {
		got := shortHash(tt.in)
		if got != tt.want {
			t.Errorf("shortHash(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}
}

func TestExecutor_Deploy_ProjectNotFound(t *testing.T) {
	cfg := &config.Config{
		Projects: []config.Project{
			{Name: "p", RootPath: "/srv/p", GitHubRepository: "org/p", Image: "img"},
		},
	}
	runner := &recordingRunner{}
	exec := NewExecutorWithRunner(cfg, slog.Default(), runner)

	err := exec.Deploy(context.Background(), queue.Request{
		ProjectName: "nonexistent",
		Commit:      "abc123",
		Source:      "test",
	})
	if err == nil {
		t.Fatal("expected error")
	}
	if !strings.Contains(err.Error(), "project not found") {
		t.Errorf("error %q", err.Error())
	}
	if len(runner.calls) > 0 {
		t.Errorf("expected no command calls, got %d", len(runner.calls))
	}
}

func TestExecutor_Deploy_EmptyCommitAfterFetch(t *testing.T) {
	dir := t.TempDir()
	repoPath := filepath.Join(dir, "repo")
	if err := os.MkdirAll(repoPath, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(repoPath, ".git"), 0755); err != nil {
		t.Fatal(err)
	}

	cfg := &config.Config{
		Projects: []config.Project{
			{
				Name:             "p",
				RootPath:         dir,
				RepoPath:         "repo",
				RepoURL:          "git@github.com:org/p.git",
				GitHubRepository: "org/p",
				Image:           "img",
				Branch:          "main",
				ComposeFile:     "docker-compose.yaml",
			},
		},
	}

	runner := &recordingRunner{
		responses: map[string]response{
			"git remote set-url": {stdout: "", err: nil},
			"git fetch":          {stdout: "", err: nil},
			"git checkout":       {stdout: "", err: nil},
			"git reset":          {stdout: "", err: nil},
			"git rev-parse":      {stdout: "", err: nil},
		},
	}
	exec := NewExecutorWithRunner(cfg, slog.Default(), runner)

	err := exec.Deploy(context.Background(), queue.Request{
		ProjectName: "p",
		Commit:      "",
		Source:      "test",
	})
	if err == nil {
		t.Fatal("expected error for empty commit")
	}
	if !strings.Contains(err.Error(), "empty commit hash") {
		t.Errorf("error %q", err.Error())
	}
}

func TestExecutor_Deploy_RepoPathNotFound(t *testing.T) {
	dir := t.TempDir()
	cfg := &config.Config{
		Projects: []config.Project{
			{
				Name:             "p",
				RootPath:         dir,
				RepoPath:         "nonexistent-repo",
				RepoURL:          "git@github.com:org/p.git",
				GitHubRepository: "org/p",
				Image:           "img",
				Branch:          "main",
				ComposeFile:     "docker-compose.yaml",
			},
		},
	}
	runner := &recordingRunner{}
	exec := NewExecutorWithRunner(cfg, slog.Default(), runner)

	err := exec.Deploy(context.Background(), queue.Request{
		ProjectName: "p",
		Commit:      "abc123",
		Source:      "test",
	})
	if err == nil {
		t.Fatal("expected error")
	}
	if !strings.Contains(err.Error(), "repo path") && !strings.Contains(err.Error(), "not found") {
		t.Errorf("error %q", err.Error())
	}
}

func TestExecutor_Deploy_GitFetchFails(t *testing.T) {
	dir := t.TempDir()
	repoPath := filepath.Join(dir, "repo")
	if err := os.MkdirAll(repoPath, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(repoPath, ".git"), 0755); err != nil {
		t.Fatal(err)
	}

	cfg := &config.Config{
		Projects: []config.Project{
			{
				Name:             "p",
				RootPath:         dir,
				RepoPath:         "repo",
				RepoURL:          "git@github.com:org/p.git",
				GitHubRepository: "org/p",
				Image:           "img",
				Branch:          "main",
				ComposeFile:     "docker-compose.yaml",
			},
		},
	}

	runner := &recordingRunner{
		responses: map[string]response{
			"git remote set-url": {stdout: "", err: nil},
			"git fetch":          {stdout: "", err: errors.New("fetch failed")},
		},
	}
	exec := NewExecutorWithRunner(cfg, slog.Default(), runner)

	err := exec.Deploy(context.Background(), queue.Request{
		ProjectName: "p",
		Commit:      "abc123",
		Source:      "test",
	})
	if err == nil {
		t.Fatal("expected error")
	}
	if !strings.Contains(err.Error(), "git fetch") {
		t.Errorf("error %q", err.Error())
	}
}

func TestExecutor_Deploy_FullPipelineSuccess(t *testing.T) {
	dir := t.TempDir()
	repoPath := filepath.Join(dir, "repo")
	if err := os.MkdirAll(repoPath, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(repoPath, ".git"), 0755); err != nil {
		t.Fatal(err)
	}
	composePath := filepath.Join(dir, "docker-compose.yaml")
	if err := os.WriteFile(composePath, []byte("version: '3'"), 0644); err != nil {
		t.Fatal(err)
	}

	cfg := &config.Config{
		ImageTagEnvVar:     "LDH_IMAGE_TAG",
		HealthcheckTimeout: config.Duration(90 * time.Second),
		HealthcheckPoll:    config.Duration(100 * time.Millisecond),
		Projects: []config.Project{
			{
				Name:               "p",
				RootPath:           dir,
				RepoPath:           "repo",
				RepoURL:            "git@github.com:org/p.git",
				GitHubRepository:   "org/p",
				Image:              "org/p",
				Branch:             "main",
				BasePath:           ".",
				Dockerfile:         "Dockerfile",
				ComposeFile:        "docker-compose.yaml",
				ComposeProjectName:  "proj",
			},
		},
	}

	runner := &recordingRunner{
		responses: map[string]response{
			"git remote set-url":  {stdout: "", err: nil},
			"git fetch":           {stdout: "", err: nil},
			"git checkout":        {stdout: "", err: nil},
			"git reset":           {stdout: "", err: nil},
			"docker build":        {stdout: "Successfully built", err: nil},
		"docker compose":      {stdout: "", err: nil},
		"ps --format":         {stdout: `[{"Name":"proj-app-1","State":"running","Status":"Up 2m (healthy)"}]`, err: nil},
		},
	}
	exec := NewExecutorWithRunner(cfg, slog.Default(), runner)

	err := exec.Deploy(context.Background(), queue.Request{
		ProjectName: "p",
		Commit:      "abc123def456",
		Source:      "test",
	})
	if err != nil {
		t.Fatalf("Deploy: %v", err)
	}

	// Verify command sequence
	wantCmds := []string{
		"git remote set-url", "git fetch", "git checkout", "git reset",
		"docker build", "docker compose", "docker compose",
	}
	if len(runner.calls) < len(wantCmds) {
		t.Errorf("expected at least %d calls, got %d", len(wantCmds), len(runner.calls))
	}
	for i, want := range wantCmds {
		if i >= len(runner.calls) {
			break
		}
		if !strings.Contains(runner.calls[i].bin+" "+strings.Join(runner.calls[i].args, " "), want) {
			t.Errorf("call %d: expected %q, got %s %v", i, want, runner.calls[i].bin, runner.calls[i].args)
		}
	}

	// Verify build tags
	var buildCall *call
	for _, c := range runner.calls {
		if c.bin == "docker" && len(c.args) > 0 && c.args[0] == "build" {
			buildCall = &c
			break
		}
	}
	if buildCall == nil {
		t.Fatal("docker build call not found")
	}
	hasLatest := false
	hasCommit := false
	for _, a := range buildCall.args {
		if a == "org/p:latest" {
			hasLatest = true
		}
		if a == "org/p:abc123def456" {
			hasCommit = true
		}
	}
	if !hasLatest || !hasCommit {
		t.Errorf("build tags: latest=%v commit=%v", hasLatest, hasCommit)
	}

	// Verify compose env
	var composeCall *call
	for _, c := range runner.calls {
		if c.bin == "docker" && len(c.args) > 1 && c.args[0] == "compose" && c.args[1] != "-f" {
			continue
		}
		if c.bin == "docker" && len(c.args) > 2 {
			joined := strings.Join(c.args, " ")
			if strings.Contains(joined, "up") && strings.Contains(joined, "-d") {
				composeCall = &c
				break
			}
		}
	}
	if composeCall != nil && composeCall.env != nil {
		if composeCall.env["LDH_IMAGE_TAG"] != "abc123def456" {
			t.Errorf("compose env LDH_IMAGE_TAG = %q", composeCall.env["LDH_IMAGE_TAG"])
		}
	}
}

func TestExecutor_Deploy_DockerfileUsesAbsolutePath(t *testing.T) {
	// Garante que o docker build recebe caminho absoluto para -f, evitando
	// "open backend.Dockerfile: no such file or directory" quando o processo
	// roda com CWD diferente do build context (ex: systemd).
	dir := t.TempDir()
	repoPath := filepath.Join(dir, "repo")
	if err := os.MkdirAll(repoPath, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(repoPath, ".git"), 0755); err != nil {
		t.Fatal(err)
	}
	// Dockerfile customizado (não o padrão) em base_path "."
	if err := os.WriteFile(filepath.Join(repoPath, "backend.Dockerfile"), []byte("FROM scratch"), 0644); err != nil {
		t.Fatal(err)
	}
	composePath := filepath.Join(dir, "docker-compose.yaml")
	if err := os.WriteFile(composePath, []byte("version: '3'"), 0644); err != nil {
		t.Fatal(err)
	}

	cfg := &config.Config{
		ImageTagEnvVar:     "LDH_IMAGE_TAG",
		HealthcheckTimeout: config.Duration(90 * time.Second),
		HealthcheckPoll:    config.Duration(100 * time.Millisecond),
		Projects: []config.Project{
			{
				Name:               "p",
				RootPath:           dir,
				RepoPath:           "repo",
				BasePath:           ".",
				Dockerfile:         "backend.Dockerfile",
				RepoURL:            "git@github.com:org/p.git",
				GitHubRepository:   "org/p",
				Image:              "img",
				Branch:             "main",
				ComposeFile:        "docker-compose.yaml",
				ComposeProjectName: "proj",
			},
		},
	}

	runner := &recordingRunner{
		responses: map[string]response{
			"git remote set-url":  {stdout: "", err: nil},
			"git fetch":           {stdout: "", err: nil},
			"git checkout":        {stdout: "", err: nil},
			"git reset":           {stdout: "", err: nil},
			"docker build":        {stdout: "Successfully built", err: nil},
			"docker compose":      {stdout: "", err: nil},
			"ps --format":         {stdout: `[{"Name":"proj-app-1","State":"running","Status":"Up 2m (healthy)"}]`, err: nil},
		},
	}
	exec := NewExecutorWithRunner(cfg, slog.Default(), runner)

	err := exec.Deploy(context.Background(), queue.Request{
		ProjectName: "p",
		Commit:      "abc123",
		Source:      "test",
	})
	if err != nil {
		t.Fatalf("Deploy: %v", err)
	}

	var buildCall *call
	for _, c := range runner.calls {
		if c.bin == "docker" && len(c.args) > 0 && c.args[0] == "build" {
			buildCall = &c
			break
		}
	}
	if buildCall == nil {
		t.Fatal("docker build call not found")
	}

	// Encontra o argumento -f e verifica que é absoluto
	for i := 0; i < len(buildCall.args)-1; i++ {
		if buildCall.args[i] == "-f" {
			dockerfilePath := buildCall.args[i+1]
			if !filepath.IsAbs(dockerfilePath) {
				t.Errorf("docker build -f deve receber caminho absoluto, got %q (relativo)", dockerfilePath)
			}
			expectedPath := filepath.Join(repoPath, "backend.Dockerfile")
			if dockerfilePath != expectedPath {
				t.Errorf("docker build -f = %q, want %q", dockerfilePath, expectedPath)
			}
			break
		}
	}
}

func TestExecutor_Deploy_BasePathNested_DockerfileAbsolute(t *testing.T) {
	// base_path aninhado (ex: apps/backend) também deve produzir caminho absoluto
	dir := t.TempDir()
	repoPath := filepath.Join(dir, "repo")
	nestedPath := filepath.Join(repoPath, "apps", "backend")
	if err := os.MkdirAll(nestedPath, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(repoPath, ".git"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(nestedPath, "Dockerfile"), []byte("FROM scratch"), 0644); err != nil {
		t.Fatal(err)
	}
	composePath := filepath.Join(dir, "docker-compose.yaml")
	if err := os.WriteFile(composePath, []byte("version: '3'"), 0644); err != nil {
		t.Fatal(err)
	}

	cfg := &config.Config{
		ImageTagEnvVar:     "LDH_IMAGE_TAG",
		HealthcheckTimeout: config.Duration(90 * time.Second),
		HealthcheckPoll:    config.Duration(100 * time.Millisecond),
		Projects: []config.Project{
			{
				Name:               "p",
				RootPath:           dir,
				RepoPath:           "repo",
				BasePath:           "apps/backend",
				Dockerfile:         "Dockerfile",
				RepoURL:            "git@github.com:org/p.git",
				GitHubRepository:   "org/p",
				Image:              "img",
				Branch:             "main",
				ComposeFile:        "docker-compose.yaml",
				ComposeProjectName: "proj",
			},
		},
	}

	runner := &recordingRunner{
		responses: map[string]response{
			"git remote set-url":  {stdout: "", err: nil},
			"git fetch":           {stdout: "", err: nil},
			"git checkout":        {stdout: "", err: nil},
			"git reset":           {stdout: "", err: nil},
			"docker build":        {stdout: "Successfully built", err: nil},
			"docker compose":      {stdout: "", err: nil},
			"ps --format":         {stdout: `[{"Name":"proj-app-1","State":"running","Status":"Up 2m (healthy)"}]`, err: nil},
		},
	}
	exec := NewExecutorWithRunner(cfg, slog.Default(), runner)

	err := exec.Deploy(context.Background(), queue.Request{
		ProjectName: "p",
		Commit:      "abc123",
		Source:      "test",
	})
	if err != nil {
		t.Fatalf("Deploy: %v", err)
	}

	var buildCall *call
	for _, c := range runner.calls {
		if c.bin == "docker" && len(c.args) > 0 && c.args[0] == "build" {
			buildCall = &c
			break
		}
	}
	if buildCall == nil {
		t.Fatal("docker build call not found")
	}

	for i := 0; i < len(buildCall.args)-1; i++ {
		if buildCall.args[i] == "-f" {
			dockerfilePath := buildCall.args[i+1]
			if !filepath.IsAbs(dockerfilePath) {
				t.Errorf("docker build -f deve receber caminho absoluto, got %q", dockerfilePath)
			}
			expectedPath := filepath.Join(repoPath, "apps", "backend", "Dockerfile")
			if dockerfilePath != expectedPath {
				t.Errorf("docker build -f = %q, want %q", dockerfilePath, expectedPath)
			}
			// build context (último arg) deve ser o base_path
			wantCtx := filepath.Join(repoPath, "apps", "backend")
			ctxPath := buildCall.args[len(buildCall.args)-1]
			if ctxPath != wantCtx {
				t.Errorf("docker build context = %q, want %q", ctxPath, wantCtx)
			}
			break
		}
	}
}

func TestExecutor_Deploy_ContextCancellationPropagated(t *testing.T) {
	dir := t.TempDir()
	repoPath := filepath.Join(dir, "repo")
	if err := os.MkdirAll(repoPath, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(repoPath, ".git"), 0755); err != nil {
		t.Fatal(err)
	}

	cfg := &config.Config{
		Projects: []config.Project{
			{
				Name:             "p",
				RootPath:         dir,
				RepoPath:         "repo",
				RepoURL:          "git@github.com:org/p.git",
				GitHubRepository: "org/p",
				Image:           "img",
				Branch:          "main",
				ComposeFile:     "docker-compose.yaml",
			},
		},
	}

	runner := &recordingRunner{
		responses: map[string]response{
			"git remote set-url": {stdout: "", err: nil},
			"git fetch":          {stdout: "", err: context.Canceled},
		},
	}
	exec := NewExecutorWithRunner(cfg, slog.Default(), runner)

	ctx := context.Background()
	err := exec.Deploy(ctx, queue.Request{ProjectName: "p", Commit: "abc", Source: "test"})
	if err == nil {
		t.Fatal("expected error")
	}
	if !errors.Is(err, context.Canceled) && !strings.Contains(err.Error(), "fetch") {
		t.Errorf("error %q", err.Error())
	}
}

type response struct {
	stdout string
	err    error
}

type call struct {
	bin  string
	args []string
	env  map[string]string
}

type recordingRunner struct {
	responses map[string]response
	calls     []call
	mu        struct {
		callChans map[string]chan struct{}
	}
}

func (r *recordingRunner) Run(ctx context.Context, workDir string, env map[string]string, bin string, args ...string) (stdout, stderr string, err error) {
	r.calls = append(r.calls, call{bin: bin, args: args, env: env})

	cmdStr := bin + " " + strings.Join(args, " ")
	var resp response
	if v, ok := r.responses["ps --format"]; ok && strings.Contains(cmdStr, "ps --format") {
		resp = v
	} else {
		for k, v := range r.responses {
			if k != "ps --format" && strings.Contains(cmdStr, k) {
				resp = v
				break
			}
		}
	}

	if resp.err != nil {
		return resp.stdout, "", resp.err
	}
	return resp.stdout, "", nil
}
