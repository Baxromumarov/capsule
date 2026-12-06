# Capsule

Capsule is a small rootless Linux container runtime written in Go. It runs a command as PID 1 in its own namespaces and uses an OverlayFS layer so changes made inside the container are discarded on exit.

## Build and run

Use a Linux host with user namespaces and rootless OverlayFS support. The build requires Go 1.27 or later. Capsule uses `tar` and `cp` to prepare images and stores them under `~/.local/share/capsule/storage`.

```sh
make build
./capsule run nginx
./capsule ps
./capsule logs <id>
./capsule exec <id> /bin/sh
./capsule delete <id>
```

Place Capsule flags before the image name. Capsule runs the command in the background and uses the image default when you omit the command.

An untagged image name uses the `:alpine` tag. Use an explicit tag for images that publish a different variant, such as `redis:latest`.

Running an image's default command uses `unshare` with subordinate UID and GID ranges configured for your user. `exec` uses `nsenter` to run a command in a running container's namespaces and filesystem.

`ps` and `list` display saved status records. `logs` prints the app's saved stdout and stderr. `delete` force-stops the container and removes its files, log, and status record. Use the short ID from `ps` or the full ID.

## Resource limits

Capsule supports `--memory`, `--memory-swap`, `--cpus`, `--cpu-shares`, `--cpuset-cpus`, and `--pids-limit`. Explicit limits require cgroup v2 and the corresponding delegated controllers. Capsule requests delegation automatically through the systemd user manager. If a requested limit cannot be applied, startup fails.
