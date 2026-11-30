ARG FLINK_IMAGE=docker.io/flink:2.3.0-scala_2.12-java21
FROM ${FLINK_IMAGE}
USER root
ARG ICEBERG_VERSION=1.12.0
ARG HADOOP_VERSION=3.4.2
RUN curl -fsSL --retry 4 --connect-timeout 15 --max-time 300 "https://repo.maven.apache.org/maven2/org/apache/iceberg/iceberg-flink-runtime-2.3/${ICEBERG_VERSION}/iceberg-flink-runtime-2.3-${ICEBERG_VERSION}.jar" -o /opt/flink/lib/iceberg-flink-runtime.jar \
 && curl -fsSL --retry 4 --connect-timeout 15 --max-time 300 "https://repo.maven.apache.org/maven2/org/apache/iceberg/iceberg-aws-bundle/${ICEBERG_VERSION}/iceberg-aws-bundle-${ICEBERG_VERSION}.jar" -o /opt/flink/lib/iceberg-aws-bundle.jar \
 && curl -fsSL --retry 4 --connect-timeout 15 --max-time 300 "https://repo.maven.apache.org/maven2/org/apache/hadoop/hadoop-client-api/${HADOOP_VERSION}/hadoop-client-api-${HADOOP_VERSION}.jar" -o /opt/flink/lib/hadoop-client-api.jar \
 && curl -fsSL --retry 4 --connect-timeout 15 --max-time 300 "https://repo.maven.apache.org/maven2/org/apache/hadoop/hadoop-client-runtime/${HADOOP_VERSION}/hadoop-client-runtime-${HADOOP_VERSION}.jar" -o /opt/flink/lib/hadoop-client-runtime.jar \
 && mkdir -p /opt/lakeview /tmp/flink-checkpoints \
 && chown -R flink:flink /opt/lakeview /tmp/flink-checkpoints
COPY --chown=flink:flink iceberg-job.sql /opt/lakeview/iceberg-job.sql
COPY --chown=flink:flink submit-job.sh /opt/lakeview/submit-job.sh
RUN chmod +x /opt/lakeview/submit-job.sh
USER flink
