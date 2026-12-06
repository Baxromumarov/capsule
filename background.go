package main

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"syscall"
)

const (
	backgroundEnv     = "CAPSULE_BACKGROUND"
	backgroundStarted = "capsule-started "
)

func run(args []string) error {
	c, err := parseRun(args)
	if err != nil {
		return err
	}
	stage := os.Getenv(backgroundEnv)
	if stage == "" {
		return startBackground(args)
	}
	err = c.Run()
	if stage != "delegated" && errors.Is(err, errNeedsDelegation) {
		return runDelegated(c.Cgroup, args)
	}
	return err
}

func startBackground(args []string) error {
	executable, err := os.Executable()
	if err != nil {
		return failf("locate Capsule executable: %w", err)
	}

	cmd := exec.Command(executable, append([]string{"run"}, args...)...)
	cmd.Env = append(os.Environ(), backgroundEnv+"=1")
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	output, err := cmd.StdoutPipe()
	if err != nil {
		return failf("open background startup pipe: %w", err)
	}
	defer output.Close()

	cmd.Stderr = cmd.Stdout
	
	if err := cmd.Start(); err != nil {
		return failf("start background container: %w", err)
	}

	lines := bufio.NewScanner(output)
	for lines.Scan() {
		if id, ok := strings.CutPrefix(lines.Text(), backgroundStarted); ok {
			fmt.Fprintln(os.Stdout, id)
			return cmd.Process.Release()
		}
		fmt.Fprintln(os.Stderr, lines.Text())
	}

	if err := lines.Err(); err != nil {
		return failf("read background startup status: %w", err)
	}

	if err := cmd.Wait(); err != nil {
		return failf("start background container: %w", err)
	}

	return failf("background container exited before reporting startup")
}
