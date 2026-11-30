#!/usr/bin/env bash
set -euo pipefail
export MSYS_NO_PATHCONV=1

PODMAN="${PODMAN_BIN:-podman}"
REGISTRY="${IMAGE_REGISTRY:-docker.m.daocloud.io}"
NETWORK="lakeview-net"
RUSTFS_IMAGE="${REGISTRY}/rustfs/rustfs:1.0.0"
FLINK_BASE_IMAGE="${REGISTRY}/flink:2.3.0-scala_2.12-java21"
FLINK_IMAGE="localhost/lakeview-flink:2.3.0-iceberg1.12.0"
STARROCKS_FE_IMAGE="${REGISTRY}/starrocks/fe-ubuntu:4.0-latest"
STARROCKS_BE_IMAGE="${REGISTRY}/starrocks/be-ubuntu:4.0-latest"
ICEBERG_IMAGE="${REGISTRY}/apache/iceberg-rest-fixture:latest"
AWS_IMAGE="${REGISTRY}/amazon/aws-cli:2.31.31"
SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
BUILD_DIR="$SCRIPT_DIR"
if command -v cygpath >/dev/null 2>&1; then BUILD_DIR="$(cygpath -w "$SCRIPT_DIR")"; fi
PROJECT_DIR="$(cd "$SCRIPT_DIR/.." && pwd)"
if command -v cygpath >/dev/null 2>&1; then PROJECT_DIR="$(cygpath -w "$PROJECT_DIR")"; fi
ACCESS_KEY="lakeview"
SECRET_KEY="lakeview-secret"
S3_HOST_PORT="${S3_HOST_PORT:-19000}"
CONSOLE_HOST_PORT="${CONSOLE_HOST_PORT:-19001}"
LAKEVIEW_HOST_PORT="${LAKEVIEW_HOST_PORT:-18080}"
PODMAN_SOCKET="${PODMAN_SOCKET:-/run/user/1000/podman/podman.sock}"

exists() { "$PODMAN" container exists "$1"; }
ensure() {
  local name="$1"
  shift
  if exists "$name"; then
    echo "==> $name already exists"
    if [[ "$("$PODMAN" inspect --format '{{.State.Status}}' "$name")" != "running" ]]; then "$PODMAN" start "$name" >/dev/null; fi
  else
    "$PODMAN" run -d --name "$name" "$@" >/dev/null
  fi
  echo "==> $name ready"
}
wait_http() {
  local name="$1" url="$2" attempts="${3:-90}"
  echo "==> Waiting for $name"
  until curl -fsS --max-time 2 "$url" >/dev/null 2>&1; do
    attempts=$((attempts - 1))
    if (( attempts <= 0 )); then
      echo "Service $name did not become ready" >&2
      "$PODMAN" logs --tail 80 "$name" >&2 || true
      return 1
    fi
    sleep 2
  done
}

"$PODMAN" network exists "$NETWORK" || "$PODMAN" network create "$NETWORK" >/dev/null

for i in 1 2 3 4; do
  args=(--network "$NETWORK" --hostname "rustfs-node$i" --restart unless-stopped --memory 512m
    --volume "lakeview-rustfs-$i:/data"
    -e "RUSTFS_ACCESS_KEY=$ACCESS_KEY" -e "RUSTFS_SECRET_KEY=$SECRET_KEY"
    -e 'RUSTFS_VOLUMES=http://rustfs-node{1...4}:9000/data'
    -e 'RUSTFS_ADDRESS=:9000' -e 'RUSTFS_CONSOLE_ADDRESS=:9001' -e 'RUSTFS_CONSOLE_ENABLE=true'
    -e 'RUSTFS_OBS_LOGGER_LEVEL=error' -e 'RUSTFS_OBS_LOG_DIRECTORY=/data/logs')
  if [[ "$i" == "1" ]]; then
    args+=(--network-alias rustfs -p "${S3_HOST_PORT}:9000" -p "${CONSOLE_HOST_PORT}:9001")
  fi
  ensure "lakeview-rustfs-$i" "${args[@]}" "$RUSTFS_IMAGE"
done
wait_http lakeview-rustfs-1 "http://127.0.0.1:${S3_HOST_PORT}/health" 120

"$PODMAN" run --rm --network "$NETWORK" --entrypoint /bin/sh \
  -e "AWS_ACCESS_KEY_ID=$ACCESS_KEY" -e "AWS_SECRET_ACCESS_KEY=$SECRET_KEY" -e 'AWS_DEFAULT_REGION=us-east-1' \
  "$AWS_IMAGE" -c 'aws --endpoint-url http://rustfs:9000 s3api head-bucket --bucket warehouse >/dev/null 2>&1 || aws --endpoint-url http://rustfs:9000 s3 mb s3://warehouse'

