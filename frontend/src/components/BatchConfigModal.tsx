import React, { useEffect, useState } from 'react';
import { FaBolt, FaInfoCircle, FaTimes } from 'react-icons/fa';
import { Icon } from './Icon';

export interface BatchConfigValues {
  totalRequests: number;
  concurrency: number;
  delayMs: number;
  saveHistory: boolean;
}

interface BatchConfigModalProps {
  open: boolean;
  onClose: () => void;
  onStart: (config: BatchConfigValues) => void;
  initialConfig: BatchConfigValues;
  protocolLabel: string;
  methodTitle: string;
  targetEndpoint: string;
  running: boolean;
}

const TOTAL_PRESETS = [5, 10, 20, 50, 100];
const CONCURRENCY_PRESETS = [2, 5, 10, 20, 50];

// 批量并发请求参数配置弹窗
export const BatchConfigModal: React.FC<BatchConfigModalProps> = ({
  open,
  onClose,
  onStart,
  initialConfig,
  protocolLabel,
  methodTitle,
  targetEndpoint,
  running,
}) => {
  const [totalRequests, setTotalRequests] = useState<number>(initialConfig.totalRequests);
  const [concurrency, setConcurrency] = useState<number>(initialConfig.concurrency);
  const [delayMs, setDelayMs] = useState<number>(initialConfig.delayMs);
  const [saveHistory, setSaveHistory] = useState<boolean>(initialConfig.saveHistory);
  const [validationError, setValidationError] = useState<string>('');

  useEffect(() => {
    if (open) {
      setTotalRequests(initialConfig.totalRequests);
      setConcurrency(initialConfig.concurrency);
      setDelayMs(initialConfig.delayMs);
      setSaveHistory(initialConfig.saveHistory);
      setValidationError('');
    }
  }, [open, initialConfig]);

  useEffect(() => {
    if (!open) return;
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.key === 'Escape') {
        onClose();
      }
    };
    window.addEventListener('keydown', onKeyDown);
    return () => window.removeEventListener('keydown', onKeyDown);
  }, [open, onClose]);

  if (!open) return null;

  const handleSubmit = (e: React.FormEvent) => {
    e.preventDefault();
    if (!Number.isFinite(totalRequests) || totalRequests < 1 || totalRequests > 1000) {
      setValidationError('总请求数必须在 1 到 1000 之间。');
      return;
    }
    if (!Number.isFinite(concurrency) || concurrency < 1 || concurrency > 200) {
      setValidationError('并发数必须在 1 到 200 之间。');
      return;
    }
    if (!Number.isFinite(delayMs) || delayMs < 0 || delayMs > 60000) {
      setValidationError('单次间隔必须在 0 到 60000 ms 之间。');
      return;
    }
    setValidationError('');
    onStart({
      totalRequests: Math.floor(totalRequests),
      concurrency: Math.floor(concurrency),
      delayMs: Math.floor(delayMs),
      saveHistory,
    });
  };

  const effectiveConcurrency = Math.min(Math.max(1, concurrency || 1), Math.max(1, totalRequests || 1));

  return (
    <div
      className="modal-overlay"
      onMouseDown={(e) => {
        if (e.target === e.currentTarget) onClose();
      }}
    >
      <form className="modal-content batch-modal-content" onSubmit={handleSubmit}>
        <div className="modal-header">
          <div className="modal-header-title">
            <Icon name={FaBolt} style={{ color: 'var(--bg-batch)' }} />
            <h3>批量并发请求配置</h3>
          </div>
          <button type="button" className="icon-btn" onClick={onClose} aria-label="关闭弹窗">
            <Icon name={FaTimes} />
          </button>
        </div>

        <div className="modal-body">
          {/* 目标接口摘要卡片 */}
          <div className="batch-target-banner">
            <div className="batch-target-row">
              <span className="batch-protocol-tag">{protocolLabel}</span>
              <span className="batch-target-method" title={methodTitle}>
                {methodTitle}
              </span>
            </div>
            <div className="batch-target-endpoint" title={targetEndpoint}>
              目标环境: {targetEndpoint}
            </div>
          </div>

          {validationError && (
            <div className="modal-error-banner">
              {validationError}
            </div>
          )}

          {/* 总请求数 */}
          <div className="form-group">
            <div className="form-label-row">
              <label htmlFor="batch-total-input">总请求数 (1 - 1000)</label>
              <div className="preset-chips">
                {TOTAL_PRESETS.map((num) => (
                  <button
                    key={num}
                    type="button"
                    className={`preset-chip ${totalRequests === num ? 'active' : ''}`}
                    onClick={() => setTotalRequests(num)}
                  >
                    {num}
                  </button>
                ))}
              </div>
            </div>
            <input
              id="batch-total-input"
              type="number"
              min={1}
              max={1000}
              className="form-input"
              value={totalRequests}
              onChange={(e) => setTotalRequests(Number(e.target.value))}
              required
            />
          </div>

          {/* 并发数 */}
          <div className="form-group">
            <div className="form-label-row">
              <label htmlFor="batch-concurrency-input">并发协程数 (1 - 200)</label>
              <div className="preset-chips">
                {CONCURRENCY_PRESETS.map((num) => (
                  <button
                    key={num}
                    type="button"
                    className={`preset-chip ${concurrency === num ? 'active' : ''}`}
                    onClick={() => setConcurrency(num)}
                  >
                    {num}
                  </button>
                ))}
              </div>
            </div>
            <input
              id="batch-concurrency-input"
              type="number"
              min={1}
              max={200}
              className="form-input"
              value={concurrency}
              onChange={(e) => setConcurrency(Number(e.target.value))}
              required
            />
            {concurrency > totalRequests && totalRequests >= 1 && (
              <span className="form-hint">
                并发数大于总请求数，实际将以 {effectiveConcurrency} 个并发通道同时执行。
              </span>
            )}
          </div>

          {/* 单次间隔与历史选项 */}
          <div className="form-row">
            <div className="form-group">
              <label htmlFor="batch-delay-input">Worker 间隔 (ms)</label>
              <input
                id="batch-delay-input"
                type="number"
                min={0}
                max={60000}
                className="form-input"
                value={delayMs}
                onChange={(e) => setDelayMs(Number(e.target.value))}
              />
              <span className="form-hint">0 表示全速并发</span>
            </div>

            <div className="form-group" style={{ justifyContent: 'center' }}>
              <label className="checkbox-label" style={{ marginTop: '18px' }}>
                <input
                  type="checkbox"
                  className="custom-checkbox"
                  checked={saveHistory}
                  onChange={(e) => setSaveHistory(e.target.checked)}
                />
                <span>写入调用历史记录</span>
              </label>
              <span className="form-hint">勾选后将合并为 1 条批量记录写入右侧调用历史</span>
            </div>
          </div>

          {/* 模板变量说明 */}
          <div className="batch-template-tip">
            <Icon name={FaInfoCircle} className="batch-template-tip-icon" />
            <div>
              支持在请求 JSON、Metadata 和路径中使用动态变量：
              <code>{'{{uuid}}'}</code> 每次生成唯一 UUID，
              <code>{'{{seq}}'}</code> / <code>{'{{index}}'}</code> 为 1 起递增序号，
              <code>{'{{timestamp}}'}</code> 为毫秒时间戳，以及当前环境预设变量。
            </div>
          </div>
        </div>

        <div className="modal-footer">
          <button type="button" className="btn" onClick={onClose}>
            取消
          </button>
          <button type="submit" className="btn btn-batch" disabled={running}>
            <Icon name={FaBolt} /> 开始并发执行
          </button>
        </div>
      </form>
    </div>
  );
};
