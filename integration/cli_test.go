//go:build integration

package integration

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestLdhValidateConfig_Valid(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "config.json")
	cfg := `{
		"projects": [{
			"name": "p",
			"root_path": "/srv/ldh/p",
			"github_repository": "org/p",
			"image": "org/p"
		}]
	}`
	if err := os.WriteFile(cfgPath, []byte(cfg), 0644); err != nil {
		t.Fatal(err)
	}

	cmd := exec.Command("go", "run", "./cmd/ldh", "validate-config", "-config", cfgPath)
	cmd.Dir = findModuleRoot(t)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("validate-config failed: %v\n%s", err, out)
	}
	if !strings.Contains(string(out), "config file valid") {
		t.Errorf("output = %s", out)
	}
}

func TestLdhValidateConfig_Invalid(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "config.json")
	if err := os.WriteFile(cfgPath, []byte(`{"projects":[]}`), 0644); err != nil {
		t.Fatal(err)
	}

	cmd := exec.Command("go", "run", "./cmd/ldh", "validate-config", "-config", cfgPath)
	cmd.Dir = findModuleRoot(t)
	err := cmd.Run()
	if err == nil {
		t.Error("expected error for invalid config")
	}
}

func TestLdh_NoArgs_ShowsUsage(t *testing.T) {
	cmd := exec.Command("go", "run", "./cmd/ldh")
	cmd.Dir = findModuleRoot(t)
	out, _ := cmd.CombinedOutput()
	if !strings.Contains(string(out), "ldh") || !strings.Contains(string(out), "daemon") {
		t.Errorf("output = %s", out)
	}
}

func findModuleRoot(t *testing.T) string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatal("go.mod not found")
		}
		dir = parent
	}
}
