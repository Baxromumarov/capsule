package main

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func TestMissingCommand(t *testing.T) {
	_, err := parseRun([]string{"alpine"})
	if !errors.Is(err, ErrWrongInputUsage) || !regexp.MustCompile(`main\.go:[0-9]+:`).MatchString(err.Error()) {
		t.Fatalf("expected a located usage error, got %v", err)
	}
}

func TestImageToolError(t *testing.T) {
	err := runImageTool("sh", "-c", "echo archive-diagnostic >&2; exit 23")
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != 23 {
		t.Fatalf("lost helper exit status: %v", err)
	}
	for _, want := range []string{"image.go:", "sh", "archive-diagnostic"} {
		if !strings.Contains(err.Error(), want) {
			t.Fatalf("missing %q in %v", want, err)
		}
	}
}

func TestInvalidImageCache(t *testing.T) {
	rootfs := filepath.Join(t.TempDir(), "rootfs")
	if err := os.WriteFile(rootfs, nil, 0600); err != nil {
		t.Fatal(err)
	}
	err := ensureImage("alpine", rootfs)
	if err == nil || !strings.Contains(err.Error(), rootfs) || !strings.Contains(err.Error(), "not a directory") {
		t.Fatalf("missing cache diagnosis: %v", err)
	}
}
