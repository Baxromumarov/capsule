package main

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

type State string

const (
	StateRunning    State = "running"
	StateStopped    State = "stopped"
	StatePaused     State = "paused"
	StateRestarting State = "restarting"
)

type Container struct {
	Image     string    `json:"-"`
	ID        string    `json:"id"`
	DisplayID string    `json:"display_id"`
	Name      string    `json:"name"`
	Rootfs    string    `json:"rootfs"`
	Dir       string    `json:"dir"` // holds upper/ work/ merged/
	Pid       uint64    `json:"pid"`
	PidStart  uint64    `json:"pid_start"` // guards against PID reuse
	Cmd       []string  `json:"cmd"`
	Created   time.Time `json:"created"`
	ExitCode  *int      `json:"exit_code"`
	State     State     `json:"state"`
	Cgroup    `json:"cgroup"`
}

func (c *Container) Upper() string  { return filepath.Join(c.Dir, "upper") }
func (c *Container) Work() string   { return filepath.Join(c.Dir, "work") }
func (c *Container) Merged() string { return filepath.Join(c.Dir, "merged") }

func (c *Container) Child() error {
	if len(c.Cmd) == 0 {
		return failf("start child: missing command")
	}
	fmt.Printf("Container PID: %d\n", os.Getpid())

	if err := syscall.Sethostname([]byte("capsule")); err != nil {
		return failf("sethostname: %w", err)
	}

	//  container's mounts from leaking back to the host
	if err := syscall.Mount(
		"",
		"/",
		"",
		syscall.MS_REC|syscall.MS_PRIVATE,
		"",
	); err != nil {
		return failf("make / private: %w", err)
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
		return failf("mount overlay at %q (lower=%q, upper=%q, work=%q): %w", c.Merged(), c.Rootfs, c.Upper(), c.Work(), err)
	}

	if err := syscall.Chroot(c.Merged()); err != nil {
		return failf("chroot to %q: %w", c.Merged(), err)
	}

	if err := os.Chdir("/"); err != nil {
		return failf("change directory inside rootfs: %w", err)
	}

	if err := syscall.Mount(
		"proc",
		"/proc",
		"proc",
		syscall.MS_NOSUID|syscall.MS_NODEV|syscall.MS_NOEXEC,
		"",
	); err != nil {
		return failf("mount /proc: %w", err)
	}

	const path = "/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin"
	env := []string{
		"PATH=" + path,
		"HOME=/root",
	}

	executable := c.Cmd[0]
	if !strings.ContainsRune(executable, '/') {
		if err := os.Setenv("PATH", path); err != nil {
			return failf("set command search path inside the container: %w", err)
		}

		var err error
		executable, err = exec.LookPath(executable)
		if err != nil {
			return failf("locate command %q in container rootfs %q: %w", c.Cmd[0], c.Rootfs, err)
		}
	}

	return failf("execute %q in container rootfs %q: %w", executable, c.Rootfs, syscall.Exec(executable, c.Cmd, env))
}

func Init(resources Cgroup) *Container {
	id := GenerateID()

	return &Container{
		ID:        id,
		DisplayID: id[:8],
		Name:      GenerateName(),
		Cgroup:    resources,
	}
}

func (c *Container) Run() error {
	useImageCommand := c.Image != "" && len(c.Cmd) == 0
	limits, err := c.Cgroup.limits()
	if err != nil {
		return err
	}

	cg, err := c.setCGroup(limits)
	if err != nil {
		if c.Cgroup != (Cgroup{}) {
			return err
		}
		fmt.Fprintln(os.Stderr, "capsule: running without limits:", err)
	} else {
		defer func() { reportCleanup(os.Remove(cg)) }()
	}

	if c.Image != "" {
		if err := c.prepareRootfs(); err != nil {
			return err
		}
	}

	if len(c.Cmd) == 0 {
		return failf("run container: missing command")
	}

	home, err := os.UserHomeDir()
	if err != nil {
		return failf("resolve home directory for container %q: %w", c.Name, err)
	}

	c.Dir = filepath.Join(home, ".local/share/capsule/containers", c.Name)

	for _, d := range []string{c.Upper(), c.Work(), c.Merged()} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			return failf("create overlay directory for %q: %w", c.Name, err)
		}
	}
	defer func() { reportCleanup(os.RemoveAll(c.Dir)) }() // throw away the container's changes on exit

	cmd := exec.Command("/proc/self/exe", c.childArgs()...)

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

	if useImageCommand {
		executable, err := os.Executable()
		if err != nil {
			return failf("locate Capsule executable for rootless image startup: %w", err)
		}
		args := []string{
			"--map-auto", "--map-root-user", "--mount", "--uts", "--ipc", "--net",
			"--pid", "--fork", "--kill-child", "--forward-signals", "--propagation", "unchanged",
			"--", executable,
		}

		cmd = exec.Command("unshare", append(args, c.childArgs()...)...)
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}

	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr

	if cg != "" {
		f, err := os.Open(cg)
		if err != nil {
			return failf("open cgroup for %q: %w", c.Name, err)
		}
		defer func() { reportCleanup(f.Close()) }()

		cmd.SysProcAttr.UseCgroupFD = true
		cmd.SysProcAttr.CgroupFD = int(f.Fd())
	}

	c.State = StateRunning

	// record the new container info in json
	if err := c.save(); err != nil {
		return err
	}

	if err := cmd.Start(); err != nil {
		return failf("start namespaced child for %q (command %q): %w", c.Name, c.Cmd[0], err)
	}
	if err := cmd.Wait(); err != nil {
		if _, ok := err.(*exec.ExitError); ok {
			return err
		}
		return failf("wait for container %q: %w", c.Name, err)
	}
	return nil
}

func (c *Container) save() error {
	data, err := json.Marshal(c)
	if err != nil {
		return failf("encode metadata for %q: %w", c.Name, err)
	}

	if err := os.WriteFile(
		filepath.Join(c.Dir, fmt.Sprintf("%s.json", c.Name)),
		data,
		0o644,
	); err != nil {
		return failf("write metadata for %q: %w", c.Name, err)
	}
	return nil
}

func (c *Container) childArgs() []string {
	return append([]string{"child", c.Rootfs, c.Dir}, c.Cmd...)
}
