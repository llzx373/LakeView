SET 'execution.runtime-mode' = 'streaming';
SET 'execution.checkpointing.interval' = '10s';
SET 'pipeline.name' = 'LakeView Orders to Iceberg';

CREATE CATALOG lakeview_catalog WITH (
  'type' = 'iceberg',
  'catalog-type' = 'rest',
  'uri' = 'http://iceberg-rest:8181',
  'warehouse' = 's3://warehouse/lakeview',
  'io-impl' = 'org.apache.iceberg.aws.s3.S3FileIO',
  's3.endpoint' = 'http://rustfs:9000',
  's3.path-style-access' = 'true',
  's3.access-key-id' = 'lakeview',
  's3.secret-access-key' = 'lakeview-secret',
  's3.region' = 'us-east-1'
);

CREATE DATABASE IF NOT EXISTS lakeview_catalog.lakeview;

CREATE TABLE IF NOT EXISTS lakeview_catalog.lakeview.orders (
  order_id BIGINT,
  customer_id INT,
  amount DECIMAL(10, 2),
  order_status STRING,
  event_time TIMESTAMP_LTZ(3)
) PARTITIONED BY (order_status);

CREATE TEMPORARY TABLE orders_source (
  order_id BIGINT,
  customer_id INT,
  amount DECIMAL(10, 2),
  order_status AS CASE MOD(order_id, 4)
    WHEN 0 THEN 'PAID'
    WHEN 1 THEN 'CREATED'
    WHEN 2 THEN 'SHIPPED'
    ELSE 'CANCELLED'
  END,
  event_time AS PROCTIME()
) WITH (
  'connector' = 'datagen',
  'rows-per-second' = '25',
  'fields.order_id.kind' = 'random',
  'fields.order_id.min' = '1',
  'fields.order_id.max' = '100000000',
  'fields.customer_id.kind' = 'random',
  'fields.customer_id.min' = '1000',
  'fields.customer_id.max' = '999999',
  'fields.amount.kind' = 'random',
  'fields.amount.min' = '10',
  'fields.amount.max' = '2000'
);

INSERT INTO lakeview_catalog.lakeview.orders
SELECT order_id, customer_id, amount, order_status, event_time
FROM orders_source;
