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

const storageDir = "/var/lib/capsule"

var validName = regexp.MustCompile(
	`^[a-zA-Z0-9][a-zA-Z0-9_.-]*$`,
)

func prepareRootfs(image, containerName string) (string, error) {
	name, tag, _ := strings.Cut(image, ":")

	if tag == "" {
		tag = "latest"
	}

	if !validName.MatchString(name) ||
		!validName.MatchString(tag) ||
		!validName.MatchString(containerName) {
		return "", fmt.Errorf("invalid image or container name")
	}

	source := filepath.Join(storageDir, "images", name, tag, "rootfs")

	if _, err := os.Stat(source); err != nil {
		return "", fmt.Errorf("image unavailable: %w", err)
	}

	containerDir := filepath.Join(storageDir, "containers", containerName)

	if err := os.MkdirAll(filepath.Dir(containerDir), 0755); err != nil {
		return "", err
	}

	if err := os.Mkdir(containerDir, 0755); err != nil {
		return "", err
	}

	rootfs := filepath.Join(containerDir, "rootfs")

	if err := os.Mkdir(rootfs, 0755); err != nil {
		os.RemoveAll(containerDir)
		return "", err
	}

	cmd := exec.Command("cp", "-a", source+"/.", rootfs)

	if output, err := cmd.CombinedOutput(); err != nil {
		os.RemoveAll(containerDir)
		return "", fmt.Errorf("copy failed: %w: %s", err, output)
	}

	return rootfs, nil
}

// pull the image from docker hub
// and use it to populate the rootfs = /var/lib/capsule/images/nginx/alpine/rootfs/
func pullImage(ref, rootfs string) (*v1.ConfigFile, error) {
	img, err := crane.Pull(ref, crane.WithPlatform(&v1.Platform{
		OS:           "linux",
		Architecture: runtime.GOARCH,
	}))
	if err != nil {
		return nil, err
	}

	config, err := img.ConfigFile()
	if err != nil {
		return nil, err
	}

	if err := os.Mkdir(rootfs, 0755); err != nil {
		return nil, err
	}

	file, err := os.CreateTemp("", "capsule-*.tar")
	if err != nil {
		return nil, err
	}

	defer os.Remove(file.Name())
	defer file.Close()

	if err := crane.Export(img, file); err != nil {
		return nil, err
	}

	cmd := exec.Command("tar", "-xf", file.Name(), "-C", rootfs)

	if err := cmd.Run(); err != nil {
		return nil, err
	}

	return config, nil
}

func ensureImage(image, imageRootfs string) error {
	_, err := os.Stat(imageRootfs)
	if err == nil {
		return nil
	}

	if !os.IsNotExist(err) {
		return fmt.Errorf("unexpected error: %w", err)
	}

	fmt.Println("Pulling image:", image)

	_, err = pullImage(image, imageRootfs)
	return err
}
