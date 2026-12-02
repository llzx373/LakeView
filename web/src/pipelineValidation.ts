export function getPipelineNameError(name: string) {
  return name.trim() ? '' : '请为同步链路命名';
}
