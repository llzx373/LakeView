import { useCallback, useEffect, useState } from 'react';
import { useLakeview } from './api';
import { useTheme } from './theme/ThemeProvider';
import { isRuntimeCluster } from './resources';
import { getAssetFromSearch, getFederationFromSearch, getPageFromSearch, getPipelineFromSearch, withAssetInUrl, withFederationInUrl, withPageInUrl, withPipelineInUrl } from './pageNavigation';
import type { ToastTone } from './toastAccessibility';
import type { PageKey, PipelineDraft, Service } from './types';
import { Header, StatusBar } from './components/Shell';
import Overview from './components/Overview';
import HeliosOverview from './themes/helios/Overview';
import { AssetsPage, InfrastructurePage, ObservabilityPage, PipelinesPage } from './components/Pages';
import PipelineBuilder from './components/PipelineBuilder';
import FederationPage from './components/federation/FederationPage';
import PageErrorBoundary from './components/PageErrorBoundary';
import { CommandPalette, OfflineNotice, ServiceDrawer, Toast } from './components/Overlays';

/** 页面显示名，用于错误边界说明「哪个工作区失败」。 */
const PAGE_LABELS: Record<PageKey, string> = {
  overview: '全域总览',
  pipelines: '数据链路',
  federation: '连接与联邦',
  assets: '湖仓资产',
  infrastructure: '计算与存储',
  observability: '运维观测',
};