ensure lakeview-iceberg-rest --network "$NETWORK" --hostname iceberg-rest --network-alias iceberg-rest \
  --restart unless-stopped --memory 640m -p 8181:8181 \
  -e "AWS_ACCESS_KEY_ID=$ACCESS_KEY" -e "AWS_SECRET_ACCESS_KEY=$SECRET_KEY" -e 'AWS_REGION=us-east-1' \
  -e 'CATALOG_WAREHOUSE=s3://warehouse/lakeview' -e 'CATALOG_IO__IMPL=org.apache.iceberg.aws.s3.S3FileIO' \
  -e 'CATALOG_S3_ENDPOINT=http://rustfs:9000' -e 'CATALOG_S3_PATH__STYLE__ACCESS=true' \
  -e 'CATALOG_S3_ACCESS__KEY__ID=lakeview' -e 'CATALOG_S3_SECRET__ACCESS__KEY=lakeview-secret' \
  -e 'CATALOG_S3_REGION=us-east-1' -e 'JAVA_TOOL_OPTIONS=-Xmx384m' "$ICEBERG_IMAGE"
wait_http lakeview-iceberg-rest http://127.0.0.1:8181/v1/config

echo "==> Building Flink + Iceberg runtime"
"$PODMAN" build --build-arg "FLINK_IMAGE=$FLINK_BASE_IMAGE" -f "$BUILD_DIR/flink/Dockerfile" -t "$FLINK_IMAGE" "$BUILD_DIR/flink"
FLINK_PROPERTIES=$'jobmanager.rpc.address: lakeview-flink-jobmanager\nrest.address: 0.0.0.0\ntaskmanager.numberOfTaskSlots: 2\ntaskmanager.memory.managed.fraction: 0.1\ntaskmanager.memory.jvm-metaspace.size: 512m\nparallelism.default: 2\njobmanager.memory.process.size: 768m\ntaskmanager.memory.process.size: 2048m\nstate.checkpoints.dir: file:///tmp/flink-checkpoints'
FLINK_CLIENT_PROPERTIES=$'jobmanager.rpc.address: lakeview-flink-jobmanager\nrest.address: lakeview-flink-jobmanager\nrest.port: 8081\nparallelism.default: 2\nstate.checkpoints.dir: file:///tmp/flink-checkpoints'
ensure lakeview-flink-jobmanager --network "$NETWORK" --hostname flink-jobmanager --network-alias jobmanager \
  --restart unless-stopped --memory 1000m -p 8081:8081 -e "FLINK_PROPERTIES=$FLINK_PROPERTIES" "$FLINK_IMAGE" jobmanager
wait_http lakeview-flink-jobmanager http://127.0.0.1:8081/config
for i in 1 2; do
  ensure "lakeview-flink-taskmanager-$i" --network "$NETWORK" --hostname "flink-taskmanager-$i" \
    --restart unless-stopped --memory 2300m --shm-size 256m -e "FLINK_PROPERTIES=$FLINK_PROPERTIES" "$FLINK_IMAGE" taskmanager
done
sleep 8
if ! exists lakeview-iceberg-writer; then
  "$PODMAN" run -d --name lakeview-iceberg-writer --network "$NETWORK" --restart no \
    -e "AWS_ACCESS_KEY_ID=$ACCESS_KEY" -e "AWS_SECRET_ACCESS_KEY=$SECRET_KEY" -e 'AWS_REGION=us-east-1' \
    -e "FLINK_PROPERTIES=$FLINK_CLIENT_PROPERTIES" -e 'AWS_EC2_METADATA_DISABLED=true' \
    "$FLINK_IMAGE" /opt/lakeview/submit-job.sh >/dev/null
fi
job_ready=0
for attempt in {1..60}; do
  if curl -fsS --max-time 2 http://127.0.0.1:8081/jobs/overview 2>/dev/null | grep -q '"state":"RUNNING"'; then job_ready=1; break; fi
  if [[ "$("$PODMAN" inspect --format '{{.State.Status}}' lakeview-iceberg-writer)" == "exited" ]] && (( attempt > 3 )); then break; fi
  sleep 2
done
if [[ "$job_ready" != "1" ]]; then
  echo 'Iceberg streaming job did not reach RUNNING' >&2
  "$PODMAN" logs lakeview-iceberg-writer >&2 || true
  exit 1
fi

echo "==> Starting StarRocks FE"
ensure lakeview-starrocks-fe --network "$NETWORK" --hostname starrocks-fe --network-alias starrocks-fe \
  --restart unless-stopped --memory 1280m --user root -p 8030:8030 -p 9030:9030 \
  --volume lakeview-starrocks-fe:/opt/starrocks/fe/meta \
  -e "AWS_ACCESS_KEY_ID=$ACCESS_KEY" -e "AWS_SECRET_ACCESS_KEY=$SECRET_KEY" -e 'AWS_REGION=us-east-1' \
  -e 'JAVA_TOOL_OPTIONS=-Xmx896m' "$STARROCKS_FE_IMAGE" bash /opt/starrocks/fe/bin/start_fe.sh --host_type FQDN
