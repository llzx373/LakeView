export function getSolarStatusCount(generated: boolean, paused: boolean, alertCount: number) {
  return Number(generated) + Number(paused) + Number(alertCount > 0);
}
