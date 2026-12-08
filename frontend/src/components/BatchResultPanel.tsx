import React, { useEffect, useRef, useState } from 'react';
import { main } from '../../wailsjs/go/models';
import {
  FaBolt,
  FaCheck,
  FaCopy,
  FaExclamationCircle,
  FaRedo,
  FaSave,
  FaSlidersH,
  FaStop,
} from 'react-icons/fa';
import { Icon } from './Icon';

export interface BatchProgressState {
  completed_count: number;
  total_requests: number;
  success_count: number;
  failure_count: number;
  elapsed_ms: number;
}

interface BatchResultPanelProps {
  running: boolean;
  progress: BatchProgressState | null;
  result: main.BatchCallResult | null;
  error: string;
  onCancel: () => void;
  onRerun: () => void;
  onOpenConfig: () => void;
  onSaveExample?: () => void;
}

const BATCH_LIST_RATIO_KEY = 'ui.batchListRatio';
const BATCH_REQ_RATIO_KEY = 'ui.batchInspectorReqRatio';
const DEFAULT_BATCH_LIST_RATIO = 45;
const DEFAULT_BATCH_REQ_RATIO = 42;

function readStoredRatio(key: string, fallback: number, min: number, max: number): number {
  try {
    const raw = localStorage.getItem(key);
    if (!raw) return fallback;
    const num = Number(raw);
    if (!Number.isFinite(num)) return fallback;
    return Math.min(max, Math.max(min, num));
  } catch {
    return fallback;
  }
}

