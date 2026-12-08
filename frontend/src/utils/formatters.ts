import { db } from '../../wailsjs/go/models';

/**
 * 将 Go 后端返回的 RFC3339 时间戳格式化为简洁易读的中文时间。
 */
export function formatRelativeTime(dateInput: any): string {
  if (!dateInput) return '';
  try {
    const date = dateInput instanceof Date ? dateInput : new Date(String(dateInput));
    const ts = date.getTime();
    if (Number.isNaN(ts)) return '';

    const now = Date.now();
    const diffMs = now - ts;
    const diffSec = Math.floor(diffMs / 1000);

    if (diffSec >= 0 && diffSec < 60) {
      return '刚刚';
    }
    const diffMin = Math.floor(diffSec / 60);
    if (diffMin >= 1 && diffMin < 60) {
      return `${diffMin}分钟前`;
    }

    const nowDate = new Date(now);
    const isSameDay =
      date.getFullYear() === nowDate.getFullYear() &&
      date.getMonth() === nowDate.getMonth() &&
      date.getDate() === nowDate.getDate();

    const pad2 = (n: number) => String(n).padStart(2, '0');
    const timeStr = `${pad2(date.getHours())}:${pad2(date.getMinutes())}`;

    if (isSameDay) {
      return `今天 ${timeStr}`;
    }

    return `${pad2(date.getMonth() + 1)}-${pad2(date.getDate())} ${timeStr}`;
  } catch {
    return '';
  }
}

/**
 * 计算文本的 UTF-8 字节大小并格式化为可读字符串（B / KB / MB）。
 */
export function formatByteSize(text: string): string {
  if (!text) return '0 B';
  let bytes = 0;
  try {
    if (typeof TextEncoder !== 'undefined') {
      bytes = new TextEncoder().encode(text).length;
    } else {
      bytes = text.length;
    }
  } catch {
    bytes = text.length;
  }

  if (bytes < 1024) {
    return `${bytes} B`;
  }
  if (bytes < 1024 * 1024) {
    return `${(bytes / 1024).toFixed(1)} KB`;
  }
  return `${(bytes / (1024 * 1024)).toFixed(2)} MB`;
}

/**
 * 根据当前环境与项目覆盖配置拼接可读的目标地址字符串。
 */
export function formatTargetEndpoint(
  env: db.Environment | null,
  override?: { port: number | string; basePath: string },
  isRestful?: boolean
): string {
  if (!env) return '未选择环境';
  const effectivePort = override && override.port ? override.port : env.port;
  const hostPort = effectivePort ? `${env.host}:${effectivePort}` : env.host;
  const basePath = override?.basePath ? override.basePath.trim() : '';

  if (isRestful) {
    const scheme = env.tls_enabled ? 'https://' : 'http://';
    const normalizedPath = basePath
      ? basePath.startsWith('/')
        ? basePath
        : `/${basePath}`
      : '';
    return `${scheme}${hostPort}${normalizedPath}`;
  }

  const scheme = env.tls_enabled ? 'grpcs://' : 'grpc://';
  return basePath ? `${scheme}${hostPort} (${basePath})` : `${scheme}${hostPort}`;
}

/**
 * 将环境预设的 metadata_json 解析为只读键值对数组，用于工作台展示。
 */
export function parseEnvMetadataPairs(
  metadataJson?: string
): Array<{ key: string; value: string }> {
  if (!metadataJson || metadataJson.trim() === '' || metadataJson.trim() === '{}') {
    return [];
  }
  try {
    const parsed = JSON.parse(metadataJson);
    if (!parsed || typeof parsed !== 'object' || Array.isArray(parsed)) {
      return [];
    }
    return Object.entries(parsed)
      .filter(([key]) => key.trim() !== '')
      .map(([key, value]) => ({
        key: key.trim(),
        value: value === null || value === undefined ? '' : String(value),
      }));
  } catch {
    return [];
  }
}
