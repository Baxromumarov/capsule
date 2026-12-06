.PHONY: build gen-root-dir clean

build:
	go build -o capsule .

gen-root-dir: SHELL := /bin/bash
gen-root-dir: .SHELLFLAGS := -eu -o pipefail -c
gen-root-dir:
	mkdir -p alpine
	id=$$(podman create docker.io/library/alpine:latest); \
	trap 'podman rm "$$id" >&2' EXIT; \
	podman export "$$id" | tar -C alpine -xf -; \
	trap - EXIT; \
	podman rm "$$id"

clean:
	rm -rf capsule alpine
