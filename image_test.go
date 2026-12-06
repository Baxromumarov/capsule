package main

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestImageCommand(t *testing.T) {
	imageHome := t.TempDir()

	t.Setenv("HOME", imageHome)

	tagDir := filepath.Join(imageHome, ".local", "share", "capsule", "storage", "images", "nginx", "latest")
	imageDir := filepath.Join(tagDir, "oci")

	for _, dir := range []string{imageDir, tagDir} {
		if err := os.MkdirAll(filepath.Join(dir, "rootfs"), 0755); err != nil {
			t.Fatal(err)
		}
	}
	
	configPath := filepath.Join(imageDir, "config.json")
	if err := os.WriteFile(configPath, []byte(`{"Entrypoint":["/docker-entrypoint.sh"],"Cmd":["nginx","-g","daemon off;"]}`), 0644); err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name string
		args []string
		want []string
	}{
		{"default", []string{"nginx"}, []string{"/docker-entrypoint.sh", "nginx", "-g", "daemon off;"}},
		{"explicit", []string{"nginx", "/bin/sh", "-c", "exit 7"}, []string{"/bin/sh", "-c", "exit 7"}},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			container, err := parseRun(test.args)
			if err != nil {
				t.Fatal(err)
			}
			
			container.Name = test.name
			if err := container.prepareRootfs(); err != nil {
				t.Fatal(err)
			}

			if !slices.Equal(container.Cmd, test.want) {
				t.Fatalf("command = %q, want %q", container.Cmd, test.want)
			}
		})
	}

	if err := os.WriteFile(configPath, []byte("{}"), 0644); err != nil {
		t.Fatal(err)
	}

	container, err := parseRun([]string{"nginx"})
	if err != nil {
		t.Fatal(err)
	}

	if err := container.prepareRootfs(); err == nil || !strings.Contains(err.Error(), "has no default command") {
		t.Fatalf("expected a missing image command error, got %v", err)
	}
}
