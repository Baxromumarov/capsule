package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
)

type Container struct {
	Name   string
	Rootfs string
	Dir    string // holds upper/ work/ merged/
	Cmd    []string
	Cgroup
}
type Cgroup struct {
	Memory     string
	MemorySwap string
	CPU        string
	CPUShares  string
	CPUSet     string
	PIDsLimit  string
}

func (c *Container) Upper() string  { return filepath.Join(c.Dir, "upper") }
func (c *Container) Work() string   { return filepath.Join(c.Dir, "work") }
func (c *Container) Merged() string { return filepath.Join(c.Dir, "merged") }

func (c *Container) Child() error {
	fmt.Printf("Container PID: %d\n", os.Getpid())

	if err := syscall.Sethostname([]byte("capsule")); err != nil {
		return fmt.Errorf("sethostname: %w", err)
	}

	//  container's mounts from leaking back to the host
	if err := syscall.Mount(
		"",
		"/",
		"",
		syscall.MS_REC|syscall.MS_PRIVATE,
		"",
	); err != nil {
		return fmt.Errorf("make / private: %w", err)
	}

	// userxattr: needed because we mount inside CLONE_NEWUSER (rootless)
	opts := fmt.Sprintf(
		"lowerdir=%s,upperdir=%s,workdir=%s,userxattr",
		c.Rootfs,
		c.Upper(),
		c.Work(),
	)

	if err := syscall.Mount(
		"overlay",
		c.Merged(),
		"overlay",
		0,
		opts,
	); err != nil {
		return fmt.Errorf("mount overlay: %w", err)
	}

	if err := syscall.Chroot(c.Merged()); err != nil {
		return fmt.Errorf("chroot: %w", err)
	}

	if err := os.Chdir("/"); err != nil {
		return err
	}

	if err := syscall.Mount(
		"proc",
		"/proc",
		"proc",
		syscall.MS_NOSUID|syscall.MS_NODEV|syscall.MS_NOEXEC,
		"",
	); err != nil {
		return fmt.Errorf("mount /proc: %w", err)
	}

	env := []string{
		"PATH=/bin:/usr/bin:/sbin:/usr/sbin",
		"HOME=/root",
	}

	return fmt.Errorf("exec %s: %w", c.Cmd[0], syscall.Exec(c.Cmd[0], c.Cmd, env))
}

func (c *Container) Run() error {
	limits, err := c.Cgroup.limits()
	if err != nil {
		return err
	}
	
	c.Name = fmt.Sprintf("capsule-%d", os.Getpid())
	cg, err := c.setCGroup(limits)
	if err != nil {
		if c.Cgroup != (Cgroup{}) {
			return err
		}
		fmt.Fprintln(os.Stderr, "capsule: running without limits:", err)
	} else {
		defer os.Remove(cg)
	}

	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}

	c.Dir = filepath.Join(home, ".local/share/capsule/containers", c.Name)

	for _, d := range []string{c.Upper(), c.Work(), c.Merged()} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			return err
		}
	}
	defer os.RemoveAll(c.Dir) // throw away the container's changes on exit

	cmd := exec.Command("/proc/self/exe", c.childArgs()...)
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

	if cg != "" {
		f, err := os.Open(cg)
		if err != nil {
			return err
		}
		defer f.Close()

		cmd.SysProcAttr.UseCgroupFD = true
		cmd.SysProcAttr.CgroupFD = int(f.Fd())
	}

	return cmd.Run()
}

func (c *Container) childArgs() []string {
	return append([]string{"child", c.Rootfs, c.Dir}, c.Cmd...)
}

var errNeedsDelegation = errors.New("launcher needs a systemd unit with DelegateSubgroup=capsule-launcher")

func (c Cgroup) controllers() []string {
	controllers := []string{"memory", "pids"}
	if c.CPU != "" || c.CPUShares != "" {
		controllers = append(controllers, "cpu")
	}

	if c.CPUSet != "" {
		controllers = append(controllers, "cpuset")
	}
	return controllers
}

func (c *Container) setCGroup(limits map[string]string) (string, error) {
	if _, err := os.Stat(cGroupPath + "/cgroup.controllers"); err != nil {
		return "", errors.New("cgroups v2 doesn't exist: " + err.Error())
	}

	membership, err := os.ReadFile("/proc/self/cgroup")
	if err != nil {
		return "", err
	}

	path, ok := strings.CutPrefix(strings.TrimSpace(string(membership)), "0::")
	if !ok || filepath.Base(path) != "capsule-launcher" {
		return "", errNeedsDelegation
	}
	parent := filepath.Join(cGroupPath, filepath.Dir(path))

	controllers := c.controllers()
	available, err := os.ReadFile(filepath.Join(parent, "cgroup.controllers"))
	if err != nil {
		return "", err
	}

	delegated := strings.Fields(string(available))
	for _, controller := range controllers {
		if !slices.Contains(delegated, controller) {
			return "", fmt.Errorf("cgroup controller %q is unavailable in %s (delegated: %s)", controller, parent, strings.Join(delegated, " "))
		}
	}

	enable := "+" + strings.Join(controllers, " +")
	if err := os.WriteFile(parent+"/cgroup.subtree_control", []byte(enable), 0o644); err != nil {
		return "", fmt.Errorf("enable delegated controllers %s: %w", enable, err)
	}

	if c.CPUSet != "" {
		effective, err := os.ReadFile(filepath.Join(parent, "cpuset.cpus.effective"))
		if err != nil {
			return "", err
		}
		if err := checkAllowedCPUs(c.CPUSet, strings.TrimSpace(string(effective))); err != nil {
			return "", err
		}
	}

	cg := filepath.Join(parent, c.Name)
	if err := os.Mkdir(cg, 0o755); err != nil {
		return "", fmt.Errorf("mkdir cgroup: %w", err)
	}

	for file, value := range limits {
		if err := os.WriteFile(filepath.Join(cg, file), []byte(value), 0o644); err != nil {
			os.Remove(cg)
			return "", fmt.Errorf("set %s=%s: %w", file, value, err)
		}
	}

	return cg, nil
}
