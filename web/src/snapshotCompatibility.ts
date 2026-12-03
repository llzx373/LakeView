import type { Snapshot } from './types';

export function normalizeSnapshot(snapshot: Snapshot): Snapshot {
  const federation = snapshot.federation;
  if (!federation || !Array.isArray(federation.connections) || !Array.isArray(federation.plans)) {
    return { ...snapshot, federation: { connections: [], plans: [] } };
  }
  return {
    ...snapshot,
    federation: {
      connections: federation.connections.map((connection) => ({
        ...connection,
        capabilities: connection.capabilities ?? [],
        health: connection.health ?? [],
        mappings: connection.mappings ?? [],
        query: connection.query ? { ...connection.query, stages: connection.query.stages ?? [] } : undefined,
      })),
      plans: federation.plans.map((plan) => ({ ...plan, steps: plan.steps ?? [], warnings: plan.warnings ?? [] })),
    },
  };
}
