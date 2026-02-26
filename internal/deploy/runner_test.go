package deploy

import (
	"context"
	"path/filepath"
	"runtime"
	"testing"
)

func TestRealCommandRunner_Run_Echo(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("skipping on Windows")
	}
	r := &realCommandRunner{}
	ctx := context.Background()

	stdout, stderr, err := r.Run(ctx, "", nil, "echo", "hello")
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if stdout != "hello" {
		t.Errorf("stdout = %q, want hello", stdout)
	}
	if stderr != "" {
		t.Errorf("stderr = %q", stderr)
	}
}

func TestRealCommandRunner_Run_WithWorkDir(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("skipping on Windows")
	}
	dir := t.TempDir()
	r := &realCommandRunner{}
	ctx := context.Background()

	stdout, _, err := r.Run(ctx, dir, nil, "pwd")
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	// pwd may return /private/var on macOS when dir is /var (symlink)
	absDir, _ := filepath.EvalSymlinks(dir)
	absOut, _ := filepath.EvalSymlinks(stdout)
	if absDir != absOut {
		t.Errorf("workdir = %q (resolved %q), pwd stdout = %q (resolved %q)", dir, absDir, stdout, absOut)
	}
}

func TestRealCommandRunner_Run_WithEnv(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("skipping on Windows")
	}
	r := &realCommandRunner{}
	ctx := context.Background()
	env := map[string]string{"LDH_TEST_VAR": "test-value"}

	stdout, _, err := r.Run(ctx, "", env, "sh", "-c", "echo $LDH_TEST_VAR")
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if stdout != "test-value" {
		t.Errorf("stdout = %q, want test-value", stdout)
	}
}

func TestRealCommandRunner_Run_NotFound(t *testing.T) {
	r := &realCommandRunner{}
	ctx := context.Background()

	_, _, err := r.Run(ctx, "", nil, "/nonexistent/binary", "arg")
	if err == nil {
		t.Fatal("expected error for nonexistent binary")
	}
}

func TestRealCommandRunner_Run_ExitNonZero(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("skipping on Windows")
	}
	r := &realCommandRunner{}
	ctx := context.Background()

	_, stderr, err := r.Run(ctx, "", nil, "sh", "-c", "exit 1")
	if err == nil {
		t.Fatal("expected error for exit 1")
	}
	_ = stderr
}

func TestRealCommandRunner_Run_ContextCanceled(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("skipping on Windows")
	}
	r := &realCommandRunner{}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	_, _, err := r.Run(ctx, "", nil, "sleep", "10")
	if err == nil {
		t.Fatal("expected error for canceled context")
	}
}

func TestRealCommandRunner_Run_Stderr(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("skipping on Windows")
	}
	r := &realCommandRunner{}
	ctx := context.Background()

	stdout, stderr, err := r.Run(ctx, "", nil, "sh", "-c", "echo out >&1; echo err >&2")
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if stdout != "out" {
		t.Errorf("stdout = %q", stdout)
	}
	if stderr != "err" {
		t.Errorf("stderr = %q", stderr)
	}
}
