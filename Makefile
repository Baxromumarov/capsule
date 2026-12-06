.PHONY: build gen-root-dir clean

build:
	go build -o capsule .

gen-root-dir:
	mkdir -p alpine
	id=$$(podman create docker.io/library/alpine:latest) && \
	podman export $$id | tar -C alpine -xf - ; \
	podman rm $$id

clean:
	rm -rf capsule alpine
