# Capsule

Capsule is a small rootless Linux container runtime written in Go. It runs a command as PID 1 in its own namespaces and uses an OverlayFS layer so changes made inside the container are discarded on exit.

## Build and run

Use a Linux host with user namespaces and rootless OverlayFS support. The build requires Go 1.27 or later. Capsule uses `tar` and `cp` to prepare images and stores them under `~/.local/share/capsule/storage`.

```sh
make build
./capsule run nginx
./capsule run --memory=64m alpine /bin/sh
```

Place Capsule flags before the image name. Capsule uses the image's entrypoint and default arguments when you omit the command. An explicit command after the image name replaces that default.

Running an image's default command uses `unshare` with subordinate UID and GID ranges configured for your user, so services such as nginx can switch to their worker accounts.

Capsule reports startup failures on stderr with the Go file and line in the build you are running, the failed operation, and its cause. Once the container command runs, its exit status passes through to the shell.

Run `./capsule ps` to see running and stopped containers with their short IDs, names, and host PIDs. Capsule keeps the status records after the containers exit.

Run `./capsule delete <id>` to remove a stopped container and its files. Use the short ID from `capsule ps` or the full ID.

## Resource limits

Capsule supports `--memory`, `--memory-swap`, `--cpus`, `--cpu-shares`, `--cpuset-cpus`, and `--pids-limit`. Explicit limits require cgroup v2 and the corresponding delegated controllers. Capsule requests delegation automatically through the systemd user manager. If a requested limit cannot be applied, startup fails.
