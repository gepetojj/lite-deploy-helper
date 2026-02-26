package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestDuration_MarshalUnmarshal(t *testing.T) {
	tests := []struct {
		name     string
		duration time.Duration
		jsonStr  string
	}{
		{"3s", 3 * time.Second, `"3s"`},
		{"90s", 90 * time.Second, `"1m30s"`},
		{"0", 0, `"0s"`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			d := Duration(tt.duration)
			data, err := json.Marshal(d)
			if err != nil {
				t.Fatalf("Marshal: %v", err)
			}
			var d2 Duration
			if err := json.Unmarshal(data, &d2); err != nil {
				t.Fatalf("Unmarshal: %v", err)
			}
			if time.Duration(d2) != tt.duration {
				t.Errorf("got %v, want %v", time.Duration(d2), tt.duration)
			}
		})
	}
}

func TestDuration_UnmarshalJSON_Invalid(t *testing.T) {
	tests := []string{
		`123`,
		`"invalid"`,
		`"1x"`,
	}
	for _, raw := range tests {
		var d Duration
		err := json.Unmarshal([]byte(raw), &d)
		if err == nil {
			t.Errorf("Unmarshal(%q) expected error", raw)
		}
	}
}

func TestLoad_FileNotFound(t *testing.T) {
	_, err := Load("/nonexistent/path/config.json")
	if err == nil {
		t.Fatal("expected error for missing file")
	}
}

func TestLoad_InvalidJSON(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")
	if err := os.WriteFile(path, []byte(`{invalid json`), 0644); err != nil {
		t.Fatal(err)
	}
	_, err := Load(path)
	if err == nil {
		t.Fatal("expected error for invalid JSON")
	}
}

func TestLoad_ValidationErrors(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")

	tests := []struct {
		name   string
		config string
		want   string
	}{
		{
			"empty projects",
			`{"projects": []}`,
			"projects cannot be empty",
		},
		{
			"empty project name",
			`{"projects": [{"name": "", "root_path": "/a", "github_repository": "org/repo", "image": "img"}]}`,
			"project name cannot be empty",
		},
		{
			"empty root_path",
			`{"projects": [{"name": "p", "root_path": "", "github_repository": "org/repo", "image": "img"}]}`,
			"root_path cannot be empty",
		},
		{
			"empty github_repository",
			`{"projects": [{"name": "p", "root_path": "/a", "github_repository": "", "image": "img"}]}`,
			"github_repository cannot be empty",
		},
		{
			"empty image",
			`{"projects": [{"name": "p", "root_path": "/a", "github_repository": "org/repo", "image": ""}]}`,
			"image cannot be empty",
		},
		{
			"duplicate project name",
			`{"projects": [
				{"name": "p", "root_path": "/a", "github_repository": "org/a", "image": "img"},
				{"name": "p", "root_path": "/b", "github_repository": "org/b", "image": "img"}
			]}`,
			"duplicate project name",
		},
		{
			"duplicate github_repository",
			`{"projects": [
				{"name": "a", "root_path": "/a", "github_repository": "org/repo", "image": "img"},
				{"name": "b", "root_path": "/b", "github_repository": "org/repo", "image": "img"}
			]}`,
			"duplicate github_repository",
		},
		{
			"relative root_path",
			`{"projects": [{"name": "p", "root_path": "relative", "github_repository": "org/repo", "image": "img"}]}`,
			"root_path must be absolute",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if err := os.WriteFile(path, []byte(tt.config), 0644); err != nil {
				t.Fatal(err)
			}
			_, err := Load(path)
			if err == nil {
				t.Fatalf("expected error containing %q", tt.want)
			}
			if !strings.Contains(err.Error(), tt.want) {
				t.Errorf("error %q does not contain %q", err.Error(), tt.want)
			}
		})
	}
}

func TestLoad_ValidConfig_AppliesDefaults(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")
	cfg := `{
		"projects": [{
			"name": "p",
			"root_path": "/srv/ldh/p",
			"github_repository": "org/repo",
			"image": "org/p",
			"repo_url": "git@github.com:org/repo.git"
		}]
	}`
	if err := os.WriteFile(path, []byte(cfg), 0644); err != nil {
		t.Fatal(err)
	}

	loaded, err := Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}

	if loaded.ListenAddress != ":9090" {
		t.Errorf("ListenAddress: got %q, want :9090", loaded.ListenAddress)
	}
	if loaded.WebhookPath != "/webhook/github" {
		t.Errorf("WebhookPath: got %q", loaded.WebhookPath)
	}
	if loaded.DefaultRef != "main" {
		t.Errorf("DefaultRef: got %q", loaded.DefaultRef)
	}
	if loaded.ImageTagEnvVar != "LDH_IMAGE_TAG" {
		t.Errorf("ImageTagEnvVar: got %q", loaded.ImageTagEnvVar)
	}
	if loaded.HealthcheckPoll.Std() != 3*time.Second {
		t.Errorf("HealthcheckPoll: got %v", loaded.HealthcheckPoll.Std())
	}
	if loaded.HealthcheckTimeout.Std() != 90*time.Second {
		t.Errorf("HealthcheckTimeout: got %v", loaded.HealthcheckTimeout.Std())
	}

	p := loaded.Projects[0]
	if p.Branch != "main" {
		t.Errorf("project Branch: got %q", p.Branch)
	}
	if p.Dockerfile != "Dockerfile" {
		t.Errorf("project Dockerfile: got %q", p.Dockerfile)
	}
	if p.ComposeFile != "docker-compose.yaml" {
		t.Errorf("project ComposeFile: got %q", p.ComposeFile)
	}
	if p.BasePath != "." {
		t.Errorf("project BasePath: got %q", p.BasePath)
	}
	if p.RepoPath != "p" {
		t.Errorf("project RepoPath: got %q (default should be name)", p.RepoPath)
	}
}

