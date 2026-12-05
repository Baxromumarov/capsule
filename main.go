package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
)

const cGroupPath = "/sys/fs/cgroup"

// ./capsule run rootfs /bin/bash
func main() {

	if len(os.Args) < 4 {
		fmt.Fprintln(os.Stdout, "Usage:./capsule run <rootfs> {command}")
		os.Exit(1)
	}

	switch os.Args[1] {
	case "run":
		run()
	case "child":
		child()
	default:
		panic("uknown command")
	}

}

func run() {
	rootfs, err := filepath.Abs(os.Args[2])
	must(err)
	fmt.Println(">> ", rootfs)
	args := append([]string{"child", rootfs}, os.Args[3:]...)
	cmd := exec.Command("/proc/self/exe", args...)

	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr

	cmd.SysProcAttr = &syscall.SysProcAttr{
		Cloneflags: syscall.CLONE_NEWUTS |
			syscall.CLONE_NEWPID |
			syscall.CLONE_NEWNS |
			syscall.CLONE_NEWNET |
			syscall.CLONE_NEWIPC |
			syscall.CLONE_NEWUSER,

		UidMappings: []syscall.SysProcIDMap{
			{ContainerID: 0, HostID: os.Geteuid(), Size: 1},
		},
		GidMappings: []syscall.SysProcIDMap{
			{ContainerID: 0, HostID: os.Getegid(), Size: 1},
		},
		GidMappingsEnableSetgroups: false,
	}

	name := fmt.Sprintf("capsule-%d", os.Getpid())
	cg, err := setCGroup(name)
	if err != nil {
		fmt.Fprintln(os.Stderr, "capsule: no limites", err)
	} else {
		f, err := os.Open(cg)
		must(err)
		defer f.Close()

		cmd.SysProcAttr.UseCgroupFD = true
		cmd.SysProcAttr.CgroupFD = int(f.Fd())
	}

	must(cmd.Run())

	if cg != "" {
		os.Remove(cg)
	}

}

func child() {
	fmt.Printf("Container PID: %d\n", os.Getpid())
	must(syscall.Sethostname([]byte("capsulectr")))

	must(
		syscall.Mount(
			"", "/", "",
			syscall.MS_REC|syscall.MS_PRIVATE,
			"",
		),
	)
	// /home/benumarov/go/src/github.com/baxromumarov/capsule => /

	must(syscall.Chroot(os.Args[2]))
	must(os.Chdir("/"))

	must(
		syscall.Mount(
			"proc", "/proc", "proc",
			syscall.MS_NOSUID|syscall.MS_NODEV|syscall.MS_NOEXEC,
			"",
		),
	)

	must(syscall.Exec(
		os.Args[3],
		os.Args[3:],
		[]string{
			"PATH=/bin:/usr/bin:/sbin:/usr/sbin",
			"HOME=/root",
		},
	))

}

func must(err error) {
	if err != nil {
		panic(err)
	}
}

func setCGroup(name string) (string, error) {
	if _, err := os.Stat(cGroupPath + "/cgroup.controllers"); err != nil {
		return "", errors.New("cgroups v2 doesn't exist " + err.Error())
	}

	membership, err := os.ReadFile("/proc/self/cgroup")
	if err != nil {
		return "", err
	}

	path, ok := strings.CutPrefix(strings.TrimSpace(string(membership)), "0::")
	if !ok || filepath.Base(path) != "capsule-launcher" {
		return "", errors.New("start capsule with DelegateSubgroup=capsule-launcher")
	}
	parent := filepath.Join(cGroupPath, filepath.Dir(path))

	if err := os.WriteFile(parent+"/cgroup.subtree_control", []byte("+memory +pids"), 0o644); err != nil {
		return "", fmt.Errorf("error while write file: %w", err)
	}
	cg := filepath.Join(parent, name)
	if err := os.Mkdir(cg, 0o755); err != nil {
		return "", fmt.Errorf("error while mkdir: %w", err)
	}

	limits := map[string]string{
		"memory.max":      "10M",
		"memory.swap.max": "0",
		"pids.max":        "32",
	}

	for file, value := range limits {
		if err := os.WriteFile(filepath.Join(cg, file), []byte(value), 0o644); err != nil {
			os.Remove(cg)
			return "", fmt.Errorf("error while creating: %s and value: %s", file, value)
		}

	}
	return cg, nil

}
