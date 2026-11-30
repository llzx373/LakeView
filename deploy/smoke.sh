#!/usr/bin/env bash
set -euo pipefail
export MSYS_NO_PATHCONV=1
PODMAN="${PODMAN_BIN:-podman}"

printf '\n[1/5] Control plane\n'
curl -fsS "${LAKEVIEW_API_URL:-http://127.0.0.1:18080}/api/health"
printf '\n\n[2/5] Flink jobs\n'
curl -fsS http://127.0.0.1:8081/jobs/overview
printf '\n\n[3/5] Iceberg catalog\n'
curl -fsS http://127.0.0.1:8181/v1/config
printf '\n\n[4/5] StarRocks Iceberg query\n'
"$PODMAN" exec lakeview-starrocks-fe mysql -h127.0.0.1 -P9030 -uroot -e "SHOW CATALOGS; REFRESH EXTERNAL TABLE lakeview_iceberg.lakeview.orders; SELECT COUNT(*) AS iceberg_rows FROM lakeview_iceberg.lakeview.orders;"
printf '\n[5/5] RustFS objects\n'
"$PODMAN" run --rm --network lakeview-net --entrypoint /bin/sh \
  -e AWS_ACCESS_KEY_ID=lakeview -e AWS_SECRET_ACCESS_KEY=lakeview-secret -e AWS_DEFAULT_REGION=us-east-1 \
  docker.m.daocloud.io/amazon/aws-cli:2.31.31 \
  -c 'aws --endpoint-url http://rustfs:9000 s3 ls s3://warehouse/lakeview --recursive --summarize | tail -n 4'
