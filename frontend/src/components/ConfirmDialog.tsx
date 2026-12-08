import React, { useEffect } from 'react';
import { FaExclamationTriangle, FaInfoCircle, FaTimes } from 'react-icons/fa';
import { Icon } from './Icon';

interface ConfirmDialogProps {
  open: boolean;
  title: string;
  message: string;
  confirmText?: string;
  cancelText?: string;
  variant?: 'danger' | 'primary';
  onConfirm: () => void;
  onCancel: () => void;
}

// 全局统一样式的深色确认弹窗，替代浏览器原生 window.confirm
export const ConfirmDialog: React.FC<ConfirmDialogProps> = ({
  open,
  title,
  message,
  confirmText = '确认',
  cancelText = '取消',
  variant = 'danger',
  onConfirm,
  onCancel,
}) => {
  useEffect(() => {
    if (!open) return;

    const handleKeyDown = (e: KeyboardEvent) => {
      if (e.key === 'Escape') {
        e.preventDefault();
        e.stopPropagation();
        onCancel();
      } else if (e.key === 'Enter') {
        e.preventDefault();
        e.stopPropagation();
        onConfirm();
      }
    };

    window.addEventListener('keydown', handleKeyDown, true);
    return () => window.removeEventListener('keydown', handleKeyDown, true);
  }, [open, onConfirm, onCancel]);

  if (!open) return null;

  return (
    <div
      className="modal-overlay confirm-modal-overlay"
      role="dialog"
      aria-modal="true"
      aria-labelledby="confirm-dialog-title"
      onMouseDown={(e) => {
        if (e.target === e.currentTarget) {
          onCancel();
        }
      }}
    >
      <div className="modal-content confirm-modal-content">
        <div className="modal-header">
          <div className="confirm-modal-title-wrap">
            <Icon
              name={variant === 'danger' ? FaExclamationTriangle : FaInfoCircle}
              className={variant === 'danger' ? 'confirm-icon-danger' : 'confirm-icon-primary'}
            />
            <h3 id="confirm-dialog-title">{title}</h3>
          </div>
          <button
            type="button"
            className="icon-btn"
            onClick={onCancel}
            aria-label="关闭确认弹窗"
          >
            <Icon name={FaTimes} />
          </button>
        </div>

        <div className="modal-body confirm-modal-body">
          <p className="confirm-modal-message">{message}</p>
        </div>

        <div className="modal-footer">
          <button type="button" className="btn" onClick={onCancel}>
            {cancelText}
          </button>
          <button
            type="button"
            className={`btn ${variant === 'danger' ? 'btn-danger-solid' : 'btn-primary'}`}
            onClick={onConfirm}
            autoFocus
          >
            {confirmText}
          </button>
        </div>
      </div>
    </div>
  );
};
