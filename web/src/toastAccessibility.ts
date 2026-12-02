export type ToastTone = 'success' | 'error' | 'info';

export function getToastRole(tone: ToastTone) {
  return tone === 'error' ? 'alert' : 'status';
}

export function getToastLiveMode(tone: ToastTone) {
  return tone === 'error' ? 'assertive' : 'polite';
}

export function getToastTimeout(tone: ToastTone) {
  return tone === 'error' ? null : 8000;
}
