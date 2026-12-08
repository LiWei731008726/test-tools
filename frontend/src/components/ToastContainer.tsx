import React from 'react';
import { FaCheckCircle, FaExclamationCircle, FaInfoCircle, FaTimes } from 'react-icons/fa';
import { Icon } from './Icon';

export interface ToastItem {
  id: number;
  type: 'success' | 'error' | 'info';
  message: string;
}

interface ToastContainerProps {
  toasts: ToastItem[];
  onDismiss: (id: number) => void;
}

// 全局轻量级非阻塞提示容器
export const ToastContainer: React.FC<ToastContainerProps> = ({ toasts, onDismiss }) => {
  if (toasts.length === 0) return null;

  return (
    <div className="toast-container" role="status" aria-live="polite">
      {toasts.map((toast) => {
        const icon =
          toast.type === 'success'
            ? FaCheckCircle
            : toast.type === 'error'
            ? FaExclamationCircle
            : FaInfoCircle;

        return (
          <div key={toast.id} className={`toast-item toast-${toast.type}`}>
            <Icon name={icon} className="toast-icon" />
            <span className="toast-message">{toast.message}</span>
            <button
              type="button"
              className="icon-btn toast-close"
              onClick={() => onDismiss(toast.id)}
              aria-label="关闭提示"
            >
              <Icon name={FaTimes} />
            </button>
          </div>
        );
      })}
    </div>
  );
};