for attempt in {1..90}; do
  if "$PODMAN" exec lakeview-starrocks-fe mysql -h127.0.0.1 -P9030 -uroot -e 'SELECT 1' >/dev/null 2>&1; then break; fi
  if [[ "$attempt" == "90" ]]; then "$PODMAN" logs --tail 80 lakeview-starrocks-fe; exit 1; fi
  sleep 2
done
for i in 1 2 3; do
  args=(--network "$NETWORK" --hostname "starrocks-be$i" --restart unless-stopped --memory 900m --user root
    --volume "lakeview-starrocks-be$i:/opt/starrocks/be/storage"
    -e 'HOST_TYPE=FQDN' -e 'AWS_EC2_METADATA_DISABLED=true' -e "AWS_ACCESS_KEY_ID=$ACCESS_KEY"
    -e "AWS_SECRET_ACCESS_KEY=$SECRET_KEY" -e 'AWS_REGION=us-east-1')
  if [[ "$i" == "1" ]]; then args+=(-p 8040:8040); fi
  ensure "lakeview-starrocks-be$i" "${args[@]}" "$STARROCKS_BE_IMAGE" bash -c \
    "ulimit -n 65535; grep -q '^block_cache_enable' /opt/starrocks/be/conf/be.conf || printf '\nblock_cache_enable = true\nblock_cache_mem_size = 134217728\nblock_cache_disk_size = 536870912\n' >> /opt/starrocks/be/conf/be.conf; mysql --connect-timeout 2 -h starrocks-fe -P 9030 -u root -e 'ALTER SYSTEM ADD BACKEND \"starrocks-be$i:9050\";' || true; exec bash /opt/starrocks/be/bin/start_be.sh"
done

for attempt in {1..90}; do
  alive="$("$PODMAN" exec lakeview-starrocks-fe mysql -h127.0.0.1 -P9030 -uroot -N -e "SHOW BACKENDS;" 2>/dev/null | grep -c 'true' || true)"
  if [[ "$alive" -ge 3 ]]; then break; fi
  if [[ "$attempt" == "90" ]]; then echo 'StarRocks backends are not alive' >&2; exit 1; fi
  sleep 2
done
if ! "$PODMAN" exec lakeview-starrocks-fe mysql -h127.0.0.1 -P9030 -uroot -N -e 'SHOW CATALOGS' | grep -q lakeview_iceberg; then
  "$PODMAN" exec -i lakeview-starrocks-fe mysql -h127.0.0.1 -P9030 -uroot < "$SCRIPT_DIR/starrocks/init-catalog.sql"
fi
rows=0
for attempt in {1..60}; do
  "$PODMAN" exec lakeview-starrocks-fe mysql -h127.0.0.1 -P9030 -uroot -e 'REFRESH EXTERNAL TABLE lakeview_iceberg.lakeview.orders;' >/dev/null 2>&1 || true
  rows="$("$PODMAN" exec lakeview-starrocks-fe mysql -h127.0.0.1 -P9030 -uroot -N -e 'SELECT COUNT(*) FROM lakeview_iceberg.lakeview.orders;' 2>/dev/null || true)"
  if [[ "$rows" =~ ^[1-9][0-9]*$ ]]; then echo "==> End-to-end verified: $rows Iceberg rows visible in StarRocks"; break; fi
  if [[ "$attempt" == "60" ]]; then echo 'No Iceberg rows are visible through StarRocks' >&2; exit 1; fi
  sleep 2
done

echo "==> Building LakeView React + Go console"
"$PODMAN" build --build-arg "IMAGE_REGISTRY=$REGISTRY" -f "$PROJECT_DIR/Dockerfile" -t localhost/lakeview-console:2026.11 "$PROJECT_DIR"
ensure lakeview-console --network "$NETWORK" --restart unless-stopped --memory 256m --user root \
  -p "${LAKEVIEW_HOST_PORT}:8080" --volume "${PODMAN_SOCKET}:/run/podman/podman.sock" \
  -e 'CONTAINER_HOST=unix:///run/podman/podman.sock' -e 'FLINK_HEALTH_URL=http://jobmanager:8081/config' \
  -e 'STARROCKS_HEALTH_URL=http://starrocks-fe:8030' -e 'RUSTFS_HEALTH_URL=http://rustfs:9000/health' \
  -e 'ICEBERG_HEALTH_URL=http://iceberg-rest:8181/v1/config' \
  --health-cmd 'wget -q -O /dev/null http://127.0.0.1:8080/api/health || exit 1' \
  --health-interval 10s --health-start-period 5s localhost/lakeview-console:2026.11
wait_http lakeview-console "http://127.0.0.1:${LAKEVIEW_HOST_PORT}/api/health"

echo
echo "LakeView cluster is running:"
echo "  Console:    http://localhost:${LAKEVIEW_HOST_PORT}"
echo "  Flink:      http://localhost:8081"
echo "  StarRocks:  http://localhost:8030"
echo "  RustFS:     http://localhost:${CONSOLE_HOST_PORT}"
echo "  Iceberg:    http://localhost:8181/v1/config"
