import { Component, type ErrorInfo, type ReactNode } from 'react';

/**
 * 页面级错误边界。
 *
 * 任何页面内的单个组件抛错都不应该让整个工作区变成空白：这里接住错误，
 * 展示可读的失败原因与重试入口，并保留导航与其他页面的可用性。
 * 传入 `label` 时说明是哪个工作区失败；`onReset` 可用于清理页面本地状态。
 */
export default class PageErrorBoundary extends Component<
  { children: ReactNode; label?: string; onReset?: () => void },
  { error: Error | null }
> {
  state: { error: Error | null } = { error: null };

  static getDerivedStateFromError(error: Error) {
    return { error };
  }

  componentDidCatch(error: Error, info: ErrorInfo) {
    console.error('LakeView workspace render failed', error, info.componentStack);
  }

  private retry = () => {
    this.setState({ error: null });
    this.props.onReset?.();
  };

  render() {
    if (this.state.error) {
      return (
        <section className="data-gateway-state page-render-error" role="alert">
          <h1>{this.props.label ? `${this.props.label}未能完成渲染` : '工作区未能完成渲染'}</h1>
          <p>{this.state.error.message || '渲染过程中出现未预期错误'}</p>
          <p className="page-render-error-hint">其余页面仍然可用；如果问题持续出现，请查看浏览器控制台中的错误堆栈。</p>
          <button className="secondary-action" onClick={this.retry}>重新尝试</button>
        </section>
      );
    }
    return this.props.children;
  }
}
