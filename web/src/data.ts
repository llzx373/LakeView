import type { Snapshot } from './types';

const wave = (base: number, amplitude: number, count: number, phase = 0) =>
  Array.from({ length: count }, (_, i) =>
    Math.round((base + Math.sin(i * 0.37 + phase) * amplitude + Math.cos(i * 0.13) * amplitude * 0.45) * 10) / 10,
  );

export const demoSnapshot: Snapshot = {
  timestamp: new Date().toISOString(),
  mode: 'simulation',
  runtime: 'INTERACTIVE SIMULATION',
  metrics: [
    { id: 'throughput', label: '实时摄取吞吐', value: '128.46', unit: 'K evt/s', delta: '+12.8%', trend: 'up', hint: '较上一小时' },
    { id: 'latency', label: '端到端延迟 P95', value: '238', unit: 'ms', delta: '-18.2%', trend: 'down', hint: '过去 15 分钟' },
    { id: 'storage', label: '湖仓数据总量', value: '2.84', unit: 'PB', delta: '+64.2 TB', trend: 'up', hint: '本月净增长' },
    { id: 'jobs', label: '活跃同步链路', value: '42', unit: '/ 45', delta: '99.99%', trend: 'neutral', hint: '链路可用性' },
  ],
  throughputSeries: wave(82, 18, 48),
  latencySeries: wave(238, 34, 48, 1.5),
  services: [
    { id: 'flink', kind: 'cluster', name: 'Apache Flink', role: 'STREAM COMPUTE', status: 'healthy', version: '2.3.0', nodes: 3, healthyNodes: 3, cpu: 46, memory: 62, latency: 42, description: '实时计算引擎 · Exactly-once 状态一致性', endpoint: 'jobmanager:8081', url: 'http://localhost:8081' },
    { id: 'starrocks', kind: 'cluster', name: 'StarRocks', role: 'REALTIME OLAP', status: 'healthy', version: '4.0', nodes: 4, healthyNodes: 4, cpu: 38, memory: 54, latency: 18, description: '实时分析引擎 · 3 BE + 1 FE', endpoint: 'frontend:9030', url: 'http://localhost:8030' },
    { id: 'rustfs', kind: 'cluster', name: 'RustFS', role: 'OBJECT STORAGE', status: 'healthy', version: '1.0.0', nodes: 4, healthyNodes: 4, cpu: 24, memory: 31, latency: 8, description: 'S3 兼容对象存储 · 分布式 Erasure Coding', endpoint: 's3:9000', url: 'http://localhost:19001' },
    { id: 'iceberg', kind: 'definition', name: 'Apache Iceberg', role: 'OPEN TABLE FORMAT', status: 'healthy', version: '1.12', nodes: 1, healthyNodes: 1, cpu: 18, memory: 22, latency: 126, description: '开放表格式 · ACID / Schema Evolution', endpoint: 'catalog:8181' },
  ],
  pipelines: [
    { id: 'pl-orders', name: '交易订单实时入湖', source: 'PostgreSQL', target: 'Iceberg / orders', status: 'running', throughput: 42860, latency: 184, parallelism: 8, checkpoint: '12 秒前', updatedAt: new Date().toISOString() },
    { id: 'pl-events', name: '用户行为流式同步', source: 'Kafka', target: 'Iceberg / events', status: 'running', throughput: 68420, latency: 216, parallelism: 12, checkpoint: '8 秒前', updatedAt: new Date().toISOString() },
    { id: 'pl-inventory', name: '库存变更镜像', source: 'MySQL', target: 'StarRocks / inventory', status: 'running', throughput: 12840, latency: 302, parallelism: 4, checkpoint: '21 秒前', updatedAt: new Date().toISOString() },
    { id: 'pl-payment', name: '支付清结算宽表', source: 'Kafka', target: 'StarRocks / payment', status: 'running', throughput: 8640, latency: 196, parallelism: 6, checkpoint: '16 秒前', updatedAt: new Date().toISOString() },
    { id: 'pl-archive', name: '历史订单归档', source: 'Oracle', target: 'Iceberg / archive', status: 'paused', throughput: 0, latency: 0, parallelism: 2, checkpoint: '2 小时前', updatedAt: new Date().toISOString() },
  ],
  assets: [
    { id: 'orders', name: 'fact_orders', namespace: 'lakeview.ods', format: 'ICEBERG v2', rows: '18.42 亿', size: '428.6 TB', snapshots: 1284, freshness: '4 秒前', owner: '交易数据域', quality: 99.8 },
    { id: 'events', name: 'user_events', namespace: 'lakeview.dwd', format: 'ICEBERG v2', rows: '96.18 亿', size: '816.2 TB', snapshots: 3286, freshness: '2 秒前', owner: '用户增长域', quality: 99.9 },
    { id: 'inventory', name: 'inventory_snapshot', namespace: 'lakeview.dwd', format: 'ICEBERG v2', rows: '2.86 亿', size: '48.3 TB', snapshots: 846, freshness: '12 秒前', owner: '供应链域', quality: 99.6 },
    { id: 'payment', name: 'payment_wide', namespace: 'lakeview.dws', format: 'ICEBERG v2', rows: '12.68 亿', size: '286.4 TB', snapshots: 1642, freshness: '7 秒前', owner: '财务数据域', quality: 99.7 },
    { id: 'customer', name: 'customer_360', namespace: 'lakeview.ads', format: 'ICEBERG v2', rows: '8,426 万', size: '18.9 TB', snapshots: 426, freshness: '36 秒前', owner: '客户数据域', quality: 99.9 },
  ],
  events: [
    { id: 'e1', time: '10:28:46', type: 'commit', title: 'Iceberg 快照已提交', detail: 'fact_orders · snapshot 841902761' },
    { id: 'e2', time: '10:28:42', type: 'checkpoint', title: 'Checkpoint 完成', detail: '用户行为流式同步 · 68.4 MB · 1.8s' },
    { id: 'e3', time: '10:28:38', type: 'query', title: 'StarRocks 查询加速', detail: 'payment_wide · 18ms · 命中物化视图' },
    { id: 'e4', time: '10:28:31', type: 'schema', title: 'Schema 演进已应用', detail: 'customer_360 · ADD COLUMN membership_tier' },
    { id: 'e5', time: '10:28:24', type: 'system', title: 'RustFS 分片校验通过', detail: '4 / 4 节点 · 128 / 128 数据块' },
  ],
};
