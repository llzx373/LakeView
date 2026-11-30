CREATE EXTERNAL CATALOG lakeview_iceberg
COMMENT 'LakeView Apache Iceberg on RustFS'
PROPERTIES (
  'type' = 'iceberg',
  'iceberg.catalog.type' = 'rest',
  'iceberg.catalog.uri' = 'http://iceberg-rest:8181',
  'iceberg.catalog.warehouse' = 's3://warehouse/lakeview',
  'aws.s3.access_key' = 'lakeview',
  'aws.s3.secret_key' = 'lakeview-secret',
  'aws.s3.endpoint' = 'http://rustfs:9000',
  'aws.s3.enable_path_style_access' = 'true',
  'aws.s3.region' = 'us-east-1'
);
