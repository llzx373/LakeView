#!/usr/bin/env bash
set -euo pipefail
export MSYS_NO_PATHCONV=1
PODMAN="${PODMAN_BIN:-podman}"
for name in lakeview-console lakeview-iceberg-writer lakeview-flink-taskmanager-2 lakeview-flink-taskmanager-1 lakeview-flink-jobmanager lakeview-starrocks-be3 lakeview-starrocks-be2 lakeview-starrocks-be1 lakeview-starrocks-fe lakeview-iceberg-rest lakeview-rustfs-4 lakeview-rustfs-3 lakeview-rustfs-2 lakeview-rustfs-1; do
  if "$PODMAN" container exists "$name"; then "$PODMAN" stop "$name" >/dev/null; echo "Stopped $name"; fi
done
echo 'Containers and persistent volumes are preserved.'