func TestLoad_ValidConfig_ExplicitValues(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")
	cfg := `{
		"listen_address": ":8080",
		"webhook_path": "/hook",
		"default_ref": "master",
		"image_tag_env_var": "TAG",
		"healthcheck_poll": "5s",
		"healthcheck_timeout": "2m",
		"projects": [{
			"name": "proj",
			"root_path": "/srv/ldh/proj",
			"github_repository": "org/proj",
			"image": "org/proj",
			"branch": "develop",
			"base_path": "apps/api",
			"dockerfile": "Dockerfile.prod",
			"compose_file": "compose.yml",
			"repo_path": "src"
		}]
	}`
	if err := os.WriteFile(path, []byte(cfg), 0644); err != nil {
		t.Fatal(err)
	}

	loaded, err := Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}

	if loaded.ListenAddress != ":8080" {
		t.Errorf("ListenAddress: got %q", loaded.ListenAddress)
	}
	if loaded.WebhookPath != "/hook" {
		t.Errorf("WebhookPath: got %q", loaded.WebhookPath)
	}
	if loaded.DefaultRef != "master" {
		t.Errorf("DefaultRef: got %q", loaded.DefaultRef)
	}
	if loaded.ImageTagEnvVar != "TAG" {
		t.Errorf("ImageTagEnvVar: got %q", loaded.ImageTagEnvVar)
	}
	if loaded.HealthcheckPoll.Std() != 5*time.Second {
		t.Errorf("HealthcheckPoll: got %v", loaded.HealthcheckPoll.Std())
	}
	if loaded.HealthcheckTimeout.Std() != 2*time.Minute {
		t.Errorf("HealthcheckTimeout: got %v", loaded.HealthcheckTimeout.Std())
	}

	p := loaded.Projects[0]
	if p.Branch != "develop" {
		t.Errorf("project Branch: got %q", p.Branch)
	}
	if p.BasePath != "apps/api" {
		t.Errorf("project BasePath: got %q", p.BasePath)
	}
	if p.Dockerfile != "Dockerfile.prod" {
		t.Errorf("project Dockerfile: got %q", p.Dockerfile)
	}
	if p.ComposeFile != "compose.yml" {
		t.Errorf("project ComposeFile: got %q", p.ComposeFile)
	}
	if p.RepoPath != "src" {
		t.Errorf("project RepoPath: got %q", p.RepoPath)
	}
}

func TestConfig_PublicBaseURL(t *testing.T) {
	tests := []struct {
		addr string
		want string
	}{
		{":9090", "http://127.0.0.1:9090"},
		{"0.0.0.0:9090", "http://0.0.0.0:9090"},
		{"http://example.com", "http://example.com"},
		{"https://example.com", "https://example.com"},
	}
	for _, tt := range tests {
		c := &Config{ListenAddress: tt.addr}
		got := c.PublicBaseURL()
		if got != tt.want {
			t.Errorf("PublicBaseURL(%q) = %q, want %q", tt.addr, got, tt.want)
		}
	}
}

func TestConfig_ProjectByName(t *testing.T) {
	cfg := &Config{
		Projects: []Project{
			{Name: "a", RootPath: "/a", GitHubRepository: "org/a", Image: "img"},
			{Name: "b", RootPath: "/b", GitHubRepository: "org/b", Image: "img"},
		},
	}

	got, ok := cfg.ProjectByName("a")
	if !ok {
		t.Fatal("ProjectByName(a) = false")
	}
	if got.Name != "a" {
		t.Errorf("got name %q", got.Name)
	}

	_, ok = cfg.ProjectByName("nonexistent")
	if ok {
		t.Fatal("ProjectByName(nonexistent) = true")
	}
}

func TestConfig_ProjectByGitHubRepo(t *testing.T) {
	cfg := &Config{
		Projects: []Project{
			{Name: "a", RootPath: "/a", GitHubRepository: "org/repo-a", Image: "img"},
			{Name: "b", RootPath: "/b", GitHubRepository: "org/repo-b", Image: "img"},
		},
	}

	got, ok := cfg.ProjectByGitHubRepo("org/repo-a")
	if !ok {
		t.Fatal("ProjectByGitHubRepo(org/repo-a) = false")
	}
	if got.Name != "a" {
		t.Errorf("got name %q", got.Name)
	}

	_, ok = cfg.ProjectByGitHubRepo("org/unknown")
	if ok {
		t.Fatal("ProjectByGitHubRepo(org/unknown) = true")
	}
}
