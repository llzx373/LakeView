import { useEffect, useMemo, useState } from 'react';
import type { Service, Snapshot } from './types';
import { getPlanetIO, mergeTelemetrySample } from './telemetry';
import type { PlanetIOSample } from './telemetry';

const maximumSamples = 150;

export default function usePlanetTelemetry(snapshot: Snapshot, services: Service[]) {
  const current = useMemo(() => getPlanetIO(snapshot.pipelines, services, snapshot.timestamp), [snapshot.pipelines, snapshot.timestamp, services]);
  const [history, setHistory] = useState<Record<string, PlanetIOSample[]>>({});

  useEffect(() => {
    setHistory((previous) => {
      const next: Record<string, PlanetIOSample[]> = {};
      current.forEach((planet) => {
        next[planet.id] = mergeTelemetrySample(previous[planet.id] ?? [], {
          timestamp: planet.timestamp,
          read: planet.read,
          write: planet.write,
        }, maximumSamples);
      });
      return next;
    });
  }, [current]);

  return { current, history };
}
