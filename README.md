# Capsule

Capsule is a small rootless Linux container runtime written in Go. It runs a command as PID 1 in its own namespaces and uses an OverlayFS layer so changes made inside the container are discarded on exit.

## Build and run

Use a Linux host with user namespaces and rootless OverlayFS support. The build requires Go 1.27 or later. The root filesystem target uses Podman and tar to unpack Alpine into `container-rootfs/`.

```sh
make build
make gen-root-dir
./capsule run --memory=64m container-rootfs /bin/sh
```

Place Capsule flags before the root filesystem path. Everything after that path is the container command and its arguments.

## Resource limits

Capsule supports `--memory`, `--memory-swap`, `--cpus`, `--cpu-shares`, `--cpuset-cpus`, and `--pids-limit`. Explicit limits require cgroup v2 and the corresponding delegated controllers. Capsule requests delegation automatically through the systemd user manager. If a requested limit cannot be applied, startup fails.