// 批量并发调用结果与实时进度展示面板
export const BatchResultPanel: React.FC<BatchResultPanelProps> = ({
  running,
  progress,
  result,
  error,
  onCancel,
  onRerun,
  onOpenConfig,
  onSaveExample,
}) => {
  const [filter, setFilter] = useState<'all' | 'success' | 'failure'>('all');
  const [selectedIndex, setSelectedIndex] = useState<number | null>(null);
  const [copiedKey, setCopiedKey] = useState<string>('');
  const [listRatio, setListRatio] = useState<number>(() =>
    readStoredRatio(BATCH_LIST_RATIO_KEY, DEFAULT_BATCH_LIST_RATIO, 15, 82)
  );
  const [inspectorReqRatio, setInspectorReqRatio] = useState<number>(() =>
    readStoredRatio(BATCH_REQ_RATIO_KEY, DEFAULT_BATCH_REQ_RATIO, 18, 82)
  );
  const [draggingSplitter, setDraggingSplitter] = useState<'list' | 'inspector' | null>(null);
  const detailSplitRef = useRef<HTMLDivElement | null>(null);
  const inspectorBodyRef = useRef<HTMLDivElement | null>(null);

  useEffect(() => {
    try {
      localStorage.setItem(BATCH_LIST_RATIO_KEY, String(listRatio));
      localStorage.setItem(BATCH_REQ_RATIO_KEY, String(inspectorReqRatio));
    } catch {
      // 忽略本地存储写入异常
    }
  }, [listRatio, inspectorReqRatio]);

  // 拖拽横向分隔条实时调整上下分栏高度比例
  useEffect(() => {
    if (!draggingSplitter) return;

    const handleMouseMove = (e: MouseEvent) => {
      if (draggingSplitter === 'list' && detailSplitRef.current) {
        const rect = detailSplitRef.current.getBoundingClientRect();
        if (rect.height > 0) {
          const pct = ((e.clientY - rect.top) / rect.height) * 100;
          setListRatio(Math.min(82, Math.max(15, Math.round(pct * 10) / 10)));
        }
      } else if (draggingSplitter === 'inspector' && inspectorBodyRef.current) {
        const rect = inspectorBodyRef.current.getBoundingClientRect();
        if (rect.height > 0) {
          const pct = ((e.clientY - rect.top) / rect.height) * 100;
          setInspectorReqRatio(Math.min(82, Math.max(18, Math.round(pct * 10) / 10)));
        }
      }
    };

    const handleMouseUp = () => {
      setDraggingSplitter(null);
      document.body.style.cursor = '';
      document.body.style.userSelect = '';
    };

    document.body.style.cursor = 'row-resize';
    document.body.style.userSelect = 'none';
    window.addEventListener('mousemove', handleMouseMove);
    window.addEventListener('mouseup', handleMouseUp);

    return () => {
      document.body.style.cursor = '';
      document.body.style.userSelect = '';
      window.removeEventListener('mousemove', handleMouseMove);
      window.removeEventListener('mouseup', handleMouseUp);
    };
  }, [draggingSplitter]);

  useEffect(() => {
    if (result && result.items && result.items.length > 0) {
      // 默认优先定位到第一条失败项，若全部成功则选中第一条
      const firstFail = result.items.find((it) => !it.success);
      setSelectedIndex(firstFail ? firstFail.index : result.items[0].index);
    } else {
      setSelectedIndex(null);
    }
    setFilter('all');
  }, [result]);

  const handleCopy = (key: string, text: string) => {
    if (!text) return;
    navigator.clipboard.writeText(text);
    setCopiedKey(key);
    setTimeout(() => setCopiedKey(''), 1800);
  };

  // 1. 运行中进度态
  if (running) {
    const total = progress?.total_requests || 1;
    const completed = progress?.completed_count || 0;
    const pct = Math.min(100, Math.round((completed / total) * 100));

    return (
      <div className="batch-panel-wrap">
        <div className="batch-running-card">
          <div className="batch-running-header">
            <div className="batch-running-title">
              <div className="spinner" style={{ width: '18px', height: '18px' }} />
              <span>正在执行并发批量请求...</span>
            </div>
            <button type="button" className="btn btn-danger btn-sm" onClick={onCancel}>
              <Icon name={FaStop} /> 停止执行
            </button>
          </div>

          <div className="batch-progress-bar-track">
            <div className="batch-progress-bar-fill" style={{ width: `${pct}%` }} />
          </div>

          <div className="batch-running-stats">
            <span>
              已完成 <strong className="tabular-nums">{completed} / {total}</strong> ({pct}%)
            </span>
            <span className="batch-running-counts">
              <span className="text-success tabular-nums">成功 {progress?.success_count || 0}</span>
              <span className="text-error tabular-nums">失败 {progress?.failure_count || 0}</span>
              <span className="tabular-nums">耗时 {progress?.elapsed_ms || 0}ms</span>
            </span>
          </div>
        </div>
      </div>
    );
  }

  // 2. 系统错误态
  if (error) {
    return (
      <div className="batch-panel-wrap">
        <div className="response-viewer-pre response-viewer-error" style={{ borderRadius: '8px', height: 'auto' }}>
          <div style={{ fontWeight: 600, marginBottom: '8px', display: 'flex', alignItems: 'center', gap: '6px' }}>
            <Icon name={FaExclamationCircle} /> 批量请求执行失败:
          </div>
          <div>{error}</div>
          <div style={{ marginTop: '14px', display: 'flex', gap: '8px' }}>
            <button type="button" className="btn btn-sm" onClick={onOpenConfig}>
              <Icon name={FaSlidersH} /> 修改配置
            </button>
            <button type="button" className="btn btn-batch btn-sm" onClick={onRerun}>
              <Icon name={FaRedo} /> 重试
            </button>
          </div>
        </div>
      </div>
    );
  }

  // 3. 空状态
  if (!result) {
    return (
      <div className="workspace-empty">
        <Icon name={FaBolt} style={{ color: 'var(--bg-batch)', opacity: 0.7 }} />
        <p>点击顶部“批量请求”按钮配置并发数与总请求数，模拟高并发调用并查看分位数延迟与单次明细。</p>
        <button type="button" className="btn btn-batch" onClick={onOpenConfig}>
          <Icon name={FaBolt} /> 配置并开始批量请求
        </button>
      </div>
    );
  }

  // 4. 完成结果态
  const items = result.items || [];
  const filteredItems = items.filter((item) => {
    if (filter === 'success') return item.success;
    if (filter === 'failure') return !item.success;
    return true;
  });
  const activeItem =
    filteredItems.find((it) => it.index === selectedIndex) ||
    items.find((it) => it.index === selectedIndex) ||
    filteredItems[0] ||
    null;

  const successRate =
    result.completed_count > 0
      ? ((result.success_count / result.completed_count) * 100).toFixed(1)
      : '0.0';
  const maxItemMS = Math.max(1, result.max_ms || 1);
  const statusEntries = Object.entries(result.status_counts || {});

  return (
    <div className="batch-result-layout">
      {/* 顶部操作栏 */}
      <div className="batch-summary-toolbar">
        <div className="batch-summary-badge-group">
          {result.cancelled ? (
            <span className="status-badge status-badge-warn">已手动中断</span>
          ) : result.failure_count === 0 ? (
            <span className="status-badge status-badge-ok">全部成功</span>
          ) : (
            <span className="status-badge status-badge-error">存在失败 ({result.failure_count})</span>
          )}
          <span className="batch-summary-subtitle tabular-nums">
            共执行 {result.completed_count} / {result.total_requests} 次
          </span>
        </div>

        <div className="batch-summary-actions">
          {onSaveExample && (
            <button type="button" className="btn btn-sm" onClick={onSaveExample} title="将当前请求参数与批量结果保存到预设样例">
              <Icon name={FaSave} /> 保存样例
            </button>
          )}
          <button type="button" className="btn btn-sm" onClick={onOpenConfig}>
            <Icon name={FaSlidersH} /> 重新配置
          </button>
          <button type="button" className="btn btn-batch btn-sm" onClick={onRerun}>
            <Icon name={FaRedo} /> 再次执行
          </button>
        </div>
      </div>

      {/* 核心指标 4 宫格 */}
      <div className="batch-kpi-grid">
        <div className="batch-kpi-card">
          <div className="batch-kpi-label">成功率</div>
          <div className={`batch-kpi-value tabular-nums ${result.failure_count === 0 ? 'text-success' : 'text-warn'}`}>
            {successRate}%
          </div>
          <div className="batch-kpi-sub tabular-nums">
            成功 {result.success_count} · 失败 {result.failure_count}
          </div>
        </div>

        <div className="batch-kpi-card">
          <div className="batch-kpi-label">吞吐量 (QPS)</div>
          <div className="batch-kpi-value tabular-nums" style={{ color: 'var(--bg-accent)' }}>
            {result.qps.toFixed(1)}
          </div>
          <div className="batch-kpi-sub tabular-nums">总耗时 {result.total_elapsed_ms} ms</div>
        </div>

        <div className="batch-kpi-card">
          <div className="batch-kpi-label">平均耗时</div>
          <div className="batch-kpi-value tabular-nums">{result.avg_ms.toFixed(1)} ms</div>
          <div className="batch-kpi-sub tabular-nums">
            Min {result.min_ms} · Max {result.max_ms} ms
          </div>
        </div>

        <div className="batch-kpi-card">
          <div className="batch-kpi-label">P95 / P99</div>
          <div className="batch-kpi-value tabular-nums">{result.p95_ms} / {result.p99_ms} ms</div>
          <div className="batch-kpi-sub tabular-nums">P50 {result.p50_ms} ms</div>
        </div>
      </div>

      {/* 状态码分布标签 */}
      {statusEntries.length > 0 && (
        <div className="batch-status-dist">
          {statusEntries.map(([st, cnt]) => {
            const isOk = st === 'OK' || /^2\d{2}/.test(st);
            return (
              <span key={st} className={`batch-dist-chip ${isOk ? 'ok' : 'err'}`}>
                <span>{st}</span>
                <strong className="tabular-nums">× {cnt}</strong>
              </span>
            );
          })}
        </div>
      )}

      {/* 筛选栏 + 明细列表与详情区 */}
      <div className="batch-items-section">
        <div className="batch-filter-bar">
          <div className="segmented-control">
            <button
              type="button"
              className={`segmented-btn segmented-btn-sm ${filter === 'all' ? 'active' : ''}`}
              onClick={() => setFilter('all')}
            >
              全部 ({items.length})
            </button>
            <button
              type="button"
              className={`segmented-btn segmented-btn-sm ${filter === 'success' ? 'active' : ''}`}
              onClick={() => setFilter('success')}
            >
              成功 ({result.success_count})
            </button>
            <button
              type="button"
              className={`segmented-btn segmented-btn-sm ${filter === 'failure' ? 'active' : ''}`}
              onClick={() => setFilter('failure')}
            >
              失败 ({result.failure_count})
            </button>
          </div>
        </div>

        <div className="batch-detail-split" ref={detailSplitRef}>
          <div
            className="batch-items-list"
            style={activeItem ? { flex: `0 0 ${listRatio}%` } : { flex: '1 1 auto' }}
          >
            {filteredItems.length === 0 ? (
              <div className="tree-empty" style={{ padding: '24px 10px' }}>
                当前筛选下无请求记录
              </div>
            ) : (
              filteredItems.map((item) => {
                const isSelected = activeItem?.index === item.index;
                const barWidth = Math.max(4, Math.round((item.elapsed_ms / maxItemMS) * 100));
                return (
                  <div
                    key={item.index}
                    className={`batch-item-row ${isSelected ? 'active' : ''}`}
                    onClick={() => setSelectedIndex(item.index)}
                  >
                    <span className="batch-item-idx tabular-nums">#{item.index}</span>
                    <span className={`status-badge ${item.success ? 'status-badge-ok' : 'status-badge-error'}`} style={{ fontSize: '0.68rem', padding: '1px 6px' }}>
                      {item.status || 'UNKNOWN'}
                    </span>
                    <span className="batch-item-preview">
                      {item.error_message || item.response_json?.replace(/\s+/g, ' ').slice(0, 60) || '(empty)'}
                    </span>
                    <div className="batch-item-latency">
                      <span className="tabular-nums">{item.elapsed_ms}ms</span>
                      <div className="batch-latency-track">
                        <div
                          className={`batch-latency-fill ${item.success ? 'ok' : 'err'}`}
                          style={{ width: `${barWidth}%` }}
                        />
                      </div>
                    </div>
                  </div>
                );
              })
            )}
          </div>

          {activeItem && (
            <>
              <div
                className={`split-resizer-horizontal ${draggingSplitter === 'list' ? 'dragging' : ''}`}
                onMouseDown={() => setDraggingSplitter('list')}
                onDoubleClick={() => setListRatio(DEFAULT_BATCH_LIST_RATIO)}
                title="上下拖拽调整列表与详情高度，双击恢复默认"
                role="separator"
                aria-orientation="horizontal"
              />
              <div className="batch-item-inspector">
                <div className="batch-inspector-header">
                  <div className="batch-inspector-meta">
                    <strong className="tabular-nums">请求 #{activeItem.index}</strong>
                    <span className={`status-badge ${activeItem.success ? 'status-badge-ok' : 'status-badge-error'}`}>
                      {activeItem.status}
                    </span>
                    <span className="time-badge tabular-nums">{activeItem.elapsed_ms}ms</span>
                    {activeItem.started_at && (
                      <span className="time-badge tabular-nums">{activeItem.started_at}</span>
                    )}
                  </div>
                  <button
                    type="button"
                    className="btn btn-sm"
                    onClick={() => handleCopy('resp', activeItem.error_message || activeItem.response_json)}
                  >
                    {copiedKey === 'resp' ? (
                      <>
                        <Icon name={FaCheck} style={{ color: 'var(--color-success)' }} /> 已复制
                      </>
                    ) : (
                      <>
                        <Icon name={FaCopy} /> 复制结果
                      </>
                    )}
                  </button>
                </div>

                <div className="batch-inspector-body" ref={inspectorBodyRef}>
                  <div
                    className="batch-inspector-block"
                    style={{ flex: `0 0 ${inspectorReqRatio}%` }}
                  >
                    <div className="batch-inspector-label">实际请求体 (已渲染模板)</div>
                    <pre className="batch-inspector-pre">{activeItem.request_json || '{}'}</pre>
                  </div>

                  <div
                    className={`split-resizer-horizontal ${draggingSplitter === 'inspector' ? 'dragging' : ''}`}
                    onMouseDown={() => setDraggingSplitter('inspector')}
                    onDoubleClick={() => setInspectorReqRatio(DEFAULT_BATCH_REQ_RATIO)}
                    title="上下拖拽调整请求体与响应高度，双击恢复默认"
                    role="separator"
                    aria-orientation="horizontal"
                  />

                  {activeItem.error_message ? (
                    <div className="batch-inspector-block" style={{ flex: '1 1 0' }}>
                      <div className="batch-inspector-label text-error">错误信息</div>
                      <pre className="batch-inspector-pre batch-inspector-pre-err">{activeItem.error_message}</pre>
                    </div>
                  ) : (
                    <div className="batch-inspector-block" style={{ flex: '1 1 0' }}>
                      <div className="batch-inspector-label">响应内容</div>
                      <pre className="batch-inspector-pre batch-inspector-pre-ok">
                        {activeItem.response_json || '(empty response)'}
                      </pre>
                    </div>
                  )}
                </div>
              </div>
            </>
          )}
        </div>
      </div>
    </div>
  );
};
