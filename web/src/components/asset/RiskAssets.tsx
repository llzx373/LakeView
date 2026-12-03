import { AlertTriangle, ExternalLink, RefreshCw, ShieldAlert } from 'lucide-react';
import type { DataState, EvidenceMeta, RiskAsset } from '../../types';
import { describeRiskLevel, describeRiskType, summarizeRiskAsset } from '../../usageCenter';
import { cx } from '../../utils';
import { DataStatePanel, EvidenceBadge, EvidenceDetail } from '../Evidence';

export interface RiskAssetsPanelProps {
  risks: RiskAsset[] | null;
  state: DataState;
  reason: string;
  evidence?: EvidenceMeta | null;
  riskOnly: boolean;
  onToggleRiskOnly: (value: boolean) => void;
  onOpenUsage: (assetId: string) => void;
  onRetry: () => void;
}

/**
 * 资产目录 · 风险资产区块（步骤 20，路线图 5.1.6）。
 *
 * 风险数据来自独立 GET /api/v1/usage/risk，与目录列表数据分离：
 *  - 未采集时只显示数据状态，绝不显示「0 个风险资产」；
 *  - 已采集则展示风险类型、等级、Owner 缺口、质量规则、最近读取与共享情况；
 *  - 每行可跳转到对应资产的使用与共享页签；
 *  - 「只看风险资产」筛选只在风险数据已采集时可用，避免把未采集当成没有风险。
 */
export function RiskAssetsPanel(props: RiskAssetsPanelProps) {
  const { risks, state, reason, evidence, riskOnly, onToggleRiskOnly, onOpenUsage, onRetry } = props;
  const items = Array.isArray(risks) ? risks : [];
  const collected = state === 'collected' && items.length > 0;
  const empty = state === 'empty' || (state === 'collected' && items.length === 0);
  const threshold = collected ? items[0]?.unusedThresholdDays : undefined;
  const thresholdNote = collected ? items[0]?.thresholdNote : undefined;

  return (
    <section className="catalog-risk panel" aria-label="风险资产">
      <header className="catalog-risk-head">
        <div>
          <span>USAGE &amp; SHARING RISK</span>
          <h2>风险资产</h2>
          <p>长期无读取、无 Owner、无质量规则与已弃用仍有消费者：风险来自独立的使用与共享接口，与目录列表数据分离。</p>
        </div>
        <div className="catalog-risk-actions">
          {evidence && <EvidenceBadge evidence={evidence} />}
          {evidence && <EvidenceDetail evidence={evidence} summary="风险资产证据" />}
          <button
            type="button"
            className="filter-button"
            aria-pressed={riskOnly}
            disabled={!collected}
            onClick={() => onToggleRiskOnly(!riskOnly)}
          >
            <ShieldAlert size={14} aria-hidden="true" />{riskOnly ? '显示全部资产' : '只看风险资产'}
          </button>
          <button type="button" className="secondary-action" onClick={onRetry}>
            <RefreshCw size={14} aria-hidden="true" />刷新风险
          </button>
        </div>
      </header>

      {collected ? (
        <>
          <div className="catalog-risk-meta">
            <span className={cx('catalog-risk-count', 'warning')}>{items.length} 张风险资产</span>
            {typeof threshold === 'number' && <span>长期无读取阈值：{threshold} 天</span>}
            <span>风险数据来自 /api/v1/usage/risk，与目录列表数据分离</span>
          </div>
          <div className="catalog-risk-table-scroll">
            <table className="catalog-risk-table">
              <caption>风险资产：资产、风险类型、风险等级、Owner、质量规则、最近读取与共享情况</caption>
              <thead>
                <tr>
                  <th scope="col">资产</th>
                  <th scope="col">风险类型</th>
                  <th scope="col">等级</th>
                  <th scope="col">Owner</th>
                  <th scope="col">质量规则</th>
                  <th scope="col">最近读取</th>
                  <th scope="col">共享</th>
                  <th scope="col">入口</th>
                </tr>
              </thead>
              <tbody>
                {items.map((risk) => {
                  const described = summarizeRiskAsset(risk);
                  const severity = describeRiskLevel(risk.severity);
                  return (
                    <tr key={risk.assetId}>
                      <th scope="row">
                        <strong>{risk.assetName || risk.assetId}</strong>
                        <small>{risk.namespace || '命名空间未采集'}</small>
                      </th>
                      <td>
                        <ul className="catalog-risk-types" aria-label="风险类型">
                          {risk.risks.length > 0
                            ? risk.risks.map((type) => <li key={type}>{describeRiskType(type).label}</li>)
                            : <li>未命中风险类型</li>}
                        </ul>
                        {described.riskCount > 1 && <small>多重风险（{described.riskCount} 项）</small>}
                      </td>
                      <td><span className={cx('asset-usage-pill', severity.tone)}>{severity.label}</span></td>
                      <td>{described.ownerText}{risk.ownerMissing && risk.ownerNote?.trim() && <small>{risk.ownerNote}</small>}</td>
                      <td>{described.qualityText}</td>
                      <td>{described.lastReadText}</td>
                      <td>{described.sharingText}</td>
                      <td>
                        <button type="button" className="catalog-risk-entry" onClick={() => onOpenUsage(risk.assetId)} aria-label={`打开 ${risk.assetName || risk.assetId} 的使用与共享页签`}>
                          <ExternalLink size={13} aria-hidden="true" />使用与共享
                        </button>
                      </td>
                    </tr>
                  );
                })}
              </tbody>
            </table>
          </div>
          {thresholdNote && <p className="catalog-risk-note">{thresholdNote}</p>}
          <p className="catalog-risk-note">风险等级由使用与共享页签的风险评分规则判定；未采集的共享订阅者、权限与通知结果不计入。没有命中风险类型不等于资产安全。</p>
          {riskOnly && <p className="catalog-risk-filter-note" role="status">目录列表已过滤为 {items.length} 张风险资产；清除筛选可恢复全部资产。</p>}
        </>
      ) : empty ? (
        <>
          <DataStatePanel
            state="empty"
            reason={reason || '已采集：当前阈值下没有命中任何风险规则；这不等于所有资产都安全。'}
            title="风险资产"
          />
          <p className="catalog-risk-note"><AlertTriangle size={13} aria-hidden="true" />没有命中风险类型不等于资产安全：质量事故、权限与共享刷新失败仍需分别检查。</p>
        </>
      ) : (
        <DataStatePanel state={state} reason={reason} title="风险资产" />
      )}
    </section>
  );
}

export default RiskAssetsPanel;
