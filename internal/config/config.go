package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

type Config struct {
	ListenAddress      string    `json:"listen_address"`
	WebhookPath        string    `json:"webhook_path"`
	AdminToken         string    `json:"admin_token"`
	DefaultRef         string    `json:"default_ref"`
	ImageTagEnvVar     string    `json:"image_tag_env_var"`
	HealthcheckPoll    Duration  `json:"healthcheck_poll"`
	HealthcheckTimeout Duration  `json:"healthcheck_timeout"`
	Projects           []Project `json:"projects"`
}

type Project struct {
	Name               string   `json:"name"`
	RepoURL            string   `json:"repo_url"`
	GitHubRepository   string   `json:"github_repository"`
	Branch             string   `json:"branch"`
	RootPath           string   `json:"root_path"`
	RepoPath           string   `json:"repo_path"`
	BasePath           string   `json:"base_path"`
	Dockerfile         string   `json:"dockerfile"`
	ComposeFile        string   `json:"compose_file"`
	Image              string   `json:"image"`
	ComposeProjectName string   `json:"compose_project_name"`
	WebhookSecret      string   `json:"webhook_secret"`
	ExtraComposeArgs   []string `json:"extra_compose_args"`
}

type Duration time.Duration

func (d Duration) MarshalJSON() ([]byte, error) {
	return json.Marshal(time.Duration(d).String())
}

func (d *Duration) UnmarshalJSON(data []byte) error {
	var raw string
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	parsed, err := time.ParseDuration(raw)
	if err != nil {
		return err
	}
	*d = Duration(parsed)
	return nil
}

func (d Duration) Std() time.Duration {
	return time.Duration(d)
}

func Load(path string) (*Config, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}

	var cfg Config
	if err := json.Unmarshal(raw, &cfg); err != nil {
		return nil, err
	}

	cfg.applyDefaults()
	if err := cfg.validate(); err != nil {
		return nil, err
	}

	return &cfg, nil
}

func (c *Config) PublicBaseURL() string {
	addr := c.ListenAddress
	if strings.HasPrefix(addr, ":") {
		addr = "127.0.0.1" + addr
	}
	if strings.HasPrefix(addr, "http://") || strings.HasPrefix(addr, "https://") {
		return addr
	}
	return "http://" + addr
}

func (c *Config) applyDefaults() {
	if c.ListenAddress == "" {
		c.ListenAddress = ":9090"
	}
	if c.WebhookPath == "" {
		c.WebhookPath = "/webhook/github"
	}
	if c.DefaultRef == "" {
		c.DefaultRef = "main"
	}
	if c.ImageTagEnvVar == "" {
		c.ImageTagEnvVar = "LDH_IMAGE_TAG"
	}
	if c.HealthcheckPoll == 0 {
		c.HealthcheckPoll = Duration(3 * time.Second)
	}
	if c.HealthcheckTimeout == 0 {
		c.HealthcheckTimeout = Duration(90 * time.Second)
	}

	for i := range c.Projects {
		p := &c.Projects[i]
		if p.Branch == "" {
			p.Branch = c.DefaultRef
		}
		if p.Dockerfile == "" {
			p.Dockerfile = "Dockerfile"
		}
		if p.ComposeFile == "" {
			p.ComposeFile = "docker-compose.yaml"
		}
		if p.BasePath == "" {
			p.BasePath = "."
		}
		if p.RepoPath == "" {
			p.RepoPath = p.Name
		}
	}
}

func (c *Config) validate() error {
	if len(c.Projects) == 0 {
		return errors.New("projects cannot be empty")
	}
	seenName := map[string]struct{}{}
	seenRepo := map[string]struct{}{}

	for _, p := range c.Projects {
		switch {
		case p.Name == "":
			return errors.New("project name cannot be empty")
		case p.RootPath == "":
			return fmt.Errorf("project %s root_path cannot be empty", p.Name)
		case p.GitHubRepository == "":
			return fmt.Errorf("project %s github_repository cannot be empty", p.Name)
		case p.Image == "":
			return fmt.Errorf("project %s image cannot be empty", p.Name)
		}

		if _, exists := seenName[p.Name]; exists {
			return fmt.Errorf("duplicate project name: %s", p.Name)
		}
		seenName[p.Name] = struct{}{}

		if _, exists := seenRepo[p.GitHubRepository]; exists {
			return fmt.Errorf("duplicate github_repository: %s", p.GitHubRepository)
		}
		seenRepo[p.GitHubRepository] = struct{}{}

		if !filepath.IsAbs(p.RootPath) {
			return fmt.Errorf("project %s root_path must be absolute", p.Name)
		}
	}

	return nil
}

func (c *Config) ProjectByName(name string) (Project, bool) {
	for _, p := range c.Projects {
		if p.Name == name {
			return p, true
		}
	}
	return Project{}, false
}

func (c *Config) ProjectByGitHubRepo(repo string) (Project, bool) {
	for _, p := range c.Projects {
		if p.GitHubRepository == repo {
			return p, true
		}
	}
	return Project{}, false
}
