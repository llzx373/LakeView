#!/usr/bin/env bash
set -euo pipefail

until curl -fsS --max-time 2 http://jobmanager:8081/config >/dev/null; do
  echo "Waiting for Flink JobManager..."
  sleep 2
done
until curl -fsS --max-time 2 http://iceberg-rest:8181/v1/config >/dev/null; do
  echo "Waiting for Iceberg REST Catalog..."
  sleep 2
done

/opt/flink/bin/sql-client.sh embedded -f /opt/lakeview/iceberg-job.sql
