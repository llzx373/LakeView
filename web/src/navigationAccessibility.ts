export function getNavScrollOptions(compact: boolean, reducedMotion: boolean): ScrollIntoViewOptions | null {
  if (!compact) return null;
  return { block: 'nearest', inline: 'nearest', behavior: reducedMotion ? 'auto' : 'smooth' };
}
