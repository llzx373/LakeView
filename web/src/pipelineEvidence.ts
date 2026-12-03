import type { EventItem, Pipeline } from './types';

function normalized(value: string) {
  return value.trim().toLocaleLowerCase();
}

export function eventMatchesPipeline(event: EventItem, pipeline: Pipeline) {
  const haystack = normalized(`${event.title} ${event.detail} ${event.source}`);
  const targetAsset = pipeline.target.split(' / ')[1];
  const candidates = [pipeline.id, pipeline.name, pipeline.source, pipeline.target, targetAsset]
    .filter((value): value is string => Boolean(value && value.trim().length >= 3))
    .map(normalized);
  return candidates.some((candidate) => haystack.includes(candidate));
}

export function getPipelineEvidence(events: EventItem[], pipeline: Pipeline) {
  return events.filter((event) => eventMatchesPipeline(event, pipeline));
}
