export const cameraHomeDurationMs = 1300;
export const logoHomeDurationMs = 220;

export function animationProgress(startedAt: number, durationMs: number, now: number) {
  if (durationMs <= 0) return 1;
  return Math.min(1, Math.max(0, (now - startedAt) / durationMs));
}

export function cameraEase(progress: number, home: boolean) {
  if (home) return 1 - Math.pow(1 - progress, 3);
  return progress < .5 ? 4 * progress * progress * progress : 1 - Math.pow(-2 * progress + 2, 3) / 2;
}

export function returningLogoSize(from: number, to: number, startedAt: number, durationMs: number, now: number) {
  const progress = animationProgress(startedAt, durationMs, now);
  return from + (to - from) * (1 - Math.pow(1 - progress, 3));
}

export function minimumArcOffset(start: number, end: number, direction: number, minimumArc: number) {
  const delta = Math.atan2(Math.sin(end - start), Math.cos(end - start));
  if (Math.abs(delta) >= minimumArc) return 0;
  return start + direction * minimumArc - end;
}

export function cameraTheta(start: number, end: number, progress: number, arcOffset: number) {
  if (progress <= 0) return start;
  if (progress >= 1) return end;
  return start + (end - start) * progress + Math.sin(Math.PI * progress) * arcOffset;
}
