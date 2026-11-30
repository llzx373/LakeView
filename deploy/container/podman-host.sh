#!/bin/sh
exec podman --remote --url "${CONTAINER_HOST:-unix:///run/podman/podman.sock}" "$@"
