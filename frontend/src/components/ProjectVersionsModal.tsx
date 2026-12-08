import React, { useEffect, useState } from 'react';
import {
  FaCheck,
  FaDownload,
  FaEdit,
  FaHistory,
  FaTimes,
  FaTrashAlt,
} from 'react-icons/fa';
import { db } from '../../wailsjs/go/models';
import { Icon } from './Icon';

interface ProjectVersionsModalProps {
  open: boolean;
  project: db.ProtoProject | null;
  versions: db.ProjectVersion[];
  loading: boolean;
  onClose: () => void;
  onSwitch: (versionID: number) => Promise<void>;
  onRename: (versionID: number, newVersion: string) => Promise<void>;
  onDelete: (version: db.ProjectVersion) => void;
  onExportVersion: (version: db.ProjectVersion) => Promise<void>;
}

// 项目历史版本管理弹窗：支持版本切换/回滚、行内修改版本号、导出指定版本与删除历史版本
export const ProjectVersionsModal: React.FC<ProjectVersionsModalProps> = ({
  open,
  project,
  versions,
  loading,
  onClose,
  onSwitch,
  onRename,
  onDelete,
  onExportVersion,
}) => {
  const [editingId, setEditingId] = useState<number | null>(null);
  const [editingText, setEditingText] = useState<string>('');
  const [submittingId, setSubmittingId] = useState<number | null>(null);
  const [actionError, setActionError] = useState<string>('');

  useEffect(() => {
    if (open) {
      setEditingId(null);
      setEditingText('');
      setSubmittingId(null);
      setActionError('');
    }
  }, [open, project?.id]);

  useEffect(() => {
    if (!open) return;
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.key === 'Escape') {
        if (editingId !== null) {
          setEditingId(null);
          setEditingText('');
        } else {
          onClose();
        }
      }
    };
    window.addEventListener('keydown', onKeyDown);
    return () => window.removeEventListener('keydown', onKeyDown);
  }, [open, editingId, onClose]);

  if (!open || !project) return null;

  const formatTime = (val: any) => {
    if (!val) return '-';
    try {
      const d = new Date(val);
      if (Number.isNaN(d.getTime())) return String(val);
      return d.toLocaleString();
    } catch {
      return String(val);
    }
  };

  const handleStartEdit = (v: db.ProjectVersion) => {
    setActionError('');
    setEditingId(v.id);
    setEditingText(v.version);
  };

  const handleSaveRename = async (versionID: number) => {
    const trimmed = editingText.trim();
    if (!trimmed) {
      setActionError('版本号不能为空。');
      return;
    }
    setActionError('');
    setSubmittingId(versionID);
    try {
      await onRename(versionID, trimmed);
      setEditingId(null);
      setEditingText('');
    } catch (err: any) {
      setActionError(String(err));
    } finally {
      setSubmittingId(null);
    }
  };

  const handleSwitchClick = async (versionID: number) => {
    setActionError('');
    setSubmittingId(versionID);
    try {
      await onSwitch(versionID);
    } catch (err: any) {
      setActionError(String(err));
    } finally {
      setSubmittingId(null);
    }
  };

  return (
    <div
      className="modal-overlay"
      onMouseDown={(e) => {
        if (e.target === e.currentTarget) onClose();
      }}
    >
      <div className="modal-content version-modal-content">
        <div className="modal-header">
          <div className="modal-header-title">
            <Icon name={FaHistory} />
            <h3>版本管理 - {project.name}</h3>
          </div>
          <button type="button" className="icon-btn" onClick={onClose} aria-label="关闭弹窗">
            <Icon name={FaTimes} />
          </button>
        </div>

        <div className="modal-body">
          {actionError && <div className="modal-error-banner">{actionError}</div>}

          {loading ? (
            <div className="version-empty">正在加载版本历史...</div>
          ) : versions.length === 0 ? (
            <div className="version-empty">暂无版本记录</div>
          ) : (
            <div className="version-list">
              {versions.map((v) => {
                const isEditing = editingId === v.id;
                const isBusy = submittingId === v.id;

                return (
                  <div
                    key={v.id}
                    className={`version-item ${v.is_current ? 'current' : ''}`}
                  >
                    <div className="version-item-main">
                      <div className="version-item-title-row">
                        {isEditing ? (
                          <div className="version-inline-edit">
                            <input
                              type="text"
                              className="form-input version-edit-input"
                              value={editingText}
                              onChange={(e) => setEditingText(e.target.value)}
                              maxLength={64}
                              autoFocus
                              onKeyDown={(e) => {
                                if (e.key === 'Enter') {
                                  e.preventDefault();
                                  handleSaveRename(v.id);
                                }
                              }}
                            />
                            <button
                              type="button"
                              className="btn btn-sm btn-primary"
                              disabled={isBusy}
                              onClick={() => handleSaveRename(v.id)}
                            >
                              保存
                            </button>
                            <button
                              type="button"
                              className="btn btn-sm"
                              disabled={isBusy}
                              onClick={() => {
                                setEditingId(null);
                                setEditingText('');
                              }}
                            >
                              取消
                            </button>
                          </div>
                        ) : (
                          <>
                            <span className="version-code tabular-nums">{v.version}</span>
                            {v.is_current && <span className="version-badge-current">当前使用</span>}
                            <button
                              type="button"
                              className="icon-btn"
                              title="修改版本号"
                              onClick={() => handleStartEdit(v)}
                              disabled={isBusy}
                            >
                              <Icon name={FaEdit} />
                            </button>
                          </>
                        )}
                      </div>

                      <div className="version-item-meta">
                        <span>来源: {v.source_type || '-'}</span>
                        {v.source_name && <span title={v.source_name}>文件: {v.source_name}</span>}
                        <span>文件数: {v.file_count}</span>
                        <span>接口数: {v.method_count}</span>
                        <span>创建于: {formatTime(v.created_at)}</span>
                      </div>
                    </div>

                    <div className="version-item-actions">
                      {!v.is_current && (
                        <button
                          type="button"
                          className="btn btn-sm btn-primary"
                          disabled={isBusy}
                          onClick={() => handleSwitchClick(v.id)}
                          title="切换到此版本"
                        >
                          <Icon name={FaCheck} /> 切换
                        </button>
                      )}
                      <button
                        type="button"
                        className="icon-btn"
                        disabled={isBusy}
                        onClick={() => onExportVersion(v)}
                        title="导出此版本 ZIP"
                        aria-label="导出此版本"
                      >
                        <Icon name={FaDownload} />
                      </button>
                      {!v.is_current && (
                        <button
                          type="button"
                          className="icon-btn icon-btn-danger"
                          disabled={isBusy}
                          onClick={() => onDelete(v)}
                          title="删除此历史版本"
                          aria-label="删除版本"
                        >
                          <Icon name={FaTrashAlt} />
                        </button>
                      )}
                    </div>
                  </div>
                );
              })}
            </div>
          )}
        </div>

        <div className="modal-footer">
          <button type="button" className="btn" onClick={onClose}>
            关闭
          </button>
        </div>
      </div>
    </div>
  );
};
