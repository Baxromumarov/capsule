package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"

	"github.com/google/go-containerregistry/pkg/crane"
	v1 "github.com/google/go-containerregistry/pkg/v1"
)

var validName = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]*$`)

func prepareRootfs(image, containerName string) (string, error) {
	name, tag, _ := strings.Cut(image, ":")
	if tag == "" {
		tag = "latest"
	}
	if !validName.MatchString(name) || !validName.MatchString(tag) {
		return "", failf("invalid image %q: expected name[:tag]", image)
	}
	if !validName.MatchString(containerName) {
		return "", failf("invalid container name %q", containerName)
	}

	home, err := os.UserHomeDir()
	if err != nil {
		return "", failf("resolve home directory for image storage: %w", err)
	}
	
	storageDir := filepath.Join(home, ".local", "share", "capsule", "storage")
	source := filepath.Join(storageDir, "images", name, tag, "rootfs")
	if err := ensureImage(image, source); err != nil {
		return "", err
	}
	containerDir := filepath.Join(storageDir, "containers", containerName)
	if err := os.MkdirAll(filepath.Dir(containerDir), 0755); err != nil {
		return "", failf("create container storage for image %q: %w", image, err)
	}
	if err := os.Mkdir(containerDir, 0755); err != nil {
		return "", failf("create directory for container %q: %w", containerName, err)
	}

	rootfs := filepath.Join(containerDir, "rootfs")
	if err := os.Mkdir(rootfs, 0755); err != nil {
		reportCleanup(os.RemoveAll(containerDir))
		return "", failf("create container rootfs: %w", err)
	}
	if err := runImageTool("cp", "-a", source+"/.", rootfs); err != nil {
		reportCleanup(os.RemoveAll(containerDir))
		return "", fmt.Errorf("copy rootfs for image %q: %w", image, err)
	}
	return rootfs, nil
}

func runImageTool(name string, args ...string) error {
	output, err := exec.Command(name, args...).CombinedOutput()
	if err != nil {
		detail := strings.TrimSpace(string(output))
		if detail != "" {
			return failf("%s %q: %w: %s", name, args, err, detail)
		}
		return failf("%s %q: %w", name, args, err)
	}
	return nil
}

func pullImage(ref, rootfs string) error {
	img, err := crane.Pull(ref, crane.WithPlatform(&v1.Platform{OS: "linux", Architecture: runtime.GOARCH}))
	if err != nil {
		return failf("pull image %q for linux/%s: %w", ref, runtime.GOARCH, err)
	}
	
	if _, err := img.ConfigFile(); err != nil {
		return failf("read image config for %q: %w", ref, err)
	}

	file, err := os.CreateTemp("", "capsule-*.tar")
	if err != nil {
		return failf("create temporary archive for image %q: %w", ref, err)
	}
	defer func() { reportCleanup(os.Remove(file.Name())) }()

	if err := crane.Export(img, file); err != nil {
		reportCleanup(file.Close())
		return failf("export image %q to %q: %w", ref, file.Name(), err)
	}

	if err := file.Close(); err != nil {
		return failf("finish archive for image %q: %w", ref, err)
	}

	if err := runImageTool("tar", "-xf", file.Name(), "-C", rootfs); err != nil {
		return fmt.Errorf("extract image %q: %w", ref, err)
	}
	return nil
}

func ensureImage(image, rootfs string) error {
	info, err := os.Stat(rootfs)
	if err == nil {
		if !info.IsDir() {
			return failf("cached rootfs for %q at %q is not a directory", image, rootfs)
		}
		return nil
	}
	if !os.IsNotExist(err) {
		return failf("inspect cached rootfs for %q: %w", image, err)
	}

	parent := filepath.Dir(rootfs)
	if err := os.MkdirAll(parent, 0755); err != nil {
		return failf("create image cache for %q: %w", image, err)
	}

	stage, err := os.MkdirTemp(parent, ".pull-")
	if err != nil {
		return failf("create staging directory for %q: %w", image, err)
	}
	defer func() { reportCleanup(os.RemoveAll(stage)) }()

	fmt.Fprintln(os.Stderr, "Pulling image:", image)

	stagedRootfs := filepath.Join(stage, "rootfs")
	if err := os.Mkdir(stagedRootfs, 0755); err != nil {
		return failf("create staged rootfs for %q: %w", image, err)
	}

	if err := pullImage(image, stagedRootfs); err != nil {
		return err
	}

	if err := os.Rename(stagedRootfs, rootfs); err != nil {
		// A concurrent pull may have already published the same image.
		if info, statErr := os.Stat(rootfs); statErr == nil && info.IsDir() {
			return nil
		}
		return failf("publish cached rootfs for %q: %w", image, err)
	}
	
	return nil
}
