package main

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

const path = "/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin"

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
	BootID    string    `json:"boot_id,omitempty"`
	Cmd       []string  `json:"cmd"`
	Created   time.Time `json:"created"`
	ExitCode  *int      `json:"exit_code"`
	State     State     `json:"state"`
	Cgroup    `json:"cgroup"`
	reportPID bool
}

type processIdentity struct {
	pid   uint64
	start uint64
}

func readProcess(path string) (processIdentity, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return processIdentity{}, failf("read process identity: %w", err)
	}

	stat := string(data)
	pid, _, _ := strings.Cut(stat, " (")
	end := strings.LastIndexByte(stat, ')')
	if end == -1 {
		return processIdentity{}, failf("parse process identity from %q: missing process name", path)
	}

	fields := strings.Fields(stat[end+1:])

	if len(fields) <= 19 {
		return processIdentity{}, failf("parse process identity from %q: missing start time", path)
	}

	id, pidErr := strconv.ParseUint(pid, 10, 64)
	start, startErr := strconv.ParseUint(fields[19], 10, 64)
	if pidErr != nil || startErr != nil {
		return processIdentity{}, failf("parse process identity from %q: invalid PID or start time", path)
	}

	return processIdentity{
		pid:   id,
		start: start,
	}, nil
}

func (c *Container) instanceName() string { return c.Name + "-" + c.DisplayID }

func (c *Container) shortID() string {
	if c.DisplayID != "" {
		return c.DisplayID
	}
	return c.ID[:min(8, len(c.ID))]
}

func (c *Container) Upper() string  { return filepath.Join(c.Dir, "upper") }
func (c *Container) Work() string   { return filepath.Join(c.Dir, "work") }
func (c *Container) Merged() string { return filepath.Join(c.Dir, "merged") }

func (c *Container) Child() error {
	if len(c.Cmd) == 0 {
		return failf("start child: missing command")
	}

	var startup *os.File
	var identity processIdentity
	if c.reportPID {
		startup = os.NewFile(3, "container startup pipe")
		defer startup.Close()

		var err error
		identity, err = readProcess("/proc/self/stat")
		if err != nil {
			return err
		}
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

	if startup != nil {
		if _, err := fmt.Fprintln(startup, identity.pid, identity.start); err != nil {
			return failf("report container PID to launcher: %w", err)
		}
		if err := startup.Close(); err != nil {
			return failf("close container startup pipe: %w", err)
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

	dataDir := filepath.Join(home, ".local/share/capsule")
	c.Dir = filepath.Join(dataDir, "containers", c.instanceName())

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

	if cg != "" {
		f, err := os.Open(cg)
		if err != nil {
			return failf("open cgroup for %q: %w", c.Name, err)
		}
		defer func() { reportCleanup(f.Close()) }()

		cmd.SysProcAttr.UseCgroupFD = true
		cmd.SysProcAttr.CgroupFD = int(f.Fd())
	}

	bootID, err := os.ReadFile("/proc/sys/kernel/random/boot_id")
	if err != nil {
		return failf("read boot ID for container metadata: %w", err)
	}

	c.BootID = strings.TrimSpace(string(bootID))
	startup, childStartup, err := os.Pipe()
	if err != nil {
		return failf("create container startup pipe: %w", err)
	}
	defer startup.Close()

	cmd.ExtraFiles = []*os.File{childStartup}

	startErr := cmd.Start()
	reportCleanup(childStartup.Close())
	if startErr != nil {
		return failf("start namespaced child for %q (command %q): %w", c.Name, c.Cmd[0], startErr)
	}

	if _, err := fmt.Fscan(startup, &c.Pid, &c.PidStart); err != nil {
		if waitErr := cmd.Wait(); waitErr != nil {
			return waitErr
		}
		return failf("read startup PID for %q: %w", c.Name, err)
	}

	c.State = StateRunning
	c.Created = time.Now()
	if err := c.save(filepath.Join(dataDir, "state")); err != nil {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		return err
	}
	fmt.Fprintln(os.Stdout, backgroundStarted+c.shortID())

	waitErr := cmd.Wait()
	c.State = StateStopped
	if cmd.ProcessState != nil {
		exitCode := cmd.ProcessState.ExitCode()
		c.ExitCode = &exitCode
	}

	saveErr := c.save(filepath.Join(dataDir, "state"))
	if waitErr != nil {
		reportCleanup(saveErr)
		if _, ok := waitErr.(*exec.ExitError); ok {
			return waitErr
		}
		return failf("wait for container %q: %w", c.Name, waitErr)
	}
	return saveErr
}

func (c *Container) save(dir string) error {
	data, err := json.Marshal(c)
	if err != nil {
		return failf("encode metadata for %q: %w", c.Name, err)
	}

	if err := os.MkdirAll(dir, 0o700); err != nil {
		return failf("create container metadata directory: %w", err)
	}

	file, err := os.CreateTemp(dir, ".state-")
	if err != nil {
		return failf("create metadata file for %q: %w", c.Name, err)
	}
	defer os.Remove(file.Name())

	_, writeErr := file.Write(data)
	closeErr := file.Close()
	if writeErr != nil {
		return failf("write metadata for %q: %w", c.Name, writeErr)
	}

	if closeErr != nil {
		return failf("close metadata for %q: %w", c.Name, closeErr)
	}

	path := filepath.Join(dir, c.ID+".json")
	if c.State == StateStopped {
		// Replace only an existing record so a concurrent delete stays deleted.
		err = unix.Renameat2(unix.AT_FDCWD, file.Name(), unix.AT_FDCWD, path, unix.RENAME_EXCHANGE)
		if os.IsNotExist(err) {
			return nil
		}
	} else {
		err = os.Rename(file.Name(), path)
	}
	if err != nil {
		return failf("publish metadata for %q: %w", c.Name, err)
	}

	return nil
}

func (c *Container) childArgs() []string {
	return append([]string{"child", "--report-pid", c.Rootfs, c.Dir}, c.Cmd...)
}
