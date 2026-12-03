import { Component, type ErrorInfo, type ReactNode } from 'react';

export default class PageErrorBoundary extends Component<{ children: ReactNode }, { error: Error | null }> {
  state: { error: Error | null } = { error: null };

  static getDerivedStateFromError(error: Error) {
    return { error };
  }

  componentDidCatch(error: Error, info: ErrorInfo) {
    console.error('LakeView workspace render failed', error, info.componentStack);
  }

  render() {
    if (this.state.error) {
      return <section className="data-gateway-state page-render-error" role="alert"><h1>工作区未能完成渲染</h1><p>{this.state.error.message}</p><button className="secondary-action" onClick={() => this.setState({ error: null })}>重新尝试</button></section>;
    }
    return this.props.children;
  }
}
