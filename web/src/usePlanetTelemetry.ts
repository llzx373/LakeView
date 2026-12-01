import { useEffect, useMemo, useRef, useState } from 'react';
import type { Service, Snapshot } from './types';
import { getPlanetIO } from './telemetry';
import type { PlanetIOSample } from './telemetry';

const maximumSamples = 150;

export default function usePlanetTelemetry(snapshot: Snapshot, services: Service[], sessionKey = 'live') {
  const current = useMemo(() => getPlanetIO(snapshot.pipelines, services, snapshot.timestamp), [snapshot.pipelines, snapshot.timestamp, services]);
  const [history, setHistory] = useState<Record<string, PlanetIOSample[]>>({});
  const lastTimestamp = useRef<string | null>(null);
  const lastSession = useRef(sessionKey);

  useEffect(() => {
    if (lastSession.current !== sessionKey) {
      lastSession.current = sessionKey;
      lastTimestamp.current = snapshot.timestamp;
      setHistory(Object.fromEntries(current.map((planet) => [planet.id, [{ timestamp: planet.timestamp, read: planet.read, write: planet.write }]])));
      return;
    }
    if (lastTimestamp.current) {
      const previousTime = Date.parse(lastTimestamp.current);
      const currentTime = Date.parse(snapshot.timestamp);
      if (lastTimestamp.current === snapshot.timestamp || (Number.isFinite(previousTime) && Number.isFinite(currentTime) && currentTime <= previousTime)) return;
    }
    lastTimestamp.current = snapshot.timestamp;
    setHistory((previous) => {
      const next: Record<string, PlanetIOSample[]> = {};
      current.forEach((planet) => {
        next[planet.id] = [...(previous[planet.id] ?? []), { timestamp: planet.timestamp, read: planet.read, write: planet.write }].slice(-maximumSamples);
      });
      return next;
    });
  }, [current, snapshot.timestamp, sessionKey]);

  return { current, history };
}
