package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/gepetojj/lite-deploy-helper/internal/config"
	"github.com/gepetojj/lite-deploy-helper/internal/deploy"
	"github.com/gepetojj/lite-deploy-helper/internal/queue"
	"github.com/gepetojj/lite-deploy-helper/internal/server"
)

const (
	defaultConfigPath = "/etc/ldh/config.json"
)

func main() {
	logger := slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{
		Level: slog.LevelInfo,
	}))

	if len(os.Args) < 2 {
		printUsage()
		os.Exit(1)
	}

	switch os.Args[1] {
	case "daemon":
		if err := runDaemon(logger, os.Args[2:]); err != nil {
			logger.Error("daemon exited with error", "error", err)
			os.Exit(1)
		}
	case "deploy":
		if err := runManualDeploy(logger, os.Args[2:]); err != nil {
			logger.Error("manual deploy failed", "error", err)
			os.Exit(1)
		}
	case "validate-config":
		if err := runValidateConfig(logger, os.Args[2:]); err != nil {
			logger.Error("config is invalid", "error", err)
			os.Exit(1)
		}
	default:
		printUsage()
		os.Exit(1)
	}
}

func runDaemon(logger *slog.Logger, args []string) error {
	fs := flag.NewFlagSet("daemon", flag.ContinueOnError)
	configPath := fs.String("config", defaultConfigPath, "global config json path")
	if err := fs.Parse(args); err != nil {
		return err
	}

	cfg, err := config.Load(*configPath)
	if err != nil {
		return err
	}

	executor := deploy.NewExecutor(cfg, logger)
	manager := queue.NewManager(executor, logger)
	defer manager.Stop()

	srv := server.NewHTTPServer(cfg, manager, logger)

	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()

	go func() {
		<-ctx.Done()
		shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer shutdownCancel()
		_ = srv.Shutdown(shutdownCtx)
	}()

	logger.Info("starting ldh daemon", "listen_addr", cfg.ListenAddress, "config", *configPath)
	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}

	logger.Info("ldh daemon stopped")
	return nil
}

func runManualDeploy(logger *slog.Logger, args []string) error {
	fs := flag.NewFlagSet("deploy", flag.ContinueOnError)
	configPath := fs.String("config", defaultConfigPath, "global config json path")
	commit := fs.String("commit", "", "specific commit hash")
	timeout := fs.Duration("timeout", 10*time.Second, "request timeout")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() < 1 {
		return errors.New("usage: ldh deploy [flags] <project-name>")
	}

	projectName := fs.Arg(0)
	cfg, err := config.Load(*configPath)
	if err != nil {
		return err
	}
	if cfg.AdminToken == "" {
		return errors.New("admin_token is empty in config")
	}

	url := strings.TrimRight(cfg.PublicBaseURL(), "/") + "/api/deploy/" + projectName
	if *commit != "" {
		url += "?commit=" + *commit
	}

	req, err := http.NewRequestWithContext(context.Background(), http.MethodPost, url, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+cfg.AdminToken)

	client := &http.Client{Timeout: *timeout}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 300 {
		return fmt.Errorf("daemon returned status %d", resp.StatusCode)
	}

	logger.Info("manual deploy queued", "project", projectName, "commit", *commit)
	return nil
}

func runValidateConfig(logger *slog.Logger, args []string) error {
	fs := flag.NewFlagSet("validate-config", flag.ContinueOnError)
	configPath := fs.String("config", defaultConfigPath, "global config json path")
	if err := fs.Parse(args); err != nil {
		return err
	}

	cfg, err := config.Load(*configPath)
	if err != nil {
		return err
	}

	encoded, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}

	fmt.Printf("config file valid: %s\n", filepath.Clean(*configPath))
	fmt.Println(string(encoded))
	logger.Info("config validation successful")
	return nil
}

func printUsage() {
	fmt.Println(`ldh - lite deploy helper

Usage:
  ldh daemon --config /etc/ldh/config.json
  ldh deploy --config /etc/ldh/config.json [--commit <hash>] <project-name>
  ldh validate-config --config /etc/ldh/config.json`)
}
