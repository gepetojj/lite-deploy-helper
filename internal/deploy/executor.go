package deploy

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/gepetojj/lite-deploy-helper/internal/config"
	"github.com/gepetojj/lite-deploy-helper/internal/queue"
)

// CommandRunner executa comandos externos (git, docker). Injetável para testes.
type CommandRunner interface {
	Run(ctx context.Context, workDir string, env map[string]string, bin string, args ...string) (stdout, stderr string, err error)
}

// Executor executa o pipeline de deploy (git sync, build, compose, healthcheck).
type Executor struct {
	cfg    *config.Config
	log    *slog.Logger
	runner CommandRunner
}

// NewExecutor cria um executor com runner real (os/exec).
func NewExecutor(cfg *config.Config, logger *slog.Logger) *Executor {
	return NewExecutorWithRunner(cfg, logger, &realCommandRunner{})
}

// NewExecutorWithRunner cria um executor com runner injetado (para testes).
func NewExecutorWithRunner(cfg *config.Config, logger *slog.Logger, runner CommandRunner) *Executor {
	return &Executor{
		cfg:    cfg,
		log:    logger.With("component", "deployer"),
		runner: runner,
	}
}

func (e *Executor) Deploy(ctx context.Context, req queue.Request) error {
	project, ok := e.cfg.ProjectByName(req.ProjectName)
	if !ok {
		return fmt.Errorf("project not found: %s", req.ProjectName)
	}

	repoAbsPath := filepath.Join(project.RootPath, project.RepoPath)
	buildContextPath := filepath.Join(repoAbsPath, project.BasePath)
	dockerfilePath := filepath.Join(project.BasePath, project.Dockerfile)
	composeFile := filepath.Join(project.RootPath, project.ComposeFile)

	e.log.Info("starting deploy",
		"project", project.Name,
		"source", req.Source,
		"repo", repoAbsPath,
		"build_context", buildContextPath,
	)

	if err := e.ensureRepoReady(ctx, project, repoAbsPath); err != nil {
		return err
	}

	commit := strings.TrimSpace(req.Commit)
	if commit == "" {
		current, err := e.currentCommit(ctx, repoAbsPath)
		if err != nil {
			return err
		}
		commit = current
	}
	shortCommit := shortHash(commit)
	if shortCommit == "" {
		return errors.New("empty commit hash")
	}

	if err := e.buildImage(ctx, project.Image, dockerfilePath, buildContextPath, shortCommit); err != nil {
		return err
	}

	if err := e.composeUp(ctx, project, composeFile, shortCommit); err != nil {
		return err
	}

	healthCtx, cancel := context.WithTimeout(ctx, e.cfg.HealthcheckTimeout.Std())
	defer cancel()

	if err := e.waitHealthy(healthCtx, project, composeFile); err != nil {
		return err
	}

	return nil
}

func (e *Executor) ensureRepoReady(ctx context.Context, project config.Project, repoAbsPath string) error {
	if _, err := os.Stat(repoAbsPath); err != nil {
		return fmt.Errorf("repo path %s not found: %w", repoAbsPath, err)
	}
	if _, err := os.Stat(filepath.Join(repoAbsPath, ".git")); err != nil {
		return fmt.Errorf("missing .git in %s", repoAbsPath)
	}

	if _, _, err := e.runner.Run(ctx, repoAbsPath, nil, "git", "remote", "set-url", "origin", project.RepoURL); err != nil {
		return fmt.Errorf("git remote set-url failed: %w", err)
	}
	if _, _, err := e.runner.Run(ctx, repoAbsPath, nil, "git", "fetch", "--all", "--prune"); err != nil {
		return fmt.Errorf("git fetch failed: %w", err)
	}
	if _, _, err := e.runner.Run(ctx, repoAbsPath, nil, "git", "checkout", project.Branch); err != nil {
		return fmt.Errorf("git checkout failed: %w", err)
	}
	if _, _, err := e.runner.Run(ctx, repoAbsPath, nil, "git", "reset", "--hard", "origin/"+project.Branch); err != nil {
		return fmt.Errorf("git reset failed: %w", err)
	}

	return nil
}

func (e *Executor) currentCommit(ctx context.Context, repoAbsPath string) (string, error) {
	out, _, err := e.runner.Run(ctx, repoAbsPath, nil, "git", "rev-parse", "HEAD")
	if err != nil {
		return "", fmt.Errorf("git rev-parse failed: %w", err)
	}
	return strings.TrimSpace(out), nil
}

func (e *Executor) buildImage(ctx context.Context, image, dockerfile, contextPath, commit string) error {
	args := []string{
		"build",
		"-f", dockerfile,
		"-t", image + ":latest",
		"-t", image + ":" + commit,
		contextPath,
	}
	e.log.Info("building docker image", "image", image, "commit_tag", commit)
	_, _, err := e.runner.Run(ctx, "", nil, "docker", args...)
	if err != nil {
		return fmt.Errorf("docker build failed: %w", err)
	}
	return nil
}

func (e *Executor) composeUp(ctx context.Context, project config.Project, composeFile, commit string) error {
	env := map[string]string{
		e.cfg.ImageTagEnvVar: commit,
	}
	args := []string{
		"compose",
		"-f", composeFile,
	}
	if project.ComposeProjectName != "" {
		args = append(args, "-p", project.ComposeProjectName)
	}
	args = append(args, "up", "-d", "--remove-orphans")
	args = append(args, project.ExtraComposeArgs...)

	e.log.Info("running docker compose up", "project", project.Name, "compose_file", composeFile, "tag", commit)
	if _, _, err := e.runner.Run(ctx, project.RootPath, env, "docker", args...); err != nil {
		return fmt.Errorf("docker compose up failed: %w", err)
	}
	return nil
}

func (e *Executor) waitHealthy(ctx context.Context, project config.Project, composeFile string) error {
	pollEvery := e.cfg.HealthcheckPoll.Std()
	if pollEvery <= 0 {
		pollEvery = 3 * time.Second
	}

	args := []string{"compose", "-f", composeFile}
	if project.ComposeProjectName != "" {
		args = append(args, "-p", project.ComposeProjectName)
	}
	args = append(args, "ps", "--format", "json")

	for {
		select {
		case <-ctx.Done():
			return fmt.Errorf("healthcheck timeout reached: %w", ctx.Err())
		default:
		}

		out, _, err := e.runner.Run(ctx, project.RootPath, nil, "docker", args...)
		if err != nil {
			return fmt.Errorf("docker compose ps failed: %w", err)
		}

		ok, details := allServicesHealthy(out)
		if ok {
			e.log.Info("compose services healthy", "project", project.Name)
			return nil
		}

		e.log.Info("waiting compose health", "project", project.Name, "status", details)
		timer := time.NewTimer(pollEvery)
		select {
		case <-ctx.Done():
			timer.Stop()
			return fmt.Errorf("healthcheck timeout reached: %w", ctx.Err())
		case <-timer.C:
		}
	}
}

func shortHash(hash string) string {
	h := strings.TrimSpace(hash)
	if len(h) > 12 {
		return h[:12]
	}
	return h
}
