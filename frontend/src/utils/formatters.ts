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
  isHttpProtocol?: boolean
): string {
  if (!env) return '未选择环境';
  const effectivePort = override && override.port ? override.port : env.port;
  const hostPort = effectivePort ? `${env.host}:${effectivePort}` : env.host;
  const basePath = override?.basePath ? override.basePath.trim() : '';

  if (isHttpProtocol) {
    const hasScheme = env.host.startsWith('http://') || env.host.startsWith('https://');
    const scheme = hasScheme ? '' : env.tls_enabled ? 'https://' : 'http://';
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

export interface SOAPMethodMeta {
  soap_action?: string;
  namespace?: string;
  endpoint_url?: string;
  request_template?: string;
  content_type?: string;
}

/**
 * 解析存储在 rpc_methods.response_type 中的 SOAP 元数据 JSON。
 */
export function parseSOAPMethodMeta(raw?: string): SOAPMethodMeta {
  if (!raw || !raw.trim().startsWith('{')) return {};
  try {
    return JSON.parse(raw) as SOAPMethodMeta;
  } catch {
    return {};
  }
}

/**
 * 校验 XML 语法并返回错误提示，合法时返回 null。
 */
export function validateXml(xmlText: string): string | null {
  const trimmed = xmlText.trim();
  if (!trimmed) return null;
  if (typeof DOMParser === 'undefined') return null;
  try {
    const parser = new DOMParser();
    const doc = parser.parseFromString(trimmed, 'application/xml');
    const errNode = doc.querySelector('parsererror');
    if (errNode) {
      return errNode.textContent?.trim() || 'XML 语法格式错误';
    }
    return null;
  } catch (e: any) {
    return e?.message || 'XML 语法格式错误';
  }
}

/**
 * 对 XML 文本进行标准缩进美化，保留命名空间前缀与文本内容。
 */
export function formatXml(xmlText: string): string {
  const trimmed = xmlText.trim();
  if (!trimmed) return '';

  let decl = '';
  let body = trimmed;
  if (body.startsWith('<?xml')) {
    const endIdx = body.indexOf('?>');
    if (endIdx !== -1) {
      decl = body.slice(0, endIdx + 2);
      body = body.slice(endIdx + 2).trim();
    }
  }

  // 将标签间空白折叠后按标签结构重新缩进
  const tokens: string[] = [];
  let i = 0;
  while (i < body.length) {
    if (body[i] === '<') {
      if (body.startsWith('<!--', i)) {
        const end = body.indexOf('-->', i + 4);
        if (end === -1) {
          tokens.push(body.slice(i));
          break;
        }
        tokens.push(body.slice(i, end + 3));
        i = end + 3;
      } else if (body.startsWith('<![CDATA[', i)) {
        const end = body.indexOf(']]>', i + 9);
        if (end === -1) {
          tokens.push(body.slice(i));
          break;
        }
        tokens.push(body.slice(i, end + 3));
        i = end + 3;
      } else {
        let j = i + 1;
        let quote = '';
        while (j < body.length) {
          const ch = body[j];
          if (quote) {
            if (ch === quote) quote = '';
          } else if (ch === '"' || ch === "'") {
            quote = ch;
          } else if (ch === '>') {
            j++;
            break;
          }
          j++;
        }
        tokens.push(body.slice(i, j));
        i = j;
      }
    } else {
      const next = body.indexOf('<', i);
      if (next === -1) {
        const txt = body.slice(i).trim();
        if (txt) tokens.push(txt);
        break;
      }
      const txt = body.slice(i, next).trim();
      if (txt) tokens.push(txt);
      i = next;
    }
  }

  const lines: string[] = [];
  if (decl) lines.push(decl);
  let depth = 0;
  for (let k = 0; k < tokens.length; k++) {
    const tok = tokens[k];
    if (tok.startsWith('<!--') || tok.startsWith('<?') || tok.startsWith('<!')) {
      lines.push(`${'  '.repeat(depth)}${tok}`);
    } else if (tok.startsWith('</')) {
      depth = Math.max(0, depth - 1);
      lines.push(`${'  '.repeat(depth)}${tok}`);
    } else if (tok.startsWith('<')) {
      const selfClosing = tok.endsWith('/>');
      if (!selfClosing && k + 2 < tokens.length && !tokens[k + 1].startsWith('<') && tokens[k + 2].startsWith('</')) {
        lines.push(`${'  '.repeat(depth)}${tok}${tokens[k + 1]}${tokens[k + 2]}`);
        k += 2;
      } else if (!selfClosing && k + 1 < tokens.length && tokens[k + 1].startsWith('</')) {
        lines.push(`${'  '.repeat(depth)}${tok}${tokens[k + 1]}`);
        k += 1;
      } else {
        lines.push(`${'  '.repeat(depth)}${tok}`);
        if (!selfClosing) depth++;
      }
    } else {
      lines.push(`${'  '.repeat(depth)}${tok}`);
    }
  }
  return lines.join('\n');
}
