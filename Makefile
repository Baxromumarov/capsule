.PHONY: build gen-root-dir clean

build:
	go build -o capsule .

gen-root-dir:
	mkdir -p container-rootfs
	id=$$(podman create docker.io/library/alpine:latest) && \
	podman export $$id | tar -C container-rootfs -xf - ; \
	podman rm $$id

clean:
	rm -rf capsule container-rootfs