export default function App() {
  const {
    snapshot,
    connection,
    lastUpdated,
    refresh,
    createPipeline,
    setPipelineStatus,
    setGeneratorConfig,
    setGeneratorScenario,
    setGeneratorFault,
    clearGeneratorFaults,
    previewFederationPlan,
    saveFederationPlan,
    deleteFederationPlan,
  } = useLakeview();
  const { theme } = useTheme();
  const [page, setPage] = useState<PageKey>(() => getPageFromSearch(window.location.search));
  const [commandOpen, setCommandOpen] = useState(false);
  const [builderOpen, setBuilderOpen] = useState(false);
  const [selectedService, setSelectedService] = useState<Service | null>(null);
  const [selectedPipelineId, setSelectedPipelineId] = useState<string | undefined>(() => getPipelineFromSearch(window.location.search));
  const [selectedFederationId, setSelectedFederationId] = useState<string | undefined>(() => getFederationFromSearch(window.location.search));
  const [selectedAssetId, setSelectedAssetId] = useState<string | undefined>(() => getAssetFromSearch(window.location.search));
  const [toast, setToast] = useState<{ title: string; detail: string; tone: ToastTone } | null>(null);
  const dismissToast = useCallback(() => setToast(null), []);

  const navigate = useCallback((next: PageKey) => {
    setPage(next);
    setSelectedService(null);
    if (getPageFromSearch(window.location.search) !== next) {
      window.history.pushState({ page: next }, '', withPageInUrl(next, window.location.href));
    }
    window.scrollTo({ top: 0, behavior: 'smooth' });
  }, []);

  const selectPipeline = useCallback((id?: string) => {
    setSelectedPipelineId(id);
    const current = `${window.location.pathname}${window.location.search}${window.location.hash}`;
    const next = withPipelineInUrl(id, window.location.href);
    if (next !== current) window.history.replaceState({ ...window.history.state, pipeline: id }, '', next);
  }, []);

  const selectFederation = useCallback((id?: string) => {
    setSelectedFederationId(id);
    const next = withFederationInUrl(id, window.location.href);
    window.history.replaceState({ ...window.history.state, federation: id }, '', next);
  }, []);

  const selectAsset = useCallback((id?: string) => {
    setSelectedAssetId(id);
    const current = `${window.location.pathname}${window.location.search}${window.location.hash}`;
    const next = withAssetInUrl(id, window.location.href);
    if (next !== current) window.history.replaceState({ ...window.history.state, asset: id }, '', next);
  }, []);

  const openAsset = useCallback((id: string) => {
    setSelectedAssetId(id);
    navigate('assets');
    window.history.replaceState({ page: 'assets', asset: id }, '', withAssetInUrl(id, window.location.href));
  }, [navigate]);

  const openPipeline = useCallback((id: string, destination: PageKey = 'pipelines') => {
    setSelectedPipelineId(id);
    navigate(destination);
    window.history.replaceState({ page: destination, pipeline: id }, '', withPipelineInUrl(id, window.location.href));
  }, [navigate]);

  useEffect(() => {
    const current = getPageFromSearch(window.location.search);
    window.history.replaceState({ page: current }, '', withPageInUrl(current, window.location.href));
    const handler = () => {
      setPage(getPageFromSearch(window.location.search));
      setSelectedPipelineId(getPipelineFromSearch(window.location.search));
      setSelectedFederationId(getFederationFromSearch(window.location.search));
      setSelectedAssetId(getAssetFromSearch(window.location.search));
      setSelectedService(null);
      window.scrollTo({ top: 0, behavior: 'auto' });
    };
    window.addEventListener('popstate', handler);
    return () => window.removeEventListener('popstate', handler);
  }, []);

  useEffect(() => {
    if (snapshot && selectedPipelineId && !snapshot.pipelines.some((pipeline) => pipeline.id === selectedPipelineId)) selectPipeline(undefined);
  }, [snapshot, selectedPipelineId, selectPipeline]);

  useEffect(() => {
    if (snapshot && selectedFederationId && !snapshot.federation.connections.some((connection) => connection.id === selectedFederationId)) selectFederation(undefined);
  }, [snapshot, selectedFederationId, selectFederation]);

  useEffect(() => {
    if (snapshot && selectedAssetId && !snapshot.assets.some((asset) => asset.id === selectedAssetId)) selectAsset(undefined);
  }, [snapshot, selectedAssetId, selectAsset]);

  useEffect(() => {
    const handler = (event: KeyboardEvent) => {
      if ((event.ctrlKey || event.metaKey) && event.key.toLowerCase() === 'k') {
        event.preventDefault();
        setCommandOpen((open) => !open);
      }
    };
    window.addEventListener('keydown', handler);
    return () => window.removeEventListener('keydown', handler);
  }, []);

  const launchPipeline = async (draft: PipelineDraft) => {
    await createPipeline(draft);
    setBuilderOpen(false);
    setToast({ title: '链路已创建', detail: `${draft.name} · ${draft.source} → ${draft.target} · 并行度 ${draft.parallelism} · 可在「数据链路 · 部署版本」查看版本与回滚证据（创建不等于部署）`, tone: 'success' });
    navigate('pipelines');
  };

  const changeStatus = async (id: string, action: 'pause' | 'resume') => {
    try {
      await setPipelineStatus(id, action);
      setToast({ title: action === 'pause' ? '链路已安全暂停' : '链路已恢复运行', detail: `控制指令 ${action.toUpperCase()} 已应用 · 状态快照已刷新`, tone: 'success' });
    } catch (reason) {
      setToast({ title: '控制指令未执行', detail: reason instanceof Error ? reason.message : '请检查控制面连接', tone: 'error' });
    }
  };

  const savePlan = async (draft: Parameters<typeof saveFederationPlan>[0]) => {
    await saveFederationPlan(draft);
    setToast({ title: '待执行方案已保存', detail: `${draft.name} · 未访问外部系统，可在方案清单中删除`, tone: 'success' });
  };

  const deletePlan = async (id: string) => {
    try {
      await deleteFederationPlan(id);
      setToast({ title: '本地接入方案已删除', detail: '未对外部系统执行任何操作', tone: 'success' });
    } catch (reason) {
      setToast({ title: '方案未删除', detail: reason instanceof Error ? reason.message : '请检查控制面连接', tone: 'error' });
      throw reason;
    }
  };

  return <div className={`app-shell theme-${theme}`}>
    <div className="ambient-field"><i /><i /><i /></div>
    <Header page={page} onNavigate={navigate} onCommand={() => setCommandOpen(true)} connection={connection} events={snapshot?.events ?? []} />
    <OfflineNotice connection={connection} hasSnapshot={Boolean(snapshot)} onRetry={() => void refresh()} />
    <main className="workspace" key={page}>
      {!snapshot && <section className="data-gateway-state" role="status">
        <span className="live-dot" />
        <h1>{connection === 'offline' ? '无法连接统一数据接口' : '正在接入性能数据流'}</h1>
        <p>{connection === 'offline' ? '未加载任何本地模拟数据。请启动 Go 控制面后重试。' : 'GET /api/v1/overview · SSE /api/v1/stream'}</p>
        {connection === 'offline' && <button className="secondary-action" onClick={() => void refresh()}>重新连接</button>}
      </section>}
      {/* 页面级错误边界：任何单个页面组件抛错都不得让整个工作区变成空白。
          以 page 作为 key，切换页面会重置边界状态。 */}
      <PageErrorBoundary key={page} label={PAGE_LABELS[page]}>
        {snapshot && page === 'overview' && (theme === 'helios'
          ? <HeliosOverview snapshot={snapshot} onCreate={() => setBuilderOpen(true)} onNavigate={navigate} onPipeline={openPipeline} />
          : <Overview snapshot={snapshot} onCreate={() => setBuilderOpen(true)} onService={setSelectedService} onNavigate={navigate} />)}
        {snapshot && page === 'pipelines' && <PipelinesPage snapshot={snapshot} selectedPipelineId={selectedPipelineId} onSelectPipeline={selectPipeline} onShowEvents={(id) => openPipeline(id, 'observability')} onCreate={() => setBuilderOpen(true)} onStatus={changeStatus} />}
        {snapshot && page === 'federation' && <FederationPage workspace={snapshot.federation} selectedConnectionId={selectedFederationId} onSelectConnection={selectFederation} onPreviewPlan={previewFederationPlan} onSavePlan={savePlan} onDeletePlan={deletePlan} />}
        {snapshot && page === 'assets' && <AssetsPage snapshot={snapshot} selectedAssetId={selectedAssetId} onSelectAsset={selectAsset} onRefresh={() => void refresh()} />}
        {snapshot && page === 'infrastructure' && <InfrastructurePage snapshot={snapshot} onService={setSelectedService} onRefresh={() => void refresh()} />}
        {snapshot && page === 'observability' && <ObservabilityPage snapshot={snapshot} selectedPipelineId={selectedPipelineId} onSelectPipeline={selectPipeline} onShowPipeline={(id) => openPipeline(id, 'pipelines')} onGeneratorConfig={setGeneratorConfig} onGeneratorScenario={setGeneratorScenario} onGeneratorFault={setGeneratorFault} onClearGeneratorFaults={clearGeneratorFaults} />}
      </PageErrorBoundary>
    </main>
    <StatusBar connection={connection} runtime={snapshot?.runtime ?? 'WAITING FOR UNIFIED API'} lastUpdated={lastUpdated} onCommand={() => setCommandOpen(true)} />
    {commandOpen && snapshot && <CommandPalette snapshot={snapshot} onClose={() => setCommandOpen(false)} onNavigate={navigate} onPipeline={openPipeline} onAsset={openAsset} onService={setSelectedService} />}
    {builderOpen && <PipelineBuilder onClose={() => setBuilderOpen(false)} onSubmit={launchPipeline} />}
    {selectedService && (theme === 'eclipse' || isRuntimeCluster(selectedService)) && <ServiceDrawer service={selectedService} onClose={() => setSelectedService(null)} onNavigate={navigate} />}
    {toast && <Toast title={toast.title} detail={toast.detail} tone={toast.tone} onClose={dismissToast} />}
  </div>;
}
