package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"syscall"
)

var (
	ErrWrongInputUsage = errors.New("usage: capsule run [resource flags] <image name> [command...]")
	ErrBadChildArg     = errors.New("bad child arguments")
)

func main() {
	err := dispatch(os.Args[1:])
	if err == nil || errors.Is(err, flag.ErrHelp) {
		return
	}
	if exitErr, ok := err.(*exec.ExitError); ok {
		status := exitErr.Sys().(syscall.WaitStatus)
		if status.Signaled() {
			os.Exit(128 + int(status.Signal()))
		}
		os.Exit(exitErr.ExitCode())
	}
	fmt.Fprintln(os.Stderr, "capsule:", err)
	os.Exit(1)
}

func dispatch(args []string) error {
	if len(args) == 0 {
		return failf("%w", ErrWrongInputUsage)
	}
	command, args := args[0], args[1:]
	switch command {
	case "run":
		return run(args)
	case "child":
		if len(args) < 3 {
			return failf("%w: expected rootfs, working directory and command", ErrBadChildArg)
		}
		return (&Container{Rootfs: args[0], Dir: args[1], Cmd: args[2:]}).Child()
	case "ps", "list":
		return listContainers(os.Stdout)
	case "delete":
		if len(args) != 1 {
			return failf("usage: capsule delete <id>")
		}
		return deleteContainer(args[0])
	case "exec":
		if len(args) < 2 {
			return failf("usage: capsule exec <id> <command> [arguments...]")
		}
		return execContainer(args[0], args[1:])
	case "logs":
		if len(args) != 1 {
			return failf("usage: capsule logs <id>")
		}
		return printLogs(args[0])
	default:
		return failf("unknown command %q; %w", command, ErrWrongInputUsage)
	}
}

// ./capsule run [resource flags] <image> [command...]
func parseRun(args []string) (*Container, error) {
	var resources Cgroup
	flags := flag.NewFlagSet("capsule run", flag.ContinueOnError)
	flags.StringVar(&resources.Memory, "memory", "", "memory limit, e.g. 512m (default 10m)")
	flags.StringVar(&resources.MemorySwap, "memory-swap", "", "total memory plus swap, or -1 for unlimited swap (default no swap)")
	flags.StringVar(&resources.CPU, "cpus", "", "CPU quota in cores, e.g. 1.5")
	flags.StringVar(&resources.CPUShares, "cpu-shares", "", "relative CPU shares, 2 through 262144")
	flags.StringVar(&resources.CPUSet, "cpuset-cpus", "", "allowed CPU IDs or ranges, e.g. 0,2-3")
	flags.StringVar(&resources.PIDsLimit, "pids-limit", "", "maximum number of tasks, or -1 for unlimited (default 32)")
	flags.SetOutput(io.Discard)
	flags.Usage = func() {}
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			flags.SetOutput(os.Stderr)
			fmt.Fprintln(os.Stderr, ErrWrongInputUsage)
			flags.PrintDefaults()
		}
		return nil, failf("parse run options: %w", err)
	}

	args = flags.Args()
	if len(args) == 0 || args[0] == "" {
		return nil, failf("image is required: %w", ErrWrongInputUsage)
	}
	if len(args) > 1 && args[1] == "" {
		return nil, failf("command for image %q cannot be empty: %w", args[0], ErrWrongInputUsage)
	}

	c := Init(resources)

	c.Image = args[0]
	c.Cmd = args[1:]

	return c, nil
}
