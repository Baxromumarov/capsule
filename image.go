package main

import (
	"encoding/json"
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

func (c *Container) prepareRootfs() error {
	image := c.Image
	name, tag, _ := strings.Cut(image, ":")
	if tag == "" {
		tag = "latest"
	}
	if !validName.MatchString(name) || !validName.MatchString(tag) {
		return failf("invalid image %q: expected name[:tag]", image)
	}
	if !validName.MatchString(c.Name) {
		return failf("invalid container name %q", c.Name)
	}

	home, err := os.UserHomeDir()
	if err != nil {
		return failf("resolve home directory for image storage: %w", err)
	}

	storageDir := filepath.Join(home, ".local", "share", "capsule", "storage")
	tagDir := filepath.Join(storageDir, "images", name, tag)
	source := filepath.Join(tagDir, "oci", "rootfs")
	command := c.Cmd

	if len(command) > 0 {
		legacy := filepath.Join(tagDir, "rootfs")
		if _, err := os.Stat(legacy); err == nil {
			source = legacy
		} else if !os.IsNotExist(err) {
			return failf("inspect cached rootfs for %q: %w", image, err)
		}
	}

	if err := ensureImage(image, source); err != nil {
		return err
	}

	if len(command) == 0 {
		command, err = readImageCommand(image, filepath.Join(filepath.Dir(source), "config.json"))
		if err != nil {
			return err
		}
	}

	containerDir := filepath.Join(storageDir, "containers", c.instanceName())
	if err := os.MkdirAll(filepath.Dir(containerDir), 0755); err != nil {
		return failf("create container storage for image %q: %w", image, err)
	}

	if err := os.Mkdir(containerDir, 0755); err != nil {
		return failf("create directory for container %q: %w", c.Name, err)
	}

	rootfs := filepath.Join(containerDir, "rootfs")
	if err := os.Mkdir(rootfs, 0755); err != nil {
		reportCleanup(os.RemoveAll(containerDir))
		return failf("create container rootfs: %w", err)
	}

	if err := runImageTool("cp", "-a", source+"/.", rootfs); err != nil {
		reportCleanup(os.RemoveAll(containerDir))
		return fmt.Errorf("copy rootfs for image %q: %w", image, err)
	}

	c.Rootfs = rootfs
	c.Cmd = command

	return nil
}

func readImageCommand(image, path string) ([]string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, failf("read cached image config for %q: %w", image, err)
	}

	var config v1.Config
	if err := json.Unmarshal(data, &config); err != nil {
		return nil, failf("decode cached image config for %q at %q: %w", image, path, err)
	}

	command := append(config.Entrypoint, config.Cmd...)
	if len(command) == 0 || command[0] == "" {
		return nil, failf("image %q has no default command in %q; supply a command after the image name", image, path)
	}

	return command, nil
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

	config, err := img.ConfigFile()
	if err != nil {
		return failf("read image config for %q: %w", ref, err)
	}

	data, err := json.Marshal(config.Config)
	if err != nil {
		return failf("encode image config for %q: %w", ref, err)
	}

	if err := os.WriteFile(filepath.Join(filepath.Dir(rootfs), "config.json"), data, 0644); err != nil {
		return failf("write image config for %q: %w", ref, err)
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

	imageDir := filepath.Dir(rootfs)
	parent := filepath.Dir(imageDir)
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

	if err := os.Rename(stage, imageDir); err != nil {
		// A concurrent pull may have already published the same image.
		if info, statErr := os.Stat(rootfs); statErr == nil && info.IsDir() {
			return nil
		}
		return failf("publish cached rootfs for %q: %w", image, err)
	}

	return nil
}
