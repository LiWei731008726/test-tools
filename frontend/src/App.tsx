import React, { useState, useEffect, useCallback, useRef } from 'react';
import * as AppGo from '../wailsjs/go/main/App';
import { db, main } from '../wailsjs/go/models';
import { EventsOn, OnFileDrop, OnFileDropOff } from '../wailsjs/runtime/runtime';
import {
  FaPlay,
  FaBolt,
  FaPlus,
  FaTrash,
  FaCog,
  FaHistory,
  FaSearch,
  FaCopy,
  FaCheck,
  FaFolder,
  FaFileAlt,
  FaUpload,
  FaExclamationCircle,
  FaInfoCircle,
  FaEnvira,
  FaGlobe,
  FaSave,
  FaTimes,
  FaChevronDown,
  FaChevronRight,
  FaChevronLeft,
  FaBars,
  FaCode,
  FaDownload,
  FaLock,
  FaSyncAlt,
  FaTrashAlt,
  FaExpandAlt,
  FaCompressAlt,
  FaEraser,
  FaAlignLeft,
  FaUndo,
  FaClock,
  FaLayerGroup,
  FaServer,
  FaSlidersH
} from 'react-icons/fa';
import './App.css';

import CodeMirror from '@uiw/react-codemirror';
import { json } from '@codemirror/lang-json';
import { xml } from '@codemirror/lang-xml';
import { EditorView, Decoration, DecorationSet } from '@codemirror/view';
import { StateField, StateEffect } from '@codemirror/state';
import { HighlightStyle, syntaxHighlighting } from '@codemirror/language';
import { tags as t } from '@lezer/highlight';

import { Icon } from './components/Icon';
import { ToastContainer, ToastItem } from './components/ToastContainer';
import { BatchConfigModal, BatchConfigValues } from './components/BatchConfigModal';
import { BatchProgressState, BatchResultPanel } from './components/BatchResultPanel';
import { ConfirmDialog } from './components/ConfirmDialog';
import { ProjectVersionsModal } from './components/ProjectVersionsModal';
import {
  formatRelativeTime,
  formatByteSize,
  formatTargetEndpoint,
  parseEnvMetadataPairs,
  parseSOAPMethodMeta,
  formatXml,
  validateXml,
} from './utils/formatters';

interface MetadataItem {
  key: string;
  value: string;
  enabled?: boolean;
}

const LAYOUT_STORAGE_KEYS = {
  leftWidth: 'ui.leftSidebarWidth',
  rightWidth: 'ui.rightSidebarWidth',
  requestRatio: 'ui.requestPanelRatio',
  showLeft: 'ui.showLeftSidebar',
  showRight: 'ui.showHistorySidebar',
};

const DEFAULT_LEFT_WIDTH = 284;
const DEFAULT_RIGHT_WIDTH = 316;
const DEFAULT_REQUEST_RATIO = 50;

function readStoredNumber(key: string, fallback: number, min: number, max: number): number {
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

function readStoredBoolean(key: string, fallback: boolean): boolean {
  try {
    const raw = localStorage.getItem(key);
    if (raw === null) return fallback;
    return raw === 'true';
  } catch {
    return fallback;
  }
}

const BATCH_CONFIG_STORAGE_KEY = 'batchInvokeConfig';
const DEFAULT_BATCH_CONFIG: BatchConfigValues = {
  totalRequests: 10,
  concurrency: 5,
  delayMs: 0,
  saveHistory: false,
};

// Custom CodeMirror extension for error underlining
const setErrorUnderline = StateEffect.define<{ from: number; to: number } | null>();

const errorUnderlineField = StateField.define<DecorationSet>({
  create() {
    return Decoration.none;
  },
  update(underlines, tr) {
    underlines = underlines.map(tr.changes);
    for (let e of tr.effects) {
      if (e.is(setErrorUnderline)) {
        if (e.value === null) {
          underlines = Decoration.none;
        } else {
          underlines = Decoration.set([
            Decoration.mark({
              class: "cm-json-error-underline"
            }).range(e.value.from, e.value.to)
          ]);
        }
      }
    }
    return underlines;
  },
  provide: f => EditorView.decorations.from(f)
});

// 编辑器暗色主题，与 #080b10 深海玄石底色匹配
const myTheme = EditorView.theme({
  "&": {
    color: "#f1f5f9",
    backgroundColor: "#080b10",
    height: "100%",
  },
  ".cm-content": {
    caretColor: "#14b8a6",
    fontFamily: "var(--font-mono)",
    fontSize: "0.875rem",
  },
  ".cm-cursor, .cm-dropCursor": { borderLeftColor: "#14b8a6" },
  "&.cm-focused .cm-cursor": { borderLeftColor: "#14b8a6" },
  "&.cm-focused .cm-selectionBackground, .cm-selectionBackground, ::selection": {
    backgroundColor: "rgba(20, 184, 166, 0.2) !important",
  },
  ".cm-gutters": {
    backgroundColor: "#080b10",
    color: "rgba(139, 155, 180, 0.45)",
    border: "none",
  },
  ".cm-activeLine": {
    backgroundColor: "rgba(255, 255, 255, 0.03)",
  },
  ".cm-activeLineGutter": {
    backgroundColor: "rgba(255, 255, 255, 0.03)",
    color: "#f1f5f9",
  },
  ".cm-foldPlaceholder": {
    backgroundColor: "rgba(255, 255, 255, 0.08)",
    border: "none",
    color: "#8b9bb4",
    padding: "0 4px",
    borderRadius: "3px"
  }
}, { dark: true });

// 只读响应区主题
const responseTheme = EditorView.theme({
  "&": {
    color: "#a7f3d0",
    backgroundColor: "#080b10",
    height: "100%",
  },
  ".cm-content": {
    fontFamily: "var(--font-mono)",
    fontSize: "0.875rem",
  },
  ".cm-gutters": {
    backgroundColor: "#080b10",
    color: "rgba(139, 155, 180, 0.45)",
    border: "none",
  },
  ".cm-foldPlaceholder": {
    backgroundColor: "rgba(16, 185, 129, 0.14)",
    border: "none",
    color: "#a7f3d0",
    padding: "0 4px",
    borderRadius: "3px"
  }
}, { dark: true });

// JSON 语法高亮
const jsonHighlightStyle = HighlightStyle.define([
  { tag: t.propertyName, color: '#fb923c' },
  { tag: t.string, color: '#34d399' },
  { tag: t.number, color: '#60a5fa' },
  { tag: t.bool, color: '#c084fc' },
  { tag: t.null, color: '#c084fc' },
  { tag: t.comment, color: '#64748b' },
]);

// Helper to parse JS error messages to find JSON syntax error positions
const findJsonErrorPosition = (jsonStr: string, errorMessage: string): { from: number; to: number } | null => {
  if (!jsonStr || !errorMessage) return null;
  
  // Format 1: position (\d+) or char (\d+)
  const posMatch = errorMessage.match(/at position (\d+)/i) || errorMessage.match(/char (\d+)/i);
  if (posMatch) {
    const pos = parseInt(posMatch[1], 10);
    let from = pos;
    let to = Math.min(jsonStr.length, from + 1);
    if (from >= jsonStr.length) {
      from = Math.max(0, jsonStr.length - 1);
      to = jsonStr.length;
    }
    return { from, to };
  }
  
  // Format 2: line (\d+) column (\d+)
  const lineColMatch = errorMessage.match(/line (\d+) column (\d+)/i);
  if (lineColMatch) {
    const line = parseInt(lineColMatch[1], 10);
    const col = parseInt(lineColMatch[2], 10);
    const lines = jsonStr.split('\n');
    let pos = 0;
    for (let i = 0; i < Math.min(line - 1, lines.length); i++) {
      pos += lines[i].length + 1; // +1 for the newline character
    }
    pos += col - 1;
    let from = pos;
    let to = Math.min(jsonStr.length, from + 1);
    if (from >= jsonStr.length) {
      from = Math.max(0, jsonStr.length - 1);
      to = jsonStr.length;
    }
    return { from, to };
  }
  
  return null;
};

export default function App() {
  // Projects & Methods
  const [projects, setProjects] = useState<db.ProtoProject[]>([]);
  const [selectedProject, setSelectedProject] = useState<db.ProtoProject | null>(null);
  const [methods, setMethods] = useState<db.RPCMethod[]>([]);
  const [selectedMethod, setSelectedMethod] = useState<db.RPCMethod | null>(null);
  const [searchQuery, setSearchQuery] = useState('');

  // Collapsible tree navigation states
  const [collapsedPackages, setCollapsedPackages] = useState<Record<string, boolean>>({});
  const [collapsedServices, setCollapsedServices] = useState<Record<string, boolean>>({});

  const togglePackage = (pkg: string) => {
    setCollapsedPackages(prev => ({ ...prev, [pkg]: !prev[pkg] }));
  };

  const toggleService = (pkg: string, svc: string) => {
    const key = `${pkg}::${svc}`;
    setCollapsedServices(prev => ({ ...prev, [key]: !prev[key] }));
  };

  // Auto-expand tree nodes when selected method changes
  useEffect(() => {
    if (selectedMethod) {
      const pkg = selectedMethod.package_name || 'default';
      const svc = selectedMethod.service_name;
      const key = `${pkg}::${svc}`;
      
      setCollapsedPackages(prev => {
        if (prev[pkg]) {
          return { ...prev, [pkg]: false };
        }
        return prev;
      });
      
      setCollapsedServices(prev => {
        if (prev[key]) {
          return { ...prev, [key]: false };
        }
        return prev;
      });
    }
  }, [selectedMethod]);

  // Environments
  const [envs, setEnvs] = useState<db.Environment[]>([]);
  const [selectedEnv, setSelectedEnv] = useState<db.Environment | null>(null);

  // Request & Response
  const [requestJSON, setRequestJSON] = useState('{\n  \n}');
  const [metadataItems, setMetadataItems] = useState<MetadataItem[]>([{ key: '', value: '', enabled: true }]);
  const [responseJSON, setResponseJSON] = useState('');
  const [responseStatus, setResponseStatus] = useState('');
  const [responseError, setResponseError] = useState('');
  const [responseElapsed, setResponseElapsed] = useState<number | null>(null);
  const [editorView, setEditorView] = useState<EditorView | null>(null);
  const [hasErrorUnderline, setHasErrorUnderline] = useState(false);
  const [requestWordWrap, setRequestWordWrap] = useState(false);
  const [responseWordWrap, setResponseWordWrap] = useState(false);
  const [copiedRequest, setCopiedRequest] = useState(false);

  // Saved Examples & History
  const [examples, setExamples] = useState<db.RequestExample[]>([]);
  const [projectExamples, setProjectExamples] = useState<db.RequestExample[]>([]);
  const [selectedExample, setSelectedExample] = useState<db.RequestExample | null>(null);
  const [history, setHistory] = useState<db.CallHistory[]>([]);
  const [historySearch, setHistorySearch] = useState('');
  const [historyFilter, setHistoryFilter] = useState<'all' | 'ok' | 'err' | 'project'>('all');
  const [activeHistoryId, setActiveHistoryId] = useState<number | null>(null);

  // Pagination states for history
  const [historyPageSize, setHistoryPageSize] = useState<number>(() => {
    const saved = localStorage.getItem('historyPageSize');
    return saved ? Number(saved) : 20;
  });
  const [historyCurrentPage, setHistoryCurrentPage] = useState<number>(1);

  // UI state variables & 可拖拽分栏持久化
  const [sidebarTab, setSidebarTab] = useState<'api' | 'examples'>('api');
  const [activeTab, setActiveTab] = useState<'request' | 'metadata' | 'examples'>('request');
  const [responseTab, setResponseTab] = useState<'single' | 'batch'>('single');
  const [loading, setLoading] = useState(false);
  const [copied, setCopied] = useState(false);
  const [showHistory, setShowHistory] = useState<boolean>(() =>
    readStoredBoolean(LAYOUT_STORAGE_KEYS.showRight, true)
  );
  const [showLeftSidebar, setShowLeftSidebar] = useState<boolean>(() =>
    readStoredBoolean(LAYOUT_STORAGE_KEYS.showLeft, true)
  );
  const [leftSidebarWidth, setLeftSidebarWidth] = useState<number>(() =>
    readStoredNumber(LAYOUT_STORAGE_KEYS.leftWidth, DEFAULT_LEFT_WIDTH, 220, 460)
  );
  const [rightSidebarWidth, setRightSidebarWidth] = useState<number>(() =>
    readStoredNumber(LAYOUT_STORAGE_KEYS.rightWidth, DEFAULT_RIGHT_WIDTH, 260, 460)
  );
  const [requestPanelRatio, setRequestPanelRatio] = useState<number>(() =>
    readStoredNumber(LAYOUT_STORAGE_KEYS.requestRatio, DEFAULT_REQUEST_RATIO, 28, 72)
  );
  const [draggingSplit, setDraggingSplit] = useState<'left' | 'center' | 'right' | null>(null);
  const workspacePanelsRef = useRef<HTMLDivElement | null>(null);
  const searchInputRef = useRef<HTMLInputElement | null>(null);

  // 统一确认弹窗状态
  const [confirmState, setConfirmState] = useState<{
    open: boolean;
    title: string;
    message: string;
    confirmText?: string;
    variant?: 'danger' | 'primary';
    onConfirm: () => void | Promise<void>;
  } | null>(null);

  // 批量并发请求相关状态
  const [showBatchModal, setShowBatchModal] = useState(false);
  const [batchRunning, setBatchRunning] = useState(false);
  const [batchProgress, setBatchProgress] = useState<BatchProgressState | null>(null);
  const [batchResult, setBatchResult] = useState<main.BatchCallResult | null>(null);
  const [batchError, setBatchError] = useState('');
  const [batchConfig, setBatchConfig] = useState<BatchConfigValues>(() => {
    try {
      const saved = localStorage.getItem(BATCH_CONFIG_STORAGE_KEY);
      if (saved) {
        const parsed = JSON.parse(saved);
        return {
          totalRequests: Number(parsed.totalRequests) || 10,
          concurrency: Number(parsed.concurrency) || 5,
          delayMs: Number(parsed.delayMs) || 0,
          saveHistory: !!parsed.saveHistory,
        };
      }
    } catch {
      // 忽略无效本地缓存
    }
    return DEFAULT_BATCH_CONFIG;
  });

  // 全局 Toast 提示
  const [toasts, setToasts] = useState<ToastItem[]>([]);
  const toastIdRef = useRef(0);
  const showToast = useCallback((type: ToastItem['type'], message: string) => {
    const id = ++toastIdRef.current;
    setToasts((prev) => [...prev, { id, type, message }]);
    setTimeout(() => {
      setToasts((prev) => prev.filter((item) => item.id !== id));
    }, 3200);
  }, []);
  const dismissToast = useCallback((id: number) => {
    setToasts((prev) => prev.filter((item) => item.id !== id));
  }, []);

  // 跨项目恢复历史记录时暂存目标方法信息
  const pendingRestoreHistoryRef = useRef<db.CallHistory | null>(null);

  // Modal Dialog states
  const [showImportModal, setShowImportModal] = useState(false);
  const [importProjectType, setImportProjectType] = useState<'grpc' | 'restful' | 'soap'>('grpc');
  const [importSourceType, setImportSourceType] = useState<'file' | 'url'>('file');
  const [importProjName, setImportProjName] = useState('');
  const [importFile, setImportFile] = useState<File | null>(null);
  const [importURL, setImportURL] = useState('');
  const [importVersion, setImportVersion] = useState('');
  const [importLoading, setImportLoading] = useState(false);
  const [importError, setImportError] = useState('');
  const [restPayloadType, setRestPayloadType] = useState<'json' | 'form-data' | 'file'>('json');
  const [soapVersion, setSoapVersion] = useState<'soap11' | 'soap12'>('soap11');
  const [soapAction, setSoapAction] = useState<string>('');
  const [formItems, setFormItems] = useState<Array<{ key: string, value: string, type: 'text' | 'file' }>>([{ key: '', value: '', type: 'text' }]);

  const syncRequestJSONToFormItems = (jsonStr: string) => {
    try {
      const parsed = JSON.parse(jsonStr);
      if (Array.isArray(parsed)) {
        setFormItems(parsed.map(item => ({
          key: item.key || '',
          value: item.value || '',
          type: item.type === 'file' ? 'file' : 'text'
        })));
      } else {
        setFormItems([{ key: '', value: '', type: 'text' }]);
      }
    } catch (e) {
      setFormItems([{ key: '', value: '', type: 'text' }]);
    }
  };

  const getMethodBadgeClass = (method: string) => {
    switch (method.toUpperCase()) {
      case 'GET':
        return 'http-badge http-badge-get';
      case 'POST':
        return 'http-badge http-badge-post';
      case 'PUT':
        return 'http-badge http-badge-put';
      case 'DELETE':
        return 'http-badge http-badge-delete';
      case 'PATCH':
        return 'http-badge http-badge-patch';
      default:
        return 'http-badge';
    }
  };

  const handleFormItemChange = (index: number, field: 'key' | 'value' | 'type', val: string) => {
    const updated = [...formItems];
    updated[index] = { ...updated[index], [field]: val };
    setFormItems(updated);
    setRequestJSON(JSON.stringify(updated));
  };

  const addFormItemRow = () => {
    const updated = [...formItems, { key: '', value: '', type: 'text' as const }];
    setFormItems(updated);
    setRequestJSON(JSON.stringify(updated));
  };

  const removeFormItemRow = (index: number) => {
    let updated = formItems.filter((_, i) => i !== index);
    if (updated.length === 0) {
      updated = [{ key: '', value: '', type: 'text' as const }];
    }
    setFormItems(updated);
    setRequestJSON(JSON.stringify(updated));
  };

  const handleChooseFile = async (index: number) => {
    try {
      const filePath = await AppGo.SelectFile();
      if (filePath) {
        handleFormItemChange(index, 'value', filePath);
      }
    } catch (err) {
      console.error('Failed to select file:', err);
    }
  };

  const [showUpdateModal, setShowUpdateModal] = useState(false);
  const [updateFile, setUpdateFile] = useState<File | null>(null);
  const [updateLoading, setUpdateLoading] = useState(false);
  const [updateError, setUpdateError] = useState('');
  const [updateSourceType, setUpdateSourceType] = useState<'file' | 'url'>('file');
  const [updateURL, setUpdateURL] = useState('');
  const [updateVersion, setUpdateVersion] = useState('');

  // 项目版本管理状态
  const [projectVersions, setProjectVersions] = useState<db.ProjectVersion[]>([]);
  const [versionsLoading, setVersionsLoading] = useState(false);
  const [showVersionsModal, setShowVersionsModal] = useState(false);

  // Local folder import and update states
  const [importFolderLocalPath, setImportFolderLocalPath] = useState('');
  const [dragOverImport, setDragOverImport] = useState(false);
  const [updateFolderLocalPath, setUpdateFolderLocalPath] = useState('');
  const [dragOverUpdate, setDragOverUpdate] = useState(false);
  const [importFilePath, setImportFilePath] = useState('');
  const [updateFilePath, setUpdateFilePath] = useState('');



  const [showEnvModal, setShowEnvModal] = useState(false);
  const [editingEnv, setEditingEnv] = useState<Partial<db.Environment> | null>(null);
  const [envFormMetadata, setEnvFormMetadata] = useState<MetadataItem[]>([{ key: '', value: '' }]);
  const [projectEnvOverrides, setProjectEnvOverrides] = useState<Record<number, { port: number | string, basePath: string }>>({});
  const [projectOverrides, setProjectOverrides] = useState<Record<number, { port: number | string, basePath: string }>>({});

  const [showSaveExampleModal, setShowSaveExampleModal] = useState(false);
  const [exampleSaveName, setExampleSaveName] = useState('');
  const [saveMode, setSaveMode] = useState<'new' | 'overwrite'>('new');
  const [overwriteExampleId, setOverwriteExampleId] = useState<number | ''>('');

  const importProjNameRef = React.useRef(importProjName);
  useEffect(() => {
    importProjNameRef.current = importProjName;
  }, [importProjName]);



  // Load projects, environments and global history on mount
  useEffect(() => {
    loadProjects();
    loadEnvironments();
    loadGlobalHistory();

    const hasWailsRuntime = typeof window !== 'undefined' && Boolean((window as any).runtime);

    // Register Wails native file drop listener only when Wails runtime is present
    if (hasWailsRuntime) {
      OnFileDrop(async (x: number, y: number, paths: string[]) => {
        if (!paths || paths.length === 0) return;
        const filePath = paths[0];

        // Identify target zone by mouse coordinates
        const element = document.elementFromPoint(x, y);
        const isImportZone = !!element?.closest('#import-drop-zone');
        const isUpdateZone = !!element?.closest('#update-drop-zone');

        if (isImportZone) {
          setDragOverImport(false);
          try {
            const isDir = await AppGo.IsDirectory(filePath);
            if (isDir) {
              setImportFolderLocalPath(filePath);
              setImportFile(null);
              setImportFilePath('');
              if (!importProjNameRef.current.trim()) {
                const parts = filePath.split(/[/\\]/);
                const folderName = parts[parts.length - 1] || parts[parts.length - 2] || '';
                setImportProjName(folderName);
              }
            } else {
              setImportFilePath(filePath);
              setImportFile(null);
              setImportFolderLocalPath('');
              if (!importProjNameRef.current.trim()) {
                const parts = filePath.split(/[/\\]/);
                const fileName = parts[parts.length - 1] || '';
                const nameWithoutExt = fileName.replace(/\.[^/.]+$/, "");
                setImportProjName(nameWithoutExt);
              }
            }
          } catch (err) {
            console.error('Error handling dropped path for import:', err);
          }
        } else if (isUpdateZone) {
          setDragOverUpdate(false);
          try {
            const isDir = await AppGo.IsDirectory(filePath);
            if (isDir) {
              setUpdateFolderLocalPath(filePath);
              setUpdateFile(null);
              setUpdateFilePath('');
            } else {
              setUpdateFilePath(filePath);
              setUpdateFile(null);
              setUpdateFolderLocalPath('');
            }
          } catch (err) {
            console.error('Error handling dropped path for update:', err);
          }
        }
      }, false);
    }

    const preventDefault = (e: DragEvent) => {
      e.preventDefault();
    };
    window.addEventListener('dragover', preventDefault, false);
    window.addEventListener('drop', preventDefault, false);

    // 仅在 Wails 运行时环境下订阅后端进度事件，避免纯 Vite 浏览器预览报错
    let offBatchProgress: (() => void) | undefined;
    if (hasWailsRuntime) {
      offBatchProgress = EventsOn('batch:progress', (ev: BatchProgressState) => {
        if (ev) {
          setBatchProgress(ev);
        }
      });
    }

    return () => {
      if (hasWailsRuntime) {
        OnFileDropOff();
      }
      if (offBatchProgress) {
        offBatchProgress();
      }
      window.removeEventListener('dragover', preventDefault);
      window.removeEventListener('drop', preventDefault);
    };
  }, []);

  const loadProjectVersions = async (projectId: number) => {
    setVersionsLoading(true);
    try {
      const list = await AppGo.GetProjectVersions(projectId);
      setProjectVersions(list || []);
    } catch (err) {
      console.error('Failed to load project versions:', err);
      setProjectVersions([]);
    } finally {
      setVersionsLoading(false);
    }
  };

  // Load methods when selected project changes
  useEffect(() => {
    if (selectedProject) {
      loadMethods(selectedProject.id);
      loadProjectExamples(selectedProject.id);
      loadProjectVersions(selectedProject.id);
    } else {
      setMethods([]);
      setSelectedMethod(null);
      setProjectExamples([]);
      setProjectVersions([]);
    }
  }, [selectedProject]);

  // Load project-specific environment overrides (ports) in parallel
  useEffect(() => {
    const loadProjectOverrides = async () => {
      if (!selectedProject || envs.length === 0) {
        setProjectOverrides({});
        return;
      }
      try {
        const overridesMap: Record<number, { port: number | string; basePath: string }> = {};
        const allConfigs = await Promise.all(
          envs.map((env) => AppGo.GetProjectEnvConfigs(env.id).then((configs) => ({ envId: env.id, configs })))
        );
        for (const { envId, configs } of allConfigs) {
          const projectConfig = configs.find((cfg) => cfg.project_id === selectedProject.id);
          if (projectConfig) {
            overridesMap[envId] = {
              port: projectConfig.port > 0 ? projectConfig.port : '',
              basePath: projectConfig.base_path || ''
            };
          }
        }
        setProjectOverrides(overridesMap);
      } catch (err) {
        console.error('Failed to load project overrides:', err);
      }
    };
    loadProjectOverrides();
  }, [selectedProject, envs]);

  // Load examples when method changes
  useEffect(() => {
    if (selectedMethod) {
      loadExamples(selectedMethod.id);
    } else {
      setExamples([]);
    }
  }, [selectedMethod]);

  // Clear error underlines when selected method, example, tab, or editor changes
  useEffect(() => {
    if (editorView) {
      editorView.dispatch({
        effects: setErrorUnderline.of(null)
      });
    }
    setHasErrorUnderline(false);
  }, [selectedMethod, selectedExample, activeTab, editorView]);

  const loadProjects = async () => {
    try {
      const res = await AppGo.GetProtoProjects();
      setProjects(res || []);
      if (res && res.length > 0 && !selectedProject) {
        setSelectedProject(res[0]);
      }
    } catch (err) {
      console.error('Failed to load projects:', err);
    }
  };

  const loadEnvironments = async () => {
    try {
      const res = await AppGo.GetEnvironments();
      setEnvs(res || []);
      if (res && res.length > 0) {
        // Find Local Dev or set first
        const localDev = res.find(e => e.name === 'Local Dev') || res[0];
        setSelectedEnv(localDev);
      }
    } catch (err) {
      console.error('Failed to load environments:', err);
    }
  };

  const loadGlobalHistory = async () => {
    try {
      const res = await AppGo.GetCallHistory(0, 0, '', 0);
      setHistory(res || []);
    } catch (err) {
      console.error('Failed to load history:', err);
    }
  };

  const loadMethods = async (projId: number) => {
    try {
      const res = await AppGo.GetRPCMethods(projId);
      const list = res || [];
      setMethods(list);

      // 若存在待恢复的历史记录（跨项目跳转），方法列表加载后立即精确选中对应方法
      if (pendingRestoreHistoryRef.current) {
        const targetHistory = pendingRestoreHistoryRef.current;
        pendingRestoreHistoryRef.current = null;
        const matchedMethod = list.find(
          (m) =>
            m.id === targetHistory.method_id ||
            (m.service_name === targetHistory.service_name && m.method_name === targetHistory.method_name)
        );
        if (matchedMethod) {
          setSelectedMethod(matchedMethod);
        }
      }
    } catch (err) {
      console.error('Failed to load methods:', err);
    }
  };

  const loadExamples = async (methodId: number) => {
    try {
      const res = await AppGo.GetExamples(methodId);
      setExamples(res || []);
    } catch (err) {
      console.error('Failed to load examples:', err);
    }
  };

  const loadProjectExamples = async (projId: number) => {
    try {
      const res = await AppGo.GetProjectExamples(projId);
      setProjectExamples(res || []);
    } catch (err) {
      console.error('Failed to load project examples:', err);
    }
  };

  // File download helper using OS SaveFileDialog
  const handleSaveFile = async (defaultFilename: string, fileDataB64: string) => {
    try {
      const savedPath = await AppGo.SaveFile(defaultFilename, fileDataB64);
      if (savedPath) {
        console.log('File saved to:', savedPath);
      }
    } catch (err: any) {
      if (err && err.toString() !== 'user cancelled') {
        console.error('保存文件失败:', err);
      }
    }
  };

  // Browser Blob download helper
  const handleBrowserDownload = (filename: string, fileDataB64: string, contentType: string) => {
    try {
      const binaryStr = window.atob(fileDataB64);
      const len = binaryStr.length;
      const bytes = new Uint8Array(len);
      for (let i = 0; i < len; i++) {
        bytes[i] = binaryStr.charCodeAt(i);
      }
      const blob = new Blob([bytes], { type: contentType || 'application/octet-stream' });
      const url = URL.createObjectURL(blob);
      const a = document.createElement('a');
      a.href = url;
      a.download = filename || 'download_file';
      document.body.appendChild(a);
      a.click();
      document.body.removeChild(a);
      URL.revokeObjectURL(url);
    } catch (err) {
      console.error('浏览器下载失败:', err);
    }
  };

  const getFileResponseInfo = (jsonStr: string) => {
    if (!jsonStr) return null;
    try {
      const parsed = JSON.parse(jsonStr);
      if (parsed && parsed.__is_file__ === true) {
        return parsed;
      }
    } catch (e) {
      return null;
    }
    return null;
  };

  // Open modal helpers
  const handleOpenImportModal = () => {
    setImportProjName('');
    setImportVersion('');
    setImportFile(null);
    setImportFolderLocalPath('');
    setImportFilePath('');
    setImportURL('');
    setImportSourceType('file');
    setImportError('');
    setShowImportModal(true);
  };

  const handleOpenUpdateModal = () => {
    setUpdateVersion('');
    setUpdateFile(null);
    setUpdateFolderLocalPath('');
    setUpdateFilePath('');
    setUpdateURL('');
    setUpdateSourceType('file');
    setUpdateError('');
    setShowUpdateModal(true);
  };

  // Handle folder selection via native Wails dialog
  const handleSelectFolder = async (e: React.MouseEvent) => {
    e.stopPropagation();
    try {
      const selectedDir = await AppGo.SelectDirectory();
      if (selectedDir) {
        setImportFolderLocalPath(selectedDir);
        setImportFile(null);
        if (!importProjName.trim()) {
          const parts = selectedDir.split(/[/\\]/);
          const folderName = parts[parts.length - 1] || parts[parts.length - 2] || '';
          setImportProjName(folderName);
        }
      }
    } catch (err) {
      console.error('Failed to select directory:', err);
    }
  };

  const handleSelectFolderForUpdate = async (e: React.MouseEvent) => {
    e.stopPropagation();
    try {
      const selectedDir = await AppGo.SelectDirectory();
      if (selectedDir) {
        setUpdateFolderLocalPath(selectedDir);
        setUpdateFile(null);
      }
    } catch (err) {
      console.error('Failed to select directory for update:', err);
    }
  };

  // Helper to handle dropped file or directory path
  const handleDroppedFile = async (file: File) => {
    const filePath = (file as any).path;
    if (filePath) {
      try {
        const isDir = await AppGo.IsDirectory(filePath);
        if (isDir) {
          setImportFolderLocalPath(filePath);
          setImportFile(null);
          if (!importProjName.trim()) {
            const parts = filePath.split(/[/\\]/);
            const folderName = parts[parts.length - 1] || parts[parts.length - 2] || '';
            setImportProjName(folderName);
          }
        } else {
          setImportFile(file);
          setImportFolderLocalPath('');
          if (!importProjName.trim()) {
            const parts = filePath.split(/[/\\]/);
            const fileName = parts[parts.length - 1] || '';
            const nameWithoutExt = fileName.replace(/\.[^/.]+$/, "");
            setImportProjName(nameWithoutExt);
          }
        }
      } catch (err) {
        setImportFile(file);
        setImportFolderLocalPath('');
      }
    } else {
      setImportFile(file);
      setImportFolderLocalPath('');
    }
  };

  const handleDroppedFileForUpdate = async (file: File) => {
    const filePath = (file as any).path;
    if (filePath) {
      try {
        const isDir = await AppGo.IsDirectory(filePath);
        if (isDir) {
          setUpdateFolderLocalPath(filePath);
          setUpdateFile(null);
        } else {
          setUpdateFile(file);
          setUpdateFolderLocalPath('');
        }
      } catch (err) {
        setUpdateFile(file);
        setUpdateFolderLocalPath('');
      }
    } else {
      setUpdateFile(file);
      setUpdateFolderLocalPath('');
    }
  };

  // Import project
  const handleImportProject = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!importProjName.trim()) {
      setImportError('请输入项目名称。');
      return;
    }
    if (importSourceType === 'file' && !importFile && !importFolderLocalPath && !importFilePath) {
      setImportError('请选择一个文件、压缩包或本地文件夹。');
      return;
    }
    if (importSourceType === 'url' && !importURL.trim()) {
      setImportError('请输入 URL 配置文件地址。');
      return;
    }

    setImportLoading(true);
    setImportError('');

    try {
      if (importSourceType === 'url') {
        // Download and parse from URL
        const newProj = await AppGo.ImportProjectFromURL(
          importProjName,
          importURL.trim(),
          importProjectType,
          importVersion.trim()
        );
        setImportLoading(false);
        setShowImportModal(false);
        setImportProjName('');
        setImportVersion('');
        setImportURL('');
        
        await loadProjects();
        setSelectedProject(newProj);
      } else if (importFolderLocalPath) {
        if (importProjectType === 'restful') {
          throw new Error('RESTful 项目不支持从本地文件夹导入，请选择 Apifox JSON, OpenAPI JSON 或 SoapUI XML 文件。');
        }
        if (importProjectType === 'soap') {
          throw new Error('SOAP 项目不支持从本地文件夹导入，请选择 WSDL/XML、含外部 XSD 的 ZIP 压缩包、Apifox JSON 或 SoapUI XML。');
        }
        // Import from local directory
        const newProj = await AppGo.ImportProtoProjectFromDirectory(
          importProjName,
          importFolderLocalPath,
          importVersion.trim()
        );
        setImportLoading(false);
        setShowImportModal(false);
        setImportProjName('');
        setImportVersion('');
        setImportFolderLocalPath('');
        setImportFilePath('');
        
        await loadProjects();
        setSelectedProject(newProj);
      } else if (importFilePath) {
        // Import from local file path (dropped)
        const newProj = importProjectType === 'restful'
          ? await AppGo.ImportRestfulProjectFromFilePath(importProjName, importFilePath, importVersion.trim())
          : importProjectType === 'soap'
          ? await AppGo.ImportSOAPProjectFromFilePath(importProjName, importFilePath, importVersion.trim())
          : await AppGo.ImportProtoProjectFromFilePath(importProjName, importFilePath, importVersion.trim());
        setImportLoading(false);
        setShowImportModal(false);
        setImportProjName('');
        setImportVersion('');
        setImportFolderLocalPath('');
        setImportFilePath('');
        
        await loadProjects();
        setSelectedProject(newProj);
      } else if (importFile) {
        // Import from uploaded file
        const reader = new FileReader();
        reader.onload = async (event) => {
          try {
            const arrayBuffer = event.target?.result as ArrayBuffer;
            const bytes = new Uint8Array(arrayBuffer);
            let binary = '';
            const len = bytes.byteLength;
            for (let i = 0; i < len; i++) {
              binary += String.fromCharCode(bytes[i]);
            }
            const base64Data = window.btoa(binary);

            const newProj = importProjectType === 'restful'
              ? await AppGo.ImportRestfulProject(importProjName, importFile.name, base64Data, importVersion.trim())
              : importProjectType === 'soap'
              ? await AppGo.ImportSOAPProject(importProjName, importFile.name, base64Data, importVersion.trim())
              : await AppGo.ImportProtoProject(importProjName, importFile.name, base64Data, importVersion.trim());

            setImportLoading(false);
            setShowImportModal(false);
            setImportProjName('');
            setImportVersion('');
            setImportFile(null);
            
            await loadProjects();
            setSelectedProject(newProj);
          } catch (err: any) {
            setImportLoading(false);
            setImportError(err.toString() || '导入项目解析失败');
          }
        };

        reader.onerror = () => {
          setImportLoading(false);
          setImportError('读取文件失败。');
        };

        reader.readAsArrayBuffer(importFile);
      }
    } catch (err: any) {
      setImportLoading(false);
      setImportError(err.toString());
    }
  };

  // Update project
  const handleUpdateProject = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!selectedProject) {
      setUpdateError('项目未选中。');
      return;
    }
    if (updateSourceType === 'file' && !updateFile && !updateFolderLocalPath && !updateFilePath) {
      setUpdateError('请选择一个文件、压缩包或本地文件夹以更新项目。');
      return;
    }
    if (updateSourceType === 'url' && !updateURL.trim()) {
      setUpdateError('请输入 URL 配置文件地址。');
      return;
    }

    setUpdateLoading(true);
    setUpdateError('');

    const isRestful = selectedProject.project_type === 'restful';
    const isSOAP = selectedProject.project_type === 'soap';

    try {
      if (updateSourceType === 'url') {
        const updatedProj = await AppGo.UpdateProjectFromURL(
          selectedProject.id,
          updateURL.trim(),
          selectedProject.project_type,
          updateVersion.trim()
        );
        setUpdateLoading(false);
        setShowUpdateModal(false);
        setUpdateURL('');
        setUpdateVersion('');
        
        await loadProjects();
        
        setSelectedProject(null);
        setTimeout(() => {
          setSelectedProject(updatedProj);
        }, 50);
      } else if (updateFolderLocalPath) {
        if (isRestful || isSOAP) {
          throw new Error(`${isSOAP ? 'SOAP' : 'RESTful'} 项目不支持从本地文件夹更新。`);
        }
        const updatedProj = await AppGo.UpdateProtoProjectFromDirectory(
          selectedProject.id,
          updateFolderLocalPath,
          updateVersion.trim()
        );

        setUpdateLoading(false);
        setShowUpdateModal(false);
        setUpdateVersion('');
        setUpdateFolderLocalPath('');
        setUpdateFilePath('');
        
        await loadProjects();
        
        setSelectedProject(null);
        setTimeout(() => {
          setSelectedProject(updatedProj);
        }, 50);
      } else if (updateFilePath) {
        const updatedProj = isRestful
          ? await AppGo.UpdateRestfulProjectFromFilePath(selectedProject.id, updateFilePath, updateVersion.trim())
          : isSOAP
          ? await AppGo.UpdateSOAPProjectFromFilePath(selectedProject.id, updateFilePath, updateVersion.trim())
          : await AppGo.UpdateProtoProjectFromFilePath(selectedProject.id, updateFilePath, updateVersion.trim());

        setUpdateLoading(false);
        setShowUpdateModal(false);
        setUpdateVersion('');
        setUpdateFolderLocalPath('');
        setUpdateFilePath('');
        
        await loadProjects();
        
        setSelectedProject(null);
        setTimeout(() => {
          setSelectedProject(updatedProj);
        }, 50);
      } else if (updateFile) {
        const reader = new FileReader();
        reader.onload = async (event) => {
          try {
            const arrayBuffer = event.target?.result as ArrayBuffer;
            const bytes = new Uint8Array(arrayBuffer);
            let binary = '';
            const len = bytes.byteLength;
            for (let i = 0; i < len; i++) {
              binary += String.fromCharCode(bytes[i]);
            }
            const base64Data = window.btoa(binary);

            const updatedProj = isRestful
              ? await AppGo.UpdateRestfulProject(selectedProject.id, updateFile.name, base64Data, updateVersion.trim())
              : isSOAP
              ? await AppGo.UpdateSOAPProject(selectedProject.id, updateFile.name, base64Data, updateVersion.trim())
              : await AppGo.UpdateProtoProject(selectedProject.id, updateFile.name, base64Data, updateVersion.trim());

            setUpdateLoading(false);
            setShowUpdateModal(false);
            setUpdateVersion('');
            setUpdateFile(null);
            
            await loadProjects();
            
            setSelectedProject(null);
            setTimeout(() => {
              setSelectedProject(updatedProj);
            }, 50);
          } catch (err: any) {
            setUpdateLoading(false);
            setUpdateError(err.toString() || '更新项目解析失败');
          }
        };

        reader.onerror = () => {
          setUpdateLoading(false);
          setUpdateError('读取文件失败。');
        };

        reader.readAsArrayBuffer(updateFile);
      }
    } catch (err: any) {
      setUpdateLoading(false);
      setUpdateError(err.toString());
    }
  };


  // 持久化侧栏开关与拖拽分栏尺寸
  useEffect(() => {
    try {
      localStorage.setItem(LAYOUT_STORAGE_KEYS.showLeft, String(showLeftSidebar));
      localStorage.setItem(LAYOUT_STORAGE_KEYS.showRight, String(showHistory));
      localStorage.setItem(LAYOUT_STORAGE_KEYS.leftWidth, String(leftSidebarWidth));
      localStorage.setItem(LAYOUT_STORAGE_KEYS.rightWidth, String(rightSidebarWidth));
      localStorage.setItem(LAYOUT_STORAGE_KEYS.requestRatio, String(requestPanelRatio));
    } catch {
      // 忽略本地存储写入异常
    }
  }, [showLeftSidebar, showHistory, leftSidebarWidth, rightSidebarWidth, requestPanelRatio]);

  // 拖拽分隔条实时调整分栏宽度
  useEffect(() => {
    if (!draggingSplit) return;

    const handleMouseMove = (e: MouseEvent) => {
      if (draggingSplit === 'left') {
        const nextWidth = Math.min(460, Math.max(220, e.clientX));
        setLeftSidebarWidth(nextWidth);
      } else if (draggingSplit === 'right') {
        const nextWidth = Math.min(460, Math.max(260, window.innerWidth - e.clientX));
        setRightSidebarWidth(nextWidth);
      } else if (draggingSplit === 'center' && workspacePanelsRef.current) {
        const rect = workspacePanelsRef.current.getBoundingClientRect();
        if (rect.width > 0) {
          const pct = ((e.clientX - rect.left) / rect.width) * 100;
          setRequestPanelRatio(Math.min(72, Math.max(28, Math.round(pct * 10) / 10)));
        }
      }
    };

    const handleMouseUp = () => {
      setDraggingSplit(null);
      document.body.style.cursor = '';
      document.body.style.userSelect = '';
    };

    document.body.style.cursor = 'col-resize';
    document.body.style.userSelect = 'none';
    window.addEventListener('mousemove', handleMouseMove);
    window.addEventListener('mouseup', handleMouseUp);

    return () => {
      document.body.style.cursor = '';
      document.body.style.userSelect = '';
      window.removeEventListener('mousemove', handleMouseMove);
      window.removeEventListener('mouseup', handleMouseUp);
    };
  }, [draggingSplit]);

  // 切换历史筛选或搜索词时重置分页
  useEffect(() => {
    setHistoryCurrentPage(1);
  }, [historySearch, historyFilter]);

  // Delete project
  const handleDeleteProject = (id: number) => {
    const target = projects.find(p => p.id === id);
    setConfirmState({
      open: true,
      title: '删除项目',
      message: `确定要删除项目 "${target?.name || ''}" 吗？关联的方法、预设样例和调用历史都将被级联删除，且无法恢复。`,
      confirmText: '确认删除',
      variant: 'danger',
      onConfirm: async () => {
        setConfirmState(null);
        try {
          await AppGo.DeleteProtoProject(id);
          setSelectedProject(null);
          setSelectedMethod(null);
          setSelectedExample(null);
          setBatchResult(null);
          await loadProjects();
          await loadGlobalHistory();
          showToast('success', '项目已删除');
        } catch (err) {
          showToast('error', '删除失败: ' + err);
        }
      },
    });
  };

  // Method select
  const handleSelectMethod = async (method: db.RPCMethod) => {
    setSelectedMethod(method);
    setActiveTab('request');
    setResponseTab('single');
    setResponseJSON('');
    setResponseStatus('');
    setResponseError('');
    setResponseElapsed(null);
    setBatchError('');
    try {
      const template = await AppGo.GenerateRequestTemplate(method.id);
      setRequestJSON(template);
      if (selectedProject?.project_type === 'restful') {
        const payloadType = (method.request_type || 'json') as 'json' | 'form-data' | 'file';
        setRestPayloadType(payloadType);
        if (payloadType !== 'json') {
          syncRequestJSONToFormItems(template);
        }
      } else if (selectedProject?.project_type === 'soap') {
        setSoapVersion(method.request_type === 'soap12' ? 'soap12' : 'soap11');
        const meta = parseSOAPMethodMeta(method.response_type);
        setSoapAction(meta.soap_action || '');
      }
    } catch (err: any) {
      setRequestJSON('{\n  \n}');
      setResponseError('生成请求报文模板失败: ' + (err.message || String(err)));
      console.error('Failed to generate template:', err);
    }
  };

  // Metadata convertors（过滤掉已勾选禁用的条目）
  const getMetadataJSON = (items: MetadataItem[]): string => {
    const obj: Record<string, string> = {};
    for (const item of items) {
      if (item.enabled !== false && item.key.trim()) {
        obj[item.key.trim()] = item.value;
      }
    }
    return JSON.stringify(obj);
  };

  const parseMetadataJSON = (jsonStr: string): MetadataItem[] => {
    if (!jsonStr || jsonStr === '{}') return [{ key: '', value: '', enabled: true }];
    try {
      const obj = JSON.parse(jsonStr);
      const items = Object.entries(obj).map(([key, value]) => ({
        key,
        value: String(value),
        enabled: true,
      }));
      return items.length > 0 ? items : [{ key: '', value: '', enabled: true }];
    } catch {
      return [{ key: '', value: '', enabled: true }];
    }
  };

  // 在光标或选区位置插入动态模板变量
  const insertTemplateVariable = (token: string) => {
    if (editorView) {
      const sel = editorView.state.selection.main;
      editorView.dispatch({
        changes: { from: sel.from, to: sel.to, insert: token },
        selection: { anchor: sel.from + token.length },
      });
      editorView.focus();
      showToast('info', `已插入变量 ${token}`);
      return;
    }
    setRequestJSON((prev) => `${prev}${token}`);
  };

  // 重置请求体为默认生成的报文模板
  const handleResetTemplate = async () => {
    if (!selectedMethod) return;
    try {
      const template = await AppGo.GenerateRequestTemplate(selectedMethod.id);
      setRequestJSON(template);
      if (selectedProject?.project_type === 'restful') {
        const payloadType = (selectedMethod.request_type || 'json') as 'json' | 'form-data' | 'file';
        setRestPayloadType(payloadType);
        if (payloadType !== 'json') {
          syncRequestJSONToFormItems(template);
        }
      }
      showToast('info', '已重置为默认请求模板');
    } catch (err: any) {
      showToast('error', '重置模板失败: ' + (err?.message || String(err)));
    }
  };

  // 复制请求 JSON
  const handleCopyRequest = () => {
    if (!requestJSON) return;
    navigator.clipboard.writeText(requestJSON);
    setCopiedRequest(true);
    setTimeout(() => setCopiedRequest(false), 1800);
  };

  // 清空响应结果
  const handleClearResponse = () => {
    setResponseJSON('');
    setResponseStatus('');
    setResponseError('');
    setResponseElapsed(null);
  };

  // 打开环境管理弹窗（默认自动选中当前环境，开箱即改）
  const openEnvModal = async (targetEnv?: db.Environment | null) => {
    const envToEdit = targetEnv !== undefined ? targetEnv : (selectedEnv || envs[0] || null);
    setShowEnvModal(true);
    if (envToEdit) {
      setEditingEnv(envToEdit);
      setEnvFormMetadata(parseMetadataJSON(envToEdit.metadata_json));
      try {
        const configs = await AppGo.GetProjectEnvConfigs(envToEdit.id);
        const overrides: Record<number, { port: number | string; basePath: string }> = {};
        configs.forEach((cfg) => {
          overrides[cfg.project_id] = {
            port: cfg.port > 0 ? cfg.port : '',
            basePath: cfg.base_path || '',
          };
        });
        setProjectEnvOverrides(overrides);
      } catch (err) {
        console.error('Failed to load overrides:', err);
        setProjectEnvOverrides({});
      }
    } else {
      setEditingEnv({});
      setEnvFormMetadata([{ key: '', value: '', enabled: true }]);
      setProjectEnvOverrides({});
    }
  };

  // Format Request JSON or XML
  const handleFormatJSON = () => {
    if (!requestJSON || requestJSON.trim() === '') return;
    if (selectedProject?.project_type === 'soap') {
      const formatted = formatXml(requestJSON);
      setRequestJSON(formatted);
      setResponseError('');
      setHasErrorUnderline(false);
      return;
    }
    try {
      const parsed = JSON.parse(requestJSON);
      const formatted = JSON.stringify(parsed, null, 2);
      setRequestJSON(formatted);
      
      // Clear error state and decorations
      setResponseError('');
      if (editorView) {
        editorView.dispatch({
          effects: setErrorUnderline.of(null)
        });
      }
      setHasErrorUnderline(false);
    } catch (err: any) {
      setResponseStatus('CLIENT_ERROR');
      setResponseError('JSON 格式化错误: ' + err.message);
      
      if (editorView) {
        const errorPos = findJsonErrorPosition(requestJSON, err.message);
        if (errorPos) {
          editorView.dispatch({
            effects: setErrorUnderline.of(errorPos)
          });
          setHasErrorUnderline(true);
          editorView.dispatch({
            selection: { anchor: errorPos.from, head: errorPos.to },
            scrollIntoView: true
          });
        }
      }
    }
  };

  // 校验请求 JSON（兼容 {{uuid}}、{{seq}}、{{index}}、{{timestamp}} 与环境变量）
  const validateRequestJSONTemplate = (): boolean => {
    if (!selectedEnv) return false;
    try {
      let renderedJSON = requestJSON;
      const envVars: Record<string, string> = {};
      if (selectedEnv.metadata_json && selectedEnv.metadata_json !== '{}') {
        try {
          const obj = JSON.parse(selectedEnv.metadata_json);
          Object.assign(envVars, obj);
        } catch (e) {
          console.error('Failed to parse env metadata:', e);
        }
      }

      renderedJSON = renderedJSON.replace(/\{\{\s*uuid\s*\}\}/gi, '00000000-0000-0000-0000-000000000000');
      renderedJSON = renderedJSON.replace(/\{\{\s*(seq|index)\s*\}\}/gi, '1');
      renderedJSON = renderedJSON.replace(/\{\{\s*timestamp\s*\}\}/gi, '1700000000000');
      renderedJSON = renderedJSON.replace(/\{\{\s*([a-zA-Z0-9_\-]+)\s*\}\}/g, (match, varName) => {
        if (varName in envVars) {
          return envVars[varName];
        }
        return match;
      });

      if (selectedProject?.project_type === 'soap') {
        const xmlErr = validateXml(renderedJSON);
        if (xmlErr) {
          setResponseTab('single');
          setResponseStatus('CLIENT_ERROR');
          setResponseError('XML 语法错误: ' + xmlErr);
          setResponseJSON('');
          return false;
        }
        return true;
      }

      if (selectedProject?.project_type !== 'restful' || restPayloadType === 'json') {
        JSON.parse(renderedJSON);
      }
      return true;
    } catch (err: any) {
      setResponseTab('single');
      setResponseStatus('CLIENT_ERROR');
      setResponseError('JSON 语法错误: ' + err.message);
      setResponseJSON('');

      if (editorView) {
        let origMsg = err.message;
        try {
          JSON.parse(requestJSON);
        } catch (origErr: any) {
          origMsg = origErr.message;
        }
        const errorPos = findJsonErrorPosition(requestJSON, origMsg);
        if (errorPos) {
          editorView.dispatch({
            effects: setErrorUnderline.of(errorPos)
          });
          setHasErrorUnderline(true);
          editorView.dispatch({
            selection: { anchor: errorPos.from, head: errorPos.to },
            scrollIntoView: true
          });
        }
      }
      return false;
    }
  };

  // Run gRPC or RESTful call
  const handleInvoke = async () => {
    if (!selectedMethod || !selectedEnv) return;
    if (!validateRequestJSONTemplate()) return;

    setResponseTab('single');
    setLoading(true);
    setResponseJSON('');
    setResponseStatus('');
    setResponseError('');
    setResponseElapsed(null);

    const metaJSON = getMetadataJSON(metadataItems);

    try {
      const res = selectedProject?.project_type === 'restful'
        ? await AppGo.InvokeRESTful(
            selectedMethod.id,
            selectedEnv.id,
            requestJSON,
            metaJSON
          )
        : selectedProject?.project_type === 'soap'
        ? await AppGo.InvokeSOAP(
            selectedMethod.id,
            selectedEnv.id,
            requestJSON,
            metaJSON,
            soapVersion,
            soapAction
          )
        : await AppGo.InvokeGRPC(
            selectedMethod.id,
            selectedEnv.id,
            requestJSON,
            metaJSON
          );

      setResponseStatus(res.grpc_status);
      setResponseError(res.error_message);
      setResponseJSON(res.response_json);
      setResponseElapsed(res.elapsed_ms);

      // Auto-trigger file save dialog if response is a file stream
      if (res.response_json) {
        try {
          const parsed = JSON.parse(res.response_json);
          if (parsed && parsed.__is_file__ === true && parsed.file_data_b64) {
            handleSaveFile(parsed.file_name || 'download_file', parsed.file_data_b64);
          }
        } catch (e) {
          // Normal JSON or string
        }
      }

      // Reload global history to include the new one
      await loadGlobalHistory();
      setHistoryCurrentPage(1);
    } catch (err: any) {
      setResponseStatus('SYSTEM_ERROR');
      setResponseError(err.toString());
    } finally {
      setLoading(false);
    }
  };

  // 打开批量并发请求配置弹窗
  const handleOpenBatchModal = () => {
    if (!selectedMethod || !selectedEnv) return;
    if (batchRunning) {
      setResponseTab('batch');
      return;
    }
    if (!validateRequestJSONTemplate()) {
      showToast('error', selectedProject?.project_type === 'soap' ? '请先修正请求 XML 语法错误' : '请先修正请求 JSON 语法错误');
      return;
    }
    setShowBatchModal(true);
  };

  // 执行批量并发调用
  const executeBatchInvoke = async (config: BatchConfigValues) => {
    if (!selectedMethod || !selectedEnv) return;
    if (!validateRequestJSONTemplate()) return;

    setBatchConfig(config);
    try {
      localStorage.setItem(BATCH_CONFIG_STORAGE_KEY, JSON.stringify(config));
    } catch {
      // 忽略存储异常
    }

    setShowBatchModal(false);
    setResponseTab('batch');
    setBatchRunning(true);
    setBatchError('');
    setBatchProgress({
      completed_count: 0,
      total_requests: config.totalRequests,
      success_count: 0,
      failure_count: 0,
      elapsed_ms: 0,
    });

    const metaJSON = getMetadataJSON(metadataItems);
    const reqPayload = new main.BatchInvokeRequest({
      method_id: selectedMethod.id,
      environment_id: selectedEnv.id,
      request_json: requestJSON,
      metadata_json: metaJSON,
      request_type: selectedProject?.project_type === 'restful' ? restPayloadType : '',
      soap_version: selectedProject?.project_type === 'soap' ? soapVersion : '',
      soap_action: selectedProject?.project_type === 'soap' ? soapAction : '',
      total_requests: config.totalRequests,
      concurrency: config.concurrency,
      delay_ms: config.delayMs,
      save_history: config.saveHistory,
    });

    try {
      const res = await AppGo.BatchInvoke(reqPayload);
      setBatchResult(res);
      if (config.saveHistory) {
        await loadGlobalHistory();
        setHistoryCurrentPage(1);
      }
      if (res.cancelled) {
        showToast('info', `批量请求已中断（已完成 ${res.completed_count}/${res.total_requests}）`);
      } else if (res.failure_count === 0) {
        showToast('success', `批量请求完成：${res.success_count}/${res.total_requests} 全部成功，QPS ${res.qps.toFixed(1)}`);
      } else {
        showToast('info', `批量请求完成：成功 ${res.success_count}，失败 ${res.failure_count}`);
      }
    } catch (err: any) {
      const msg = err?.message || String(err);
      setBatchError(msg);
      showToast('error', '批量请求失败: ' + msg);
    } finally {
      setBatchRunning(false);
    }
  };

  const handleCancelBatch = async () => {
    try {
      await AppGo.CancelBatchInvoke();
    } catch (err) {
      console.error('Failed to cancel batch invoke:', err);
    }
  };

  // Direct Save on Ctrl+S
  const handleDirectSave = async () => {
    if (!selectedMethod) return;
    if (selectedExample) {
      try {
        const metaJSON = getMetadataJSON(metadataItems);
        const batchJSON = batchResult ? JSON.stringify(batchResult) : '';
        const updatedEx = await AppGo.SaveExample(
          selectedExample.id,
          selectedMethod.id,
          selectedExample.name,
          requestJSON,
          metaJSON,
          responseJSON,
          batchJSON
        );
        // Refresh examples list
        await loadExamples(selectedMethod.id);
        if (selectedProject) await loadProjectExamples(selectedProject.id);
        
        // Update selectedExample state with the newly saved example values
        setSelectedExample(updatedEx);
        showToast('success', `已保存样例 "${updatedEx.name}"`);
      } catch (err: any) {
        showToast('error', '保存样例失败: ' + err);
      }
    } else {
      // If no example is selected, open the save example modal
      openSaveExampleModal();
    }
  };

  const handleDirectSaveRef = React.useRef(handleDirectSave);
  useEffect(() => {
    handleDirectSaveRef.current = handleDirectSave;
  }, [handleDirectSave]);

  const handleInvokeRef = React.useRef(handleInvoke);
  useEffect(() => {
    handleInvokeRef.current = handleInvoke;
  }, [handleInvoke]);

  const handleFormatJSONRef = React.useRef(handleFormatJSON);
  useEffect(() => {
    handleFormatJSONRef.current = handleFormatJSON;
  }, [handleFormatJSON]);

  // 全局快捷键：Ctrl+S 保存样例、Ctrl+Enter 发送请求、Ctrl+K 聚焦搜索、Shift+Alt+F 格式化、Esc 关闭弹窗
  useEffect(() => {
    const handleKeyDown = (e: KeyboardEvent) => {
      const hasAnyModalOpen =
        !!confirmState?.open ||
        showImportModal ||
        showUpdateModal ||
        showEnvModal ||
        showSaveExampleModal ||
        showBatchModal;

      if ((e.ctrlKey || e.metaKey) && (e.key === 's' || e.key === 'S')) {
        e.preventDefault();
        e.stopPropagation();
        handleDirectSaveRef.current();
      } else if ((e.ctrlKey || e.metaKey) && e.key === 'Enter') {
        if (!hasAnyModalOpen && selectedMethod && selectedEnv && !loading && !batchRunning) {
          e.preventDefault();
          e.stopPropagation();
          handleInvokeRef.current();
        }
      } else if ((e.ctrlKey || e.metaKey) && (e.key === 'k' || e.key === 'K')) {
        e.preventDefault();
        e.stopPropagation();
        setShowLeftSidebar(true);
        setTimeout(() => {
          searchInputRef.current?.focus();
          searchInputRef.current?.select();
        }, 30);
      } else if (e.shiftKey && e.altKey && (e.key === 'f' || e.key === 'F')) {
        if (!hasAnyModalOpen && activeTab === 'request') {
          e.preventDefault();
          e.stopPropagation();
          handleFormatJSONRef.current();
        }
      } else if (e.key === 'Escape') {
        if (confirmState?.open) {
          setConfirmState(null);
          return;
        }
        if (hasAnyModalOpen) {
          setShowImportModal(false);
          setShowUpdateModal(false);
          setShowEnvModal(false);
          setShowSaveExampleModal(false);
          setShowBatchModal(false);
          return;
        }
        if (document.activeElement === searchInputRef.current && searchQuery) {
          setSearchQuery('');
        }
      }
    };
    window.addEventListener('keydown', handleKeyDown, true);
    return () => {
      window.removeEventListener('keydown', handleKeyDown, true);
    };
  }, [
    confirmState,
    showImportModal,
    showUpdateModal,
    showEnvModal,
    showSaveExampleModal,
    showBatchModal,
    selectedMethod,
    selectedEnv,
    loading,
    batchRunning,
    activeTab,
    searchQuery,
  ]);

  const openSaveExampleModal = () => {
    if (selectedExample) {
      setSaveMode('overwrite');
      setOverwriteExampleId(selectedExample.id);
      setExampleSaveName(selectedExample.name);
    } else {
      setSaveMode('new');
      if (examples && examples.length > 0) {
        setOverwriteExampleId(examples[0].id);
      } else {
        setOverwriteExampleId('');
      }
      setExampleSaveName('');
    }
    setShowSaveExampleModal(true);
  };

  // Save Example
  const handleSaveExample = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!selectedMethod || !exampleSaveName.trim()) return;

    try {
      const metaJSON = getMetadataJSON(metadataItems);
      const batchJSON = batchResult ? JSON.stringify(batchResult) : '';
      const targetId = saveMode === 'overwrite' && overwriteExampleId !== '' ? Number(overwriteExampleId) : 0;
      const savedEx = await AppGo.SaveExample(
        targetId,
        selectedMethod.id,
        exampleSaveName,
        requestJSON,
        metaJSON,
        responseJSON, // Optional, save response as a reference
        batchJSON
      );

      setShowSaveExampleModal(false);
      setExampleSaveName('');
      setSaveMode('new');
      setOverwriteExampleId('');
      await loadExamples(selectedMethod.id);
      if (selectedProject) await loadProjectExamples(selectedProject.id);
      setSelectedExample(savedEx);
      showToast('success', `样例 "${savedEx.name}" 已保存`);
    } catch (err) {
      showToast('error', '保存样例失败: ' + err);
    }
  };

  // Load Saved Example
  const handleLoadExample = (ex: db.RequestExample) => {
    setRequestJSON(ex.request_json);
    setMetadataItems(parseMetadataJSON(ex.metadata_json));
    setSelectedExample(ex);
    if (selectedProject?.project_type === 'restful' && selectedMethod) {
      const payloadType = (selectedMethod.request_type || 'json') as 'json' | 'form-data' | 'file';
      setRestPayloadType(payloadType);
      if (payloadType !== 'json') {
        syncRequestJSONToFormItems(ex.request_json);
      }
    }
    if (ex.response_example_json) {
      setResponseJSON(ex.response_example_json);
      setResponseStatus('LOADED_EXAMPLE');
      setResponseError('');
      setResponseElapsed(null);
    }
    if (ex.batch_result_json) {
      try {
        const parsedBatch = main.BatchCallResult.createFrom(JSON.parse(ex.batch_result_json));
        setBatchResult(parsedBatch);
        setBatchError('');
        setResponseTab('batch');
      } catch {
        setBatchResult(null);
        setResponseTab('single');
      }
    } else {
      setBatchResult(null);
      setResponseTab('single');
    }
    setActiveTab('request');
  };

  // Load Example from sidebar tree (also selects the method)
  const handleSelectExample = (ex: db.RequestExample, method: db.RPCMethod) => {
    setSelectedMethod(method);
    setActiveTab('request');
    setResponseJSON('');
    setResponseStatus('');
    setResponseError('');
    setResponseElapsed(null);
    // Populate with example data
    setRequestJSON(ex.request_json);
    setMetadataItems(parseMetadataJSON(ex.metadata_json));
    setSelectedExample(ex);
    if (selectedProject?.project_type === 'restful') {
      const payloadType = (method.request_type || 'json') as 'json' | 'form-data' | 'file';
      setRestPayloadType(payloadType);
      if (payloadType !== 'json') {
        syncRequestJSONToFormItems(ex.request_json);
      }
    } else if (selectedProject?.project_type === 'soap') {
      setSoapVersion(method.request_type === 'soap12' ? 'soap12' : 'soap11');
      const meta = parseSOAPMethodMeta(method.response_type);
      setSoapAction(meta.soap_action || '');
    }
    if (ex.response_example_json) {
      setResponseJSON(ex.response_example_json);
      setResponseStatus('LOADED_EXAMPLE');
    }
    if (ex.batch_result_json) {
      try {
        const parsedBatch = main.BatchCallResult.createFrom(JSON.parse(ex.batch_result_json));
        setBatchResult(parsedBatch);
        setBatchError('');
        setResponseTab('batch');
      } catch {
        setBatchResult(null);
        setResponseTab('single');
      }
    } else {
      setBatchResult(null);
      setResponseTab('single');
    }
    // Also reload method-level examples tab
    loadExamples(method.id);
  };

  // Delete Example
  const handleDeleteExample = (e: React.MouseEvent, id: number, exName?: string) => {
    e.stopPropagation();
    setConfirmState({
      open: true,
      title: '删除预设样例',
      message: `确定要删除预设样例${exName ? ` "${exName}"` : ''} 吗？`,
      confirmText: '确认删除',
      variant: 'danger',
      onConfirm: async () => {
        setConfirmState(null);
        try {
          await AppGo.DeleteExample(id);
          if (selectedExample?.id === id) setSelectedExample(null);
          if (selectedMethod) {
            await loadExamples(selectedMethod.id);
          }
          if (selectedProject) await loadProjectExamples(selectedProject.id);
          showToast('success', '样例已删除');
        } catch (err) {
          showToast('error', '删除失败: ' + err);
        }
      },
    });
  };

  const handleSwitchVersion = async (versionID: number) => {
    if (!selectedProject) return;
    try {
      const updatedProj = await AppGo.SwitchProjectVersion(selectedProject.id, versionID);
      await loadProjects();
      setSelectedMethod(null);
      setSelectedExample(null);
      setSelectedProject(updatedProj);
      showToast('success', `已切换至版本 ${updatedProj.current_version}`);
    } catch (err: any) {
      showToast('error', '切换版本失败: ' + err);
      throw err;
    }
  };

  const handleRenameVersion = async (versionID: number, newVersion: string) => {
    if (!selectedProject) return;
    const renamed = await AppGo.RenameProjectVersion(selectedProject.id, versionID, newVersion);
    await loadProjects();
    await loadProjectVersions(selectedProject.id);
    if (selectedProject.current_version_id === versionID) {
      setSelectedProject({
        ...selectedProject,
        current_version: renamed.version,
      } as db.ProtoProject);
    }
    showToast('success', `版本号已修改为 ${renamed.version}`);
  };

  const handleDeleteVersion = (version: db.ProjectVersion) => {
    if (!selectedProject) return;
    const projectId = selectedProject.id;
    setConfirmState({
      open: true,
      title: '删除历史版本',
      message: `确定要删除版本 "${version.version}" 吗？该操作不可恢复。`,
      confirmText: '确认删除',
      variant: 'danger',
      onConfirm: async () => {
        setConfirmState(null);
        try {
          await AppGo.DeleteProjectVersion(projectId, version.id);
          await loadProjectVersions(projectId);
          showToast('success', `已删除版本 ${version.version}`);
        } catch (err: any) {
          showToast('error', '删除版本失败: ' + err);
        }
      },
    });
  };

  const handleExportVersionZip = async (version: db.ProjectVersion) => {
    if (!selectedProject) return;
    try {
      const b64Data = await AppGo.ExportProjectVersionZip(selectedProject.id, version.id);
      const base64Response = await fetch(`data:application/zip;base64,${b64Data}`);
      const blob = await base64Response.blob();
      const url = URL.createObjectURL(blob);
      const a = document.createElement('a');
      a.href = url;
      a.download = `${selectedProject.name}_${version.version}_export.zip`;
      document.body.appendChild(a);
      a.click();
      document.body.removeChild(a);
      URL.revokeObjectURL(url);
      showToast('success', `版本 ${version.version} 导出成功`);
    } catch (err: any) {
      showToast('error', '导出版本失败: ' + err);
    }
  };

  // Export project with examples as a ZIP file
  const handleExportProjectZip = () => {
    if (!selectedProject) return;
    const targetProject = selectedProject;
    setConfirmState({
      open: true,
      title: '导出项目压缩包',
      message: `是否确认导出整个项目 "${targetProject.name}"（包含接口定义与全部预设样例）？`,
      confirmText: '开始导出',
      variant: 'primary',
      onConfirm: async () => {
        setConfirmState(null);
        try {
          const b64Data = await (AppGo as any).ExportProtoProjectZip(targetProject.id);
          const base64Response = await fetch(`data:application/zip;base64,${b64Data}`);
          const blob = await base64Response.blob();
          const url = URL.createObjectURL(blob);
          const a = document.createElement('a');
          a.href = url;
          a.download = `${targetProject.name}_export.zip`;
          document.body.appendChild(a);
          a.click();
          document.body.removeChild(a);
          URL.revokeObjectURL(url);
          showToast('success', '项目导出成功');
        } catch (err) {
          showToast('error', '导出项目失败: ' + err);
        }
      },
    });
  };

  // Export and Import Examples
  const handleExportExamples = async () => {
    if (!selectedProject) return;
    try {
      const jsonStr = await (AppGo as any).ExportProjectExamples(selectedProject.id);
      const blob = new Blob([jsonStr], { type: 'application/json' });
      const url = URL.createObjectURL(blob);
      const a = document.createElement('a');
      a.href = url;
      a.download = `${selectedProject.name}_presets.json`;
      document.body.appendChild(a);
      a.click();
      document.body.removeChild(a);
      URL.revokeObjectURL(url);
      showToast('success', '预设样例已导出');
    } catch (err) {
      showToast('error', '导出样例失败: ' + err);
    }
  };

  const handleImportExamplesClick = () => {
    document.getElementById('import-presets-file-input')?.click();
  };

  const handleImportExamples = async (e: React.ChangeEvent<HTMLInputElement>) => {
    const file = e.target.files?.[0];
    if (!file || !selectedProject) return;

    const reader = new FileReader();
    reader.onload = async (event) => {
      try {
        const content = event.target?.result as string;
        const count = await (AppGo as any).ImportProjectExamples(selectedProject.id, content);
        showToast('success', `成功导入/更新了 ${count} 个预设样例`);
        await loadProjectExamples(selectedProject.id);
        if (selectedMethod) {
          await loadExamples(selectedMethod.id);
        }
      } catch (err: any) {
        showToast('error', '导入样例失败: ' + err);
      }
    };
    reader.readAsText(file);
    e.target.value = '';
  };

  // Restore history record (支持跨项目精准还原接口与环境，以及批量调用结果整体还原)
  const handleRestoreHistory = (h: db.CallHistory) => {
    setActiveHistoryId(h.id);
    setRequestJSON(h.request_json);
    setMetadataItems(parseMetadataJSON(h.metadata_json));
    setSelectedExample(null);
    setActiveTab('request');

    if (h.is_batch) {
      try {
        const parsedBatch = main.BatchCallResult.createFrom(JSON.parse(h.response_json));
        setBatchResult(parsedBatch);
        setBatchError('');
        setResponseTab('batch');
      } catch {
        setBatchResult(null);
        setBatchError('批量历史结果解析失败');
        setResponseTab('batch');
      }
      setResponseJSON('');
      setResponseStatus('');
      setResponseError('');
      setResponseElapsed(null);
    } else {
      setResponseJSON(h.response_json);
      setResponseStatus(h.grpc_status);
      setResponseError(h.error_message);
      setResponseElapsed(h.elapsed_ms);
      setResponseTab('single');
    }

    if (h.environment_id) {
      const matchedEnv = envs.find(e => e.id === h.environment_id);
      if (matchedEnv) {
        setSelectedEnv(matchedEnv);
      }
    }

    const proj = projects.find(p => p.name === h.project_name);
    if (proj && (!selectedProject || selectedProject.id !== proj.id)) {
      pendingRestoreHistoryRef.current = h;
      setSelectedProject(proj);
    } else {
      const meth = methods.find(
        m => m.id === h.method_id || (m.service_name === h.service_name && m.method_name === h.method_name)
      );
      if (meth) {
        setSelectedMethod(meth);
      }
    }
  };

  // Clear History
  const handleClearHistory = () => {
    setConfirmState({
      open: true,
      title: '清空调用历史',
      message: `确定要清除全部 ${history.length} 条调用历史记录吗？此操作无法撤销。`,
      confirmText: '确认清空',
      variant: 'danger',
      onConfirm: async () => {
        setConfirmState(null);
        try {
          await AppGo.ClearCallHistory();
          setActiveHistoryId(null);
          await loadGlobalHistory();
          showToast('success', '调用历史已清空');
        } catch (err) {
          showToast('error', '清除历史失败: ' + err);
        }
      },
    });
  };

  // Copy Response JSON or Error
  const handleCopyResponse = () => {
    const textToCopy = responseError || responseJSON;
    if (!textToCopy) return;
    navigator.clipboard.writeText(textToCopy);
    setCopied(true);
    setTimeout(() => setCopied(false), 2000);
  };

  // Manage Environments
  const handleSaveEnv = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!editingEnv || !editingEnv.name || !editingEnv.host || !editingEnv.port) return;

    try {
      const metaJSON = getMetadataJSON(envFormMetadata);
      const saved = await AppGo.SaveEnvironment(
        editingEnv.id || 0,
        editingEnv.name,
        editingEnv.host,
        editingEnv.port,
        !!editingEnv.tls_enabled,
        metaJSON,
        editingEnv.timeout_sec === undefined || editingEnv.timeout_sec === null || isNaN(editingEnv.timeout_sec)
          ? 30
          : editingEnv.timeout_sec
      );

      // Save project path and port overrides
      const envId = saved.id;
      for (const proj of projects) {
        const override = projectEnvOverrides[proj.id] || { port: '', basePath: '' };
        const portNum = Number(override.port) || 0;
        await AppGo.SaveProjectEnvConfig(proj.id, envId, portNum, override.basePath || '');
      }

      await loadEnvironments();
      setSelectedEnv(saved);
      setEditingEnv(null);
      setProjectEnvOverrides({});
      showToast('success', `环境 "${saved.name}" 已保存`);
    } catch (err) {
      showToast('error', '保存环境失败: ' + err);
    }
  };

  const handleDeleteEnv = (id: number) => {
    if (envs.length <= 1) {
      showToast('error', '必须保留至少一个环境配置！');
      return;
    }
    const targetEnv = envs.find(e => e.id === id);
    setConfirmState({
      open: true,
      title: '删除环境配置',
      message: `确定删除环境 "${targetEnv?.name || ''}" 吗？`,
      confirmText: '确认删除',
      variant: 'danger',
      onConfirm: async () => {
        setConfirmState(null);
        try {
          await AppGo.DeleteEnvironment(id);
          if (editingEnv?.id === id) {
            setEditingEnv(null);
            setEnvFormMetadata([{ key: '', value: '', enabled: true }]);
            setProjectEnvOverrides({});
          }
          await loadEnvironments();
          showToast('success', '环境配置已删除');
        } catch (err) {
          showToast('error', '删除失败: ' + err);
        }
      },
    });
  };

  // Metadata items dynamic mutations
  const handleMetadataChange = (index: number, key: 'key' | 'value', val: string) => {
    const newItems = [...metadataItems];
    newItems[index][key] = val;
    setMetadataItems(newItems);
  };

  const toggleMetadataEnabled = (index: number) => {
    const newItems = [...metadataItems];
    const current = newItems[index].enabled !== false;
    newItems[index] = { ...newItems[index], enabled: !current };
    setMetadataItems(newItems);
  };

  const addMetadataRow = () => {
    setMetadataItems([...metadataItems, { key: '', value: '', enabled: true }]);
  };

  const removeMetadataRow = (index: number) => {
    const newItems = metadataItems.filter((_, i) => i !== index);
    setMetadataItems(newItems.length > 0 ? newItems : [{ key: '', value: '', enabled: true }]);
  };

  // Environment form metadata dynamic mutations
  const handleEnvMetadataChange = (index: number, key: 'key' | 'value', val: string) => {
    const newItems = [...envFormMetadata];
    newItems[index][key] = val;
    setEnvFormMetadata(newItems);
  };

  const addEnvMetadataRow = () => {
    setEnvFormMetadata([...envFormMetadata, { key: '', value: '' }]);
  };

  const removeEnvMetadataRow = (index: number) => {
    const newItems = envFormMetadata.filter((_, i) => i !== index);
    setEnvFormMetadata(newItems.length > 0 ? newItems : [{ key: '', value: '' }]);
  };

  // Build a lookup map from methodId -> examples for the current project
  const projectExamplesByMethodId: Record<number, db.RequestExample[]> = {};
  for (const ex of projectExamples) {
    if (!projectExamplesByMethodId[ex.method_id]) {
      projectExamplesByMethodId[ex.method_id] = [];
    }
    projectExamplesByMethodId[ex.method_id].push(ex);
  }

  // Group methods by packages and services
  // When searching, also match methods whose preset example names match the query
  const getGroupedMethods = () => {
    const grouped: Record<string, Record<string, db.RPCMethod[]>> = {};

    const searchLower = searchQuery.toLowerCase().trim();

    const filtered = methods.filter(m => {
      if (!searchLower) return true;
      // Match by method / service / package name
      const nameMatch =
        m.method_name.toLowerCase().includes(searchLower) ||
        m.service_name.toLowerCase().includes(searchLower) ||
        m.package_name.toLowerCase().includes(searchLower);
      if (nameMatch) return true;
      // Match by any preset example name under this method
      const methodExamples = projectExamplesByMethodId[m.id] || [];
      return methodExamples.some(ex => ex.name.toLowerCase().includes(searchLower));
    });

    for (const m of filtered) {
      const pkg = m.package_name || 'default';
      const svc = m.service_name;

      if (!grouped[pkg]) {
        grouped[pkg] = {};
      }
      if (!grouped[pkg][svc]) {
        grouped[pkg][svc] = [];
      }
      grouped[pkg][svc].push(m);
    }

    return grouped;
  };

  const groupedMethods = getGroupedMethods();
  const isSearchingTree = searchQuery.trim() !== '';
  const allPackages = Object.keys(groupedMethods);
  const hasAnyCollapsed =
    allPackages.some((pkg) => !!collapsedPackages[pkg]) ||
    allPackages.some((pkg) =>
      Object.keys(groupedMethods[pkg]).some((svc) => !!collapsedServices[`${pkg}::${svc}`])
    );

  const toggleExpandAllTree = () => {
    if (hasAnyCollapsed) {
      setCollapsedPackages({});
      setCollapsedServices({});
    } else {
      const nextPkgs: Record<string, boolean> = {};
      const nextSvcs: Record<string, boolean> = {};
      for (const pkg of allPackages) {
        nextPkgs[pkg] = true;
        for (const svc of Object.keys(groupedMethods[pkg])) {
          nextSvcs[`${pkg}::${svc}`] = true;
        }
      }
      setCollapsedPackages(nextPkgs);
      setCollapsedServices(nextSvcs);
    }
  };

  const getFilteredProjectExamples = () => {
    const searchLower = searchQuery.toLowerCase().trim();
    if (!searchLower) return projectExamples;
    
    return projectExamples.filter(ex => {
      if (ex.name.toLowerCase().includes(searchLower)) return true;
      const m = methods.find(method => method.id === ex.method_id);
      if (m) {
        return (
          m.method_name.toLowerCase().includes(searchLower) ||
          m.service_name.toLowerCase().includes(searchLower) ||
          m.package_name.toLowerCase().includes(searchLower)
        );
      }
      return false;
    });
  };

  const filteredProjectExamples = getFilteredProjectExamples();

  // When actively searching by example name, compute which examples to show per method
  const getMatchedExamplesForMethod = (methodId: number): db.RequestExample[] => {
    const searchLower = searchQuery.toLowerCase().trim();
    const allExamples = projectExamplesByMethodId[methodId] || [];
    if (!searchLower) return [];
    // Only show examples if they specifically match the query and the method name did NOT match
    const method = methods.find(m => m.id === methodId);
    if (!method) return [];
    const methodNameMatch =
      method.method_name.toLowerCase().includes(searchLower) ||
      method.service_name.toLowerCase().includes(searchLower) ||
      method.package_name.toLowerCase().includes(searchLower);
    // If method name matches, no need to highlight examples (they are all available via normal tab)
    if (methodNameMatch) return [];
    // Otherwise show only the matching examples
    return allExamples.filter(ex => ex.name.toLowerCase().includes(searchLower));
  };

  // 历史记录搜索与状态/项目过滤
  const filteredHistory = history.filter((h) => {
    const isOk = h.grpc_status === 'OK' || /^[2]\d{2}/.test(h.grpc_status);
    if (historyFilter === 'ok' && !isOk) return false;
    if (historyFilter === 'err' && isOk) return false;
    if (historyFilter === 'project' && selectedProject && h.project_name !== selectedProject.name) {
      return false;
    }

    const q = historySearch.trim().toLowerCase();
    if (!q) return true;
    return (
      (h.method_name || '').toLowerCase().includes(q) ||
      (h.service_name || '').toLowerCase().includes(q) ||
      (h.project_name || '').toLowerCase().includes(q) ||
      (h.environment_name || '').toLowerCase().includes(q) ||
      (h.grpc_status || '').toLowerCase().includes(q) ||
      (h.batch_summary || '').toLowerCase().includes(q) ||
      (h.is_batch && ('批量'.includes(q) || 'batch'.includes(q)))
    );
  });

  const totalPages = Math.ceil(filteredHistory.length / historyPageSize);
  const activePage = Math.min(Math.max(1, historyCurrentPage), totalPages || 1);
  const paginatedHistory = filteredHistory.slice(
    (activePage - 1) * historyPageSize,
    activePage * historyPageSize
  );

  const isMetadataEqual = (items1: MetadataItem[], items2: MetadataItem[]): boolean => {
    const clean1 = items1.filter(i => i.enabled !== false && i.key.trim());
    const clean2 = items2.filter(i => i.enabled !== false && i.key.trim());
    if (clean1.length !== clean2.length) return false;
    for (const item of clean1) {
      const match = clean2.find(i => i.key.trim() === item.key.trim());
      if (!match || match.value !== item.value) return false;
    }
    return true;
  };

  const isExampleDirty = !!(
    selectedExample && (
      requestJSON !== selectedExample.request_json ||
      !isMetadataEqual(metadataItems, parseMetadataJSON(selectedExample.metadata_json)) ||
      (batchResult ? JSON.stringify(batchResult) : '') !== (selectedExample.batch_result_json || '')
    )
  );

  const selectedEnvOverride = selectedEnv ? projectOverrides[selectedEnv.id] : undefined;
  const selectedEnvPort = selectedEnv
    ? (selectedEnvOverride?.port || selectedEnv.port)
    : '';
  const selectedEnvEndpoint = selectedEnv
    ? `${selectedEnv.name} (${selectedEnv.host}:${selectedEnvPort})`
    : '未选择环境';
  const selectedEnvTargetUrl = formatTargetEndpoint(
    selectedEnv,
    selectedEnvOverride,
    selectedProject?.project_type === 'restful' || selectedProject?.project_type === 'soap'
  );
  const inheritedEnvMetadata = parseEnvMetadataPairs(selectedEnv?.metadata_json);
  // 统计当前实际生效的请求头数量（环境继承项与单次启用项按小写 key 去重合并）
  const effectiveHeaderCount = (() => {
    const keys = new Set<string>();
    for (const pair of inheritedEnvMetadata) {
      if (pair.key.trim()) keys.add(pair.key.trim().toLowerCase());
    }
    for (const item of metadataItems) {
      if (item.enabled !== false && item.key.trim()) {
        keys.add(item.key.trim().toLowerCase());
      }
    }
    return keys.size;
  })();
  const activeMethodFullPath = selectedMethod
    ? selectedProject?.project_type === 'restful'
      ? `${selectedMethod.service_name} ${selectedMethod.method_name}`
      : selectedProject?.project_type === 'soap'
      ? `${selectedMethod.service_name}#${selectedMethod.method_name}`
      : `${selectedMethod.package_name}.${selectedMethod.service_name}/${selectedMethod.method_name}`
    : '';

  return (
    <div className="app-container">
      <ToastContainer toasts={toasts} onDismiss={dismissToast} />

      {/* 顶部导航栏 */}
      <header className="top-bar">
        <div className="logo-section">
          <button
            className="icon-btn sidebar-toggle-btn"
            onClick={() => setShowLeftSidebar(!showLeftSidebar)}
            title={showLeftSidebar ? "收起左侧栏" : "展开左侧栏"}
            aria-label={showLeftSidebar ? "收起左侧栏" : "展开左侧栏"}
          >
            <Icon name={showLeftSidebar ? FaChevronLeft : FaBars} />
          </button>
          <span className="brand-mark">
            <Icon name={FaBolt} />
          </span>
          <h1>Proto API Workbench</h1>
        </div>

        <div className="controls-section">
          {/* 环境选择与管理 */}
          <div className="env-selector-pill">
            <Icon name={FaGlobe} className="env-globe-icon" />
            {selectedEnv?.tls_enabled && (
              <Icon name={FaLock} className="env-tls-dot" title="已启用 TLS" />
            )}
            <select
              className="select-input env-top-select"
              value={selectedEnv?.id || ''}
              onChange={(e) => {
                const env = envs.find(item => item.id === Number(e.target.value));
                if (env) setSelectedEnv(env);
              }}
              aria-label="选择请求环境"
            >
              {envs.length === 0 && (
                <option value="" disabled>-- 选择环境 --</option>
              )}
              {envs.map((env) => {
                const override = projectOverrides[env.id];
                const port = (override && override.port) ? override.port : env.port;
                return (
                  <option key={env.id} value={env.id}>
                    {env.name} ({env.host}:{port})
                  </option>
                );
              })}
            </select>

            <button
              type="button"
              className="icon-btn env-gear-btn"
              onClick={() => openEnvModal()}
              title="环境配置管理"
              aria-label="环境配置管理"
            >
              <Icon name={FaCog} />
            </button>
          </div>

          <button type="button" className="btn btn-secondary-accent" onClick={handleOpenImportModal}>
            <Icon name={FaPlus} /> <span className="btn-text">新建项目</span>
          </button>

          <button
            type="button"
            className={`btn history-toggle-btn ${showHistory ? 'active' : ''}`}
            onClick={() => setShowHistory(!showHistory)}
            title={showHistory ? "收起历史栏" : "展开历史栏"}
          >
            <Icon name={FaHistory} />
            <span className="btn-text">历史</span>
            <span className="history-count-pill tabular-nums">{history.length}</span>
          </button>
        </div>
      </header>

      {/* Main Workspace Layout */}
      <div className="main-layout">
        {/* Left Sidebar */}
        <aside
          className={`sidebar left-sidebar ${showLeftSidebar ? '' : 'collapsed'} ${draggingSplit === 'left' ? 'resizing' : ''}`}
          style={showLeftSidebar ? { width: `${leftSidebarWidth}px` } : undefined}
        >
          <div className="sidebar-header">
            <div className="project-selector-row">
              <select
                className="select-input project-select"
                value={selectedProject?.id || ''}
                onChange={(e) => {
                  const p = projects.find(item => item.id === Number(e.target.value));
                  if (p) {
                    setSelectedProject(p);
                    setSelectedMethod(null);
                    setSelectedExample(null);
                    setResponseJSON('');
                    setResponseStatus('');
                    setResponseError('');
                    setResponseElapsed(null);
                    setBatchResult(null);
                    setBatchError('');
                  }
                }}
                aria-label="选择项目"
              >
                <option value="" disabled>-- 选择项目 --</option>
                {projects.map(p => (
                  <option key={p.id} value={p.id}>
                    [{p.project_type === 'restful' ? 'REST' : p.project_type === 'soap' ? 'SOAP' : 'gRPC'}] {p.name}
                  </option>
                ))}
              </select>

              {selectedProject && (
                <div className="project-icon-actions">
                  <button
                    type="button"
                    className="icon-btn"
                    onClick={handleOpenUpdateModal}
                    title="更新当前项目接口定义"
                    aria-label="更新项目"
                  >
                    <Icon name={FaSyncAlt} />
                  </button>
                  <button
                    type="button"
                    className="icon-btn"
                    onClick={handleExportProjectZip}
                    title="导出当前项目 (定义文件 + 样例)"
                    aria-label="导出项目"
                  >
                    <Icon name={FaDownload} />
                  </button>
                  <button
                    type="button"
                    className="icon-btn icon-btn-danger"
                    onClick={() => handleDeleteProject(selectedProject.id)}
                    title="删除当前项目"
                    aria-label="删除项目"
                  >
                    <Icon name={FaTrashAlt} />
                  </button>
                </div>
              )}
            </div>

            {selectedProject && (
              <div className="project-version-bar">
                <span className="version-bar-label">版本</span>
                <select
                  className="select-input version-select tabular-nums"
                  value={selectedProject.current_version_id || ''}
                  onChange={(e) => {
                    const targetId = Number(e.target.value);
                    if (targetId && targetId !== selectedProject.current_version_id) {
                      void handleSwitchVersion(targetId);
                    }
                  }}
                  aria-label="切换项目版本"
                  disabled={versionsLoading || projectVersions.length === 0}
                >
                  {projectVersions.length === 0 ? (
                    <option value="">{selectedProject.current_version || '默认版本'}</option>
                  ) : (
                    projectVersions.map((v) => (
                      <option key={v.id} value={v.id}>
                        {v.version}{v.is_current ? ' (当前)' : ''}
                      </option>
                    ))
                  )}
                </select>
                <button
                  type="button"
                  className="btn btn-sm version-manage-btn"
                  onClick={() => {
                    void loadProjectVersions(selectedProject.id);
                    setShowVersionsModal(true);
                  }}
                  title="查看历史版本、修改版本号或回滚"
                >
                  <Icon name={FaHistory} /> 管理
                </button>
              </div>
            )}

            {selectedProject && (
              <div className="segmented-control segmented-control-full" role="tablist">
                <button
                  type="button"
                  role="tab"
                  aria-selected={sidebarTab === 'api'}
                  className={`segmented-btn ${sidebarTab === 'api' ? 'active' : ''}`}
                  onClick={() => setSidebarTab('api')}
                >
                  <span>接口</span>
                  <span className="segmented-count tabular-nums">{methods.length}</span>
                </button>
                <button
                  type="button"
                  role="tab"
                  aria-selected={sidebarTab === 'examples'}
                  className={`segmented-btn ${sidebarTab === 'examples' ? 'active' : ''}`}
                  onClick={() => setSidebarTab('examples')}
                >
                  <span>预设样例</span>
                  <span className="segmented-count tabular-nums">{projectExamples.length}</span>
                </button>
              </div>
            )}

            {sidebarTab === 'examples' && selectedProject && (
              <div className="sidebar-actions-bar">
                <button type="button" className="btn btn-sm" onClick={handleImportExamplesClick} title="导入 JSON 样例">
                  <Icon name={FaUpload} /> 导入样例
                </button>
                <button type="button" className="btn btn-sm" onClick={handleExportExamples} title="导出 JSON 样例">
                  <Icon name={FaDownload} /> 导出样例
                </button>
                <input
                  type="file"
                  id="import-presets-file-input"
                  accept=".json"
                  style={{ display: 'none' }}
                  onChange={handleImportExamples}
                />
              </div>
            )}

            <div className="sidebar-search-row">
              <div className="search-bar">
                <Icon name={FaSearch} className="search-icon" />
                <input
                  ref={searchInputRef}
                  type="text"
                  placeholder={sidebarTab === 'api' ? "搜索服务/接口 (Ctrl+K)" : "搜索样例名称或接口 (Ctrl+K)"}
                  className="search-input"
                  value={searchQuery}
                  onChange={(e) => setSearchQuery(e.target.value)}
                />
                {searchQuery && (
                  <button
                    type="button"
                    className="icon-btn search-clear-btn"
                    onClick={() => setSearchQuery('')}
                    title="清空搜索"
                    aria-label="清空搜索"
                  >
                    <Icon name={FaTimes} />
                  </button>
                )}
              </div>

              {sidebarTab === 'api' && selectedProject && allPackages.length > 0 && (
                <button
                  type="button"
                  className="icon-btn tree-collapse-all-btn"
                  onClick={toggleExpandAllTree}
                  title={hasAnyCollapsed ? '全部展开' : '全部折叠'}
                  aria-label={hasAnyCollapsed ? '全部展开' : '全部折叠'}
                >
                  <Icon name={hasAnyCollapsed ? FaExpandAlt : FaCompressAlt} />
                </button>
              )}
            </div>
          </div>

          <div className="sidebar-content">
            {sidebarTab === 'api' ? (
              Object.keys(groupedMethods).length === 0 ? (
                <div className="tree-empty">
                  {selectedProject ? (
                    <>
                      <div>没有找到匹配的接口</div>
                      {searchQuery && (
                        <button
                          type="button"
                          className="btn btn-sm"
                          style={{ marginTop: '10px' }}
                          onClick={() => setSearchQuery('')}
                        >
                          清除筛选条件
                        </button>
                      )}
                    </>
                  ) : (
                    '请在顶部新建或选择项目'
                  )}
                </div>
              ) : (
                Object.entries(groupedMethods).map(([pkg, services]) => {
                  const isPkgCollapsed = !isSearchingTree && !!collapsedPackages[pkg];
                  return (
                    <div key={pkg} className="tree-node">
                      <div className="tree-header" onClick={() => togglePackage(pkg)} title={pkg}>
                        <Icon name={isPkgCollapsed ? FaChevronRight : FaChevronDown} className="tree-chevron" />
                        <Icon name={FaLayerGroup} className="tree-pkg-icon" />
                        <span className="tree-label-ellipsis">{pkg}</span>
                      </div>

                      {!isPkgCollapsed && (
                        <div className="tree-children">
                          {Object.entries(services).map(([svc, methodList]) => {
                            const isSvcCollapsed = !isSearchingTree && !!collapsedServices[`${pkg}::${svc}`];
                            return (
                              <div key={svc} className="tree-node">
                                <div className="tree-item tree-item-service" onClick={() => toggleService(pkg, svc)} title={svc}>
                                  <Icon name={isSvcCollapsed ? FaChevronRight : FaChevronDown} className="tree-chevron" />
                                  <Icon name={FaServer} className="tree-svc-icon" />
                                  <span className="tree-label-ellipsis">{svc}</span>
                                  <span className="tree-service-count tabular-nums">{methodList.length}</span>
                                </div>

                                {!isSvcCollapsed && methodList.map((m) => {
                                  const isActive = selectedMethod?.id === m.id;
                                  const matchedExamples = getMatchedExamplesForMethod(m.id);
                                  let httpMethod = '';
                                  let displayName = m.method_name;
                                  if (selectedProject?.project_type === 'restful') {
                                    const parts = m.method_name.split(' - ');
                                    if (parts.length > 1) {
                                      httpMethod = parts[0];
                                      displayName = parts.slice(1).join(' - ');
                                    }
                                  }
                                  const isSOAPMethod = selectedProject?.project_type === 'soap';
                                  const soapVerLabel = m.request_type === 'soap12' ? '1.2' : '1.1';
                                  return (
                                    <React.Fragment key={m.id}>
                                      <div
                                        className={`tree-item tree-item-method ${isActive && !selectedExample ? 'active' : ''}`}
                                        onClick={() => { handleSelectMethod(m); setSelectedExample(null); }}
                                        title={m.method_name}
                                      >
                                        {httpMethod ? (
                                          <span className={getMethodBadgeClass(httpMethod)}>{httpMethod}</span>
                                        ) : isSOAPMethod ? (
                                          <span className={`method-badge ${soapVerLabel === '1.2' ? 'method-badge-soap12' : 'method-badge-soap11'}`}>
                                            {soapVerLabel}
                                          </span>
                                        ) : (
                                          <Icon name={FaFileAlt} style={{ color: isActive ? 'var(--bg-accent-hover)' : 'var(--text-muted)', flexShrink: 0 }} />
                                        )}
                                        <span className="tree-label-ellipsis">{displayName}</span>
                                      </div>
                                      {matchedExamples.map(ex => {
                                        const isExActive = selectedExample?.id === ex.id;
                                        return (
                                          <div
                                            key={ex.id}
                                            className={`tree-item tree-item-example ${isExActive ? 'active' : ''}`}
                                            onClick={() => handleSelectExample(ex, m)}
                                            title={`加载预设样例: ${ex.name}`}
                                          >
                                            <Icon name={FaSave} style={{ color: isExActive ? 'var(--color-success)' : 'var(--text-muted)', fontSize: '0.75rem', flexShrink: 0 }} />
                                            <span className="tree-label-ellipsis">{ex.name}</span>
                                            {ex.batch_result_json && <span className="example-batch-tag">批量</span>}
                                          </div>
                                        );
                                      })}
                                    </React.Fragment>
                                  );
                                })}
                              </div>
                            );
                          })}
                        </div>
                      )}
                    </div>
                  );
                })
              )
            ) : (
              filteredProjectExamples.length === 0 ? (
                <div className="tree-empty">
                  {selectedProject ? '没有找到匹配的预设样例' : '请在顶部新建或选择项目'}
                </div>
              ) : (
                filteredProjectExamples.map(ex => {
                  const m = methods.find(method => method.id === ex.method_id);
                  const isExActive = selectedExample?.id === ex.id;
                  return (
                    <div
                      key={ex.id}
                      className={`tree-item sidebar-example-item ${isExActive ? 'active' : ''}`}
                      onClick={() => {
                        if (m) {
                          handleSelectExample(ex, m);
                        }
                      }}
                    >
                      <Icon name={FaSave} style={{ color: isExActive ? 'var(--color-success)' : 'var(--text-muted)', flexShrink: 0 }} />
                      <div className="sidebar-example-meta">
                        <div className="sidebar-example-title">
                          <span>{ex.name}</span>
                          {ex.batch_result_json && <span className="example-batch-tag">批量</span>}
                        </div>
                        <div className="sidebar-example-sub">
                          {m ? `${m.service_name} · ${m.method_name}` : '未知接口'}
                        </div>
                      </div>
                      <button
                        type="button"
                        className="icon-btn icon-btn-danger sidebar-example-delete"
                        onClick={(e) => handleDeleteExample(e, ex.id, ex.name)}
                        title="删除样例"
                        aria-label={`删除样例 ${ex.name}`}
                      >
                        <Icon name={FaTrashAlt} />
                      </button>
                    </div>
                  );
                })
              )
            )}
          </div>
        </aside>

        {showLeftSidebar && (
          <div
            className={`split-resizer ${draggingSplit === 'left' ? 'dragging' : ''}`}
            onMouseDown={(e) => {
              e.preventDefault();
              setDraggingSplit('left');
            }}
            onDoubleClick={() => setLeftSidebarWidth(DEFAULT_LEFT_WIDTH)}
            title="拖动调整左侧栏宽度，双击恢复默认"
          />
        )}

        {/* Center Workspace */}
        <main className="workspace">
          {selectedMethod ? (
            <>
              {/* 接口标题栏与操作按钮组（包含：保存样例、发送请求、批量请求） */}
              <div className="workspace-header">
                <div className="method-info">
                  <div className="method-meta-row">
                    <button
                      type="button"
                      className="method-path-btn"
                      onClick={() => {
                        if (!activeMethodFullPath) return;
                        navigator.clipboard.writeText(activeMethodFullPath);
                        showToast('info', '已复制完整接口路径');
                      }}
                      title={`点击复制: ${activeMethodFullPath}`}
                    >
                      <span className="method-path-text">
                        {selectedProject?.project_type === 'restful' || selectedProject?.project_type === 'soap'
                          ? selectedMethod.service_name
                          : `${selectedMethod.package_name}.${selectedMethod.service_name}`}
                      </span>
                      <Icon name={FaCopy} className="method-path-copy-icon" />
                    </button>

                    {selectedEnv && (
                      <button
                        type="button"
                        className="env-target-pill"
                        onClick={() => openEnvModal(selectedEnv)}
                        title={`点击配置环境: ${selectedEnvTargetUrl}`}
                      >
                        {selectedEnv.tls_enabled && (
                          <Icon name={FaLock} className="env-tls-dot" />
                        )}
                        <span>{selectedEnvTargetUrl}</span>
                      </button>
                    )}

                    {selectedExample && (
                      <span className="active-example-pill" title={isExampleDirty ? '样例已修改，按 Ctrl+S 保存' : `当前样例: ${selectedExample.name}`}>
                        <span className="active-example-name">{selectedExample.name}</span>
                        {isExampleDirty && <span className="dirty-dot" title="存在未保存修改" />}
                        <button
                          type="button"
                          className="icon-btn active-example-detach"
                          onClick={() => setSelectedExample(null)}
                          title="脱离当前样例（保留编辑内容）"
                          aria-label="脱离当前样例"
                        >
                          <Icon name={FaTimes} />
                        </button>
                      </span>
                    )}
                  </div>

                  <div className="method-name-display">
                    {selectedProject?.project_type === 'restful' ? (
                      <>
                        {(() => {
                          const parts = selectedMethod.method_name.split(' - ');
                          const httpMethod = parts[0] || 'GET';
                          const displayName = parts.slice(1).join(' - ') || selectedMethod.method_name;
                          return (
                            <>
                              <span className={getMethodBadgeClass(httpMethod)}>{httpMethod}</span>
                              <span className="method-name-text" title={displayName}>{displayName}</span>
                            </>
                          );
                        })()}
                      </>
                    ) : selectedProject?.project_type === 'soap' ? (
                      <>
                        <span className={`method-badge ${soapVersion === 'soap12' ? 'method-badge-soap12' : 'method-badge-soap11'}`}>
                          {soapVersion === 'soap12' ? 'SOAP 1.2' : 'SOAP 1.1'}
                        </span>
                        <span className="method-name-text" title={selectedMethod.method_name}>{selectedMethod.method_name}</span>
                      </>
                    ) : (
                      <>
                        <span className="method-name-text" title={selectedMethod.method_name}>{selectedMethod.method_name}</span>
                        <span className="method-badge">
                          {selectedMethod.client_streaming && selectedMethod.server_streaming ? 'Bidi Stream' :
                           selectedMethod.client_streaming ? 'Client Stream' :
                           selectedMethod.server_streaming ? 'Server Stream' : 'Unary'}
                        </span>
                      </>
                    )}
                  </div>
                </div>

                <div className="workspace-actions">
                  <button
                    type="button"
                    className={`btn ${isExampleDirty ? 'btn-info' : ''}`}
                    onClick={openSaveExampleModal}
                    title="保存当前请求参数为常用样例 (Ctrl+S)"
                  >
                    <Icon name={FaSave} />
                    <span className="btn-text-optional">{isExampleDirty ? '更新样例' : '保存样例'}</span>
                  </button>

                  <button
                    type="button"
                    className="btn btn-primary"
                    onClick={handleInvoke}
                    disabled={loading || batchRunning}
                    title="发送单次请求 (Ctrl+Enter)"
                  >
                    {loading ? (
                      <div className="spinner" style={{ width: '15px', height: '15px', borderTopColor: '#042f2e' }} />
                    ) : (
                      <Icon name={FaPlay} />
                    )}
                    <span>发送请求</span>
                  </button>

                  <button
                    type="button"
                    className={`btn btn-batch ${batchRunning ? 'btn-batch-running' : ''}`}
                    onClick={handleOpenBatchModal}
                    disabled={loading}
                    title={batchRunning ? '查看或停止正在运行的批量并发请求' : '配置并发数与次数，模拟并发批量调用'}
                  >
                    {batchRunning ? (
                      <>
                        <div className="spinner" style={{ width: '14px', height: '14px', borderTopColor: '#fbbf24' }} />
                        <span className="tabular-nums">
                          {batchProgress ? `${batchProgress.completed_count}/${batchProgress.total_requests}` : '运行中'}
                        </span>
                      </>
                    ) : (
                      <>
                        <Icon name={FaBolt} /> <span className="btn-text-optional">批量请求</span>
                      </>
                    )}
                  </button>
                </div>
              </div>

              {/* 左右编辑与响应面板 */}
              <div className="workspace-panels" ref={workspacePanelsRef}>
                {/* 左侧请求面板 */}
                <div className="panel panel-left" style={{ flex: `0 0 ${requestPanelRatio}%` }}>
                  <div className="panel-header">
                    <div className="panel-tabs">
                      <div
                        className={`panel-tab ${activeTab === 'request' ? 'active' : ''}`}
                        onClick={() => setActiveTab('request')}
                      >
                        请求参数
                      </div>
                      <div
                        className={`panel-tab ${activeTab === 'metadata' ? 'active' : ''}`}
                        onClick={() => setActiveTab('metadata')}
                      >
                        <span>{selectedProject?.project_type === 'restful' || selectedProject?.project_type === 'soap' ? 'Headers' : 'Metadata'}</span>
                        <span className="panel-tab-count tabular-nums">
                          {effectiveHeaderCount}
                        </span>
                      </div>
                      <div
                        className={`panel-tab ${activeTab === 'examples' ? 'active' : ''}`}
                        onClick={() => setActiveTab('examples')}
                      >
                        <span>预设样例</span>
                        <span className="panel-tab-count tabular-nums">{examples.length}</span>
                      </div>
                    </div>
                  </div>

                  {/* 请求编辑器次级工具栏 */}
                  {activeTab === 'request' && (
                    <div className="editor-toolbar">
                      <div className="editor-toolbar-left">
                        {selectedProject?.project_type === 'restful' && (
                          <>
                            <span className="editor-toolbar-label">Payload:</span>
                            <select
                              className="select-input payload-select"
                              value={restPayloadType}
                              onChange={(e) => {
                                const newType = e.target.value as 'json' | 'form-data' | 'file';
                                setRestPayloadType(newType);
                                if (newType === 'json') {
                                  setRequestJSON('{\n  \n}');
                                } else if (newType === 'form-data') {
                                  const initItems = [{ key: 'field1', value: 'value1', type: 'text' as const }];
                                  setFormItems(initItems);
                                  setRequestJSON(JSON.stringify(initItems));
                                } else if (newType === 'file') {
                                  const initItems = [{ key: 'file1', value: '', type: 'file' as const }];
                                  setFormItems(initItems);
                                  setRequestJSON(JSON.stringify(initItems));
                                }
                              }}
                            >
                              <option value="json">JSON</option>
                              <option value="form-data">Form Data (urlencoded)</option>
                              <option value="file">Multipart Form (File Upload)</option>
                            </select>
                          </>
                        )}

                        {selectedProject?.project_type === 'soap' && (
                          <>
                            <span className="editor-toolbar-label">协议:</span>
                            <select
                              className="select-input payload-select"
                              value={soapVersion}
                              onChange={(e) => setSoapVersion(e.target.value as 'soap11' | 'soap12')}
                              aria-label="SOAP 协议版本"
                            >
                              <option value="soap11">SOAP 1.1</option>
                              <option value="soap12">SOAP 1.2</option>
                            </select>
                            <span className="editor-toolbar-label">Action:</span>
                            <input
                              type="text"
                              className="soap-action-input"
                              value={soapAction}
                              onChange={(e) => setSoapAction(e.target.value)}
                              placeholder="SOAPAction (可选)"
                              title="SOAPAction 请求头（SOAP 1.2 下作为 action 参数）"
                            />
                          </>
                        )}

                        {(selectedProject?.project_type !== 'restful' || restPayloadType === 'json') && (
                          <>
                            <span className="editor-toolbar-label">插入变量:</span>
                            {(['{{uuid}}', '{{seq}}', '{{timestamp}}'] as const).map((token) => (
                              <button
                                key={token}
                                type="button"
                                className="var-insert-chip"
                                onClick={() => insertTemplateVariable(token)}
                                title={`在当前光标处插入 ${token}`}
                              >
                                {token}
                              </button>
                            ))}
                          </>
                        )}
                      </div>

                      {(selectedProject?.project_type !== 'restful' || restPayloadType === 'json') && (
                        <div className="editor-toolbar-right">
                          <button
                            type="button"
                            className={`btn btn-xs ${requestWordWrap ? 'btn-active-toggle' : ''}`}
                            onClick={() => setRequestWordWrap(prev => !prev)}
                            title="切换请求体自动换行"
                          >
                            <Icon name={FaAlignLeft} /> 换行
                          </button>
                          <button
                            type="button"
                            className="btn btn-xs"
                            onClick={handleResetTemplate}
                            title="恢复接口默认请求模板"
                          >
                            <Icon name={FaUndo} /> 重置
                          </button>
                          <button
                            type="button"
                            className="btn btn-xs"
                            onClick={handleFormatJSON}
                            title={selectedProject?.project_type === 'soap' ? '格式化 XML (Shift+Alt+F)' : '格式化 JSON (Shift+Alt+F)'}
                          >
                            <Icon name={FaCode} /> 格式化
                          </button>
                          <button
                            type="button"
                            className="btn btn-xs"
                            onClick={handleCopyRequest}
                            title="复制请求体"
                          >
                            <Icon name={copiedRequest ? FaCheck : FaCopy} style={copiedRequest ? { color: 'var(--color-success)' } : undefined} />
                            <span>{copiedRequest ? '已复制' : '复制'}</span>
                          </button>
                        </div>
                      )}
                    </div>
                  )}

                  <div className={`panel-content ${activeTab === 'request' && (selectedProject?.project_type !== 'restful' || restPayloadType === 'json') ? 'panel-content-hidden' : ''}`}>
                    {activeTab === 'request' && (
                      selectedProject?.project_type === 'restful' && restPayloadType !== 'json' ? (
                        <div className="metadata-list">
                          <div className="metadata-section-hint">
                            <Icon name={FaInfoCircle} /> 配置 RESTful 请求参数 ({restPayloadType === 'form-data' ? '表单请求' : '文件上传'})
                          </div>
                          {formItems.map((item, idx) => (
                            <div key={idx} className="metadata-row">
                              <input
                                type="text"
                                placeholder="参数名 (Key)"
                                className="metadata-input"
                                style={{ flex: 1 }}
                                value={item.key}
                                onChange={(e) => handleFormItemChange(idx, 'key', e.target.value)}
                              />
                              <input
                                type="text"
                                placeholder={item.type === 'file' ? '文件路径 (或者选择文件)' : '参数值 (Value)'}
                                className="metadata-input"
                                style={{ flex: 2 }}
                                value={item.value}
                                onChange={(e) => handleFormItemChange(idx, 'value', e.target.value)}
                              />
                              {item.type === 'file' && (
                                <button type="button" className="btn btn-sm" onClick={() => handleChooseFile(idx)}>
                                  选择文件
                                </button>
                              )}
                              <select
                                className="select-input form-type-select"
                                value={item.type}
                                onChange={(e) => handleFormItemChange(idx, 'type', e.target.value as 'text' | 'file')}
                              >
                                <option value="text">文本</option>
                                <option value="file">文件</option>
                              </select>
                              <button type="button" className="btn btn-danger btn-sm" onClick={() => removeFormItemRow(idx)} aria-label="删除参数行">
                                <Icon name={FaTrash} />
                              </button>
                            </div>
                          ))}
                          <button type="button" className="btn btn-sm" onClick={addFormItemRow} style={{ alignSelf: 'flex-start', marginTop: '4px' }}>
                            <Icon name={FaPlus} /> 添加 Key-Value
                          </button>
                        </div>
                      ) : (
                        <CodeMirror
                          value={requestJSON}
                          height="100%"
                          theme="dark"
                          extensions={[
                            selectedProject?.project_type === 'soap' ? xml() : json(),
                            myTheme,
                            syntaxHighlighting(jsonHighlightStyle),
                            errorUnderlineField,
                            ...(requestWordWrap ? [EditorView.lineWrapping] : []),
                          ]}
                          onChange={(value) => {
                            setRequestJSON(value);
                            if (hasErrorUnderline) {
                              if (editorView) {
                                editorView.dispatch({
                                  effects: setErrorUnderline.of(null)
                                });
                              }
                              setHasErrorUnderline(false);
                              setResponseError('');
                            }
                          }}
                          onCreateEditor={(view) => {
                            setEditorView(view);
                          }}
                          className="editor-codemirror"
                        />
                      )
                    )}

                    {activeTab === 'metadata' && (
                      <div className="metadata-list">
                        <div className="metadata-section-hint">
                          <Icon name={FaInfoCircle} />
                          <span>
                            {selectedProject?.project_type === 'restful' || selectedProject?.project_type === 'soap'
                              ? '在此配置单次请求的 HTTP 请求头 (Headers)，可通过左侧勾选框临时禁用某一行'
                              : '在此配置单次请求的 gRPC Metadata，可通过左侧勾选框临时禁用某一行'}
                          </span>
                        </div>
                        {metadataItems.map((item, idx) => {
                          const isEnabled = item.enabled !== false;
                          return (
                            <div key={idx} className={`metadata-row ${isEnabled ? '' : 'metadata-row-disabled'}`}>
                              <input
                                type="checkbox"
                                className="custom-checkbox"
                                checked={isEnabled}
                                onChange={() => toggleMetadataEnabled(idx)}
                                title={isEnabled ? '点击禁用该项' : '点击启用该项'}
                                aria-label="启用或禁用该参数"
                              />
                              <input
                                type="text"
                                placeholder="Key (如 Authorization)"
                                className="metadata-input"
                                value={item.key}
                                onChange={(e) => handleMetadataChange(idx, 'key', e.target.value)}
                              />
                              <input
                                type="text"
                                placeholder="Value (如 Bearer token_string)"
                                className="metadata-input"
                                value={item.value}
                                onChange={(e) => handleMetadataChange(idx, 'value', e.target.value)}
                              />
                              <button type="button" className="btn btn-danger btn-sm" onClick={() => removeMetadataRow(idx)} aria-label="删除行">
                                <Icon name={FaTrash} />
                              </button>
                            </div>
                          );
                        })}
                        <button type="button" className="btn btn-sm" onClick={addMetadataRow} style={{ alignSelf: 'flex-start', marginTop: '4px' }}>
                          <Icon name={FaPlus} /> 添加 Key-Value
                        </button>

                        {/* 展示当前环境继承的预设 Metadata/Headers（只读） */}
                        {selectedEnv && (
                          <div className="inherited-meta-box">
                            <div className="inherited-meta-header">
                              <span>来自环境「{selectedEnv.name}」的继承项 ({inheritedEnvMetadata.length})</span>
                              <button
                                type="button"
                                className="btn btn-xs"
                                onClick={() => openEnvModal(selectedEnv)}
                              >
                                <Icon name={FaSlidersH} /> 编辑环境
                              </button>
                            </div>
                            {inheritedEnvMetadata.length === 0 ? (
                              <span className="form-hint">当前环境未预设公共 Header / Metadata。</span>
                            ) : (
                              inheritedEnvMetadata.map((pair, i) => (
                                <div key={`${pair.key}-${i}`} className="inherited-meta-row">
                                  <span className="inherited-meta-key" title={pair.key}>{pair.key}</span>
                                  <span className="inherited-meta-val" title={pair.value}>{pair.value}</span>
                                </div>
                              ))
                            )}
                          </div>
                        )}
                      </div>
                    )}

                    {activeTab === 'examples' && (
                      <div className="example-list">
                        {examples.length === 0 ? (
                          <div className="tree-empty">
                            暂无为该接口保存的参数样例，按 <span className="kbd-hint">Ctrl+S</span> 可快速保存当前配置。
                          </div>
                        ) : (
                          examples.map(ex => (
                            <div
                              key={ex.id}
                              className={`example-card ${selectedExample?.id === ex.id ? 'example-card-active' : ''}`}
                              onClick={() => handleLoadExample(ex)}
                            >
                              <div className="example-card-header">
                                <div className="example-card-title">
                                  <span>{ex.name}</span>
                                  {ex.batch_result_json && <span className="example-batch-tag">批量</span>}
                                </div>
                                <button
                                  type="button"
                                  className="icon-btn icon-btn-danger"
                                  onClick={(e) => handleDeleteExample(e, ex.id, ex.name)}
                                  title="删除样例"
                                >
                                  <Icon name={FaTrash} />
                                </button>
                              </div>
                              <div className="example-card-date">
                                {(() => {
                                  try {
                                    const parsed = JSON.parse(ex.request_json || '{}');
                                    const count = parsed && typeof parsed === 'object' ? Object.keys(parsed).length : 0;
                                    return `字段结构: ${count} 个属性`;
                                  } catch {
                                    return '字段结构: 自定义文本/模板';
                                  }
                                })()}
                              </div>
                            </div>
                          ))
                        )}
                      </div>
                    )}
                  </div>
                </div>

                {/* 中央请求/响应拖拽分隔条 */}
                <div
                  className={`split-resizer ${draggingSplit === 'center' ? 'dragging' : ''}`}
                  onMouseDown={(e) => {
                    e.preventDefault();
                    setDraggingSplit('center');
                  }}
                  onDoubleClick={() => setRequestPanelRatio(DEFAULT_REQUEST_RATIO)}
                  title="拖动调整请求与响应区比例，双击恢复对半"
                />

                {/* 右侧响应与批量结果面板 */}
                <div className="panel" style={{ flex: 1 }}>
                  <div className="panel-header">
                    <div className="panel-tabs">
                      <div
                        className={`panel-tab ${responseTab === 'single' ? 'active' : ''}`}
                        onClick={() => setResponseTab('single')}
                      >
                        单次响应
                      </div>
                      <div
                        className={`panel-tab ${responseTab === 'batch' ? 'active' : ''}`}
                        onClick={() => setResponseTab('batch')}
                      >
                        <Icon name={FaBolt} style={{ color: 'var(--bg-batch)', fontSize: '0.78rem' }} />
                        <span>批量结果</span>
                        {batchResult && (
                          <span className="panel-tab-count tabular-nums">
                            {batchResult.success_count}/{batchResult.completed_count}
                          </span>
                        )}
                      </div>
                    </div>

                    {responseTab === 'single' && (responseStatus || responseJSON || responseError) && (
                      <div className="status-info">
                        {responseElapsed !== null && (
                          <span className="time-badge tabular-nums">{responseElapsed} ms</span>
                        )}

                        {responseJSON && (
                          <span className="time-badge tabular-nums">{formatByteSize(responseJSON)}</span>
                        )}

                        {responseStatus && (
                          <span
                            className={`status-badge ${
                              responseStatus === 'LOADED_EXAMPLE'
                                ? 'status-badge-info'
                                : responseStatus === 'OK' || /^[2]\d{2}/.test(responseStatus)
                                ? 'status-badge-ok'
                                : 'status-badge-error'
                            }`}
                          >
                            {responseStatus === 'LOADED_EXAMPLE' ? '样例参考' : responseStatus}
                          </span>
                        )}

                        {responseJSON && !responseError && (
                          <button
                            type="button"
                            className={`btn btn-xs ${responseWordWrap ? 'btn-active-toggle' : ''}`}
                            onClick={() => setResponseWordWrap(prev => !prev)}
                            title="切换响应自动换行"
                          >
                            <Icon name={FaAlignLeft} />
                          </button>
                        )}

                        {(responseJSON || responseError) && (
                          <button type="button" className="btn btn-xs" onClick={handleCopyResponse} title="复制响应内容">
                            {copied ? (
                              <>
                                <Icon name={FaCheck} style={{ color: 'var(--color-success)' }} /> 已复制
                              </>
                            ) : (
                              <>
                                <Icon name={FaCopy} /> 复制
                              </>
                            )}
                          </button>
                        )}

                        <button
                          type="button"
                          className="icon-btn"
                          onClick={handleClearResponse}
                          title="清空当前响应"
                          aria-label="清空当前响应"
                        >
                          <Icon name={FaEraser} />
                        </button>
                      </div>
                    )}
                  </div>

                  <div className={`panel-content panel-content-editor ${responseTab === 'single' && responseJSON && !loading && !responseError ? 'panel-content-hidden' : ''}`}>
                    {responseTab === 'batch' ? (
                      <BatchResultPanel
                        running={batchRunning}
                        progress={batchProgress}
                        result={batchResult}
                        error={batchError}
                        onCancel={handleCancelBatch}
                        onRerun={() => executeBatchInvoke(batchConfig)}
                        onOpenConfig={handleOpenBatchModal}
                        onSaveExample={openSaveExampleModal}
                      />
                    ) : loading ? (
                      <div className="workspace-empty">
                        <div className="spinner" />
                        <p>
                          正在发送 {selectedProject?.project_type === 'restful' ? 'RESTful HTTP' : selectedProject?.project_type === 'soap' ? 'SOAP XML' : 'gRPC Unary'} 请求，请稍候...
                        </p>
                      </div>
                    ) : responseError ? (
                      <div className="response-viewer-pre response-viewer-error">
                        <div className="response-error-title">
                          <Icon name={FaExclamationCircle} /> 调用出错
                        </div>
                        {responseError}
                      </div>
                    ) : responseJSON ? (
                      (() => {
                        const fileInfo = getFileResponseInfo(responseJSON);
                        if (fileInfo) {
                          return (
                            <div className="file-response-card">
                              <div className="file-response-icon">
                                <Icon name={FaDownload} />
                              </div>
                              <h4 className="file-response-name">
                                {fileInfo.file_name}
                              </h4>
                              <div className="file-response-meta">
                                <span className="time-badge tabular-nums">
                                  {fileInfo.file_size > 1024 * 1024
                                    ? `${(fileInfo.file_size / (1024 * 1024)).toFixed(2)} MB`
                                    : `${(fileInfo.file_size / 1024).toFixed(1)} KB`}
                                </span>
                                {fileInfo.content_type && (
                                  <span className="file-response-type">
                                    {fileInfo.content_type}
                                  </span>
                                )}
                              </div>

                              <div className="file-response-actions">
                                <button
                                  type="button"
                                  className="btn btn-primary"
                                  onClick={() => handleSaveFile(fileInfo.file_name, fileInfo.file_data_b64)}
                                >
                                  <Icon name={FaSave} /> 弹出下载保存窗口
                                </button>
                                <button
                                  type="button"
                                  className="btn"
                                  onClick={() => handleBrowserDownload(fileInfo.file_name, fileInfo.file_data_b64, fileInfo.content_type)}
                                >
                                  <Icon name={FaDownload} /> 浏览器 Blob 下载
                                </button>
                              </div>

                              {fileInfo.content_type?.startsWith('image/') && (
                                <div className="file-response-preview">
                                  <div className="file-response-preview-label">图片预览</div>
                                  <img
                                    src={`data:${fileInfo.content_type};base64,${fileInfo.file_data_b64}`}
                                    alt="file preview"
                                    className="file-response-preview-img"
                                  />
                                </div>
                              )}
                            </div>
                          );
                        }

                        return (
                          <CodeMirror
                            value={responseJSON}
                            height="100%"
                            theme="dark"
                            extensions={[
                              selectedProject?.project_type === 'soap' ? xml() : json(),
                              responseTheme,
                              syntaxHighlighting(jsonHighlightStyle),
                              ...(responseWordWrap ? [EditorView.lineWrapping] : []),
                            ]}
                            readOnly={true}
                            editable={false}
                            className="response-codemirror"
                          />
                        );
                      })()
                    ) : (
                      <div className="workspace-empty">
                        <Icon name={FaInfoCircle} />
                        <p>
                          编辑左侧参数后，点击“发送请求”执行单次调用，或点击“批量请求”发起并发模拟调用。
                        </p>
                        <div className="shortcut-strip">
                          <span className="shortcut-strip-item">
                            <span className="kbd-hint">Ctrl+Enter</span> 发送请求
                          </span>
                          <span className="shortcut-strip-item">
                            <span className="kbd-hint">Ctrl+S</span> 保存样例
                          </span>
                          <span className="shortcut-strip-item">
                            <span className="kbd-hint">Shift+Alt+F</span> 格式化 JSON
                          </span>
                        </div>
                      </div>
                    )}
                  </div>
                </div>
              </div>
            </>
          ) : (
            <div className="workspace-empty">
              <Icon name={FaEnvira} style={{ color: 'var(--bg-accent)' }} />
              <h2>欢迎使用 Proto API Workbench</h2>
              <p>
                支持 gRPC、RESTful (OpenAPI / Apifox / SoapUI) 与 SOAP / WSDL 的可视化调试与并发模拟工作台。请在左侧选择项目和接口即可开始。
              </p>
              <div className="shortcut-strip">
                <span className="shortcut-strip-item">
                  <span className="kbd-hint">Ctrl+K</span> 快速搜索接口
                </span>
                <span className="shortcut-strip-item">
                  <span className="kbd-hint">Ctrl+Enter</span> 发送请求
                </span>
                <span className="shortcut-strip-item">
                  <span className="kbd-hint">Ctrl+S</span> 保存样例
                </span>
              </div>
              <button type="button" className="btn btn-primary" onClick={handleOpenImportModal}>
                <Icon name={FaPlus} /> 新建项目
              </button>
            </div>
          )}
        </main>

        {showHistory && (
          <div
            className={`split-resizer ${draggingSplit === 'right' ? 'dragging' : ''}`}
            onMouseDown={(e) => {
              e.preventDefault();
              setDraggingSplit('right');
            }}
            onDoubleClick={() => setRightSidebarWidth(DEFAULT_RIGHT_WIDTH)}
            title="拖动调整历史抽屉宽度，双击恢复默认"
          />
        )}

        {/* Collapsible History Drawer */}
        <aside
          className={`sidebar right-sidebar ${showHistory ? '' : 'collapsed'} ${draggingSplit === 'right' ? 'resizing' : ''}`}
          style={showHistory ? { width: `${rightSidebarWidth}px` } : undefined}
        >
          <div className="right-sidebar-header">
            <div className="right-sidebar-title">
              <Icon name={FaHistory} style={{ color: 'var(--bg-accent)' }} />
              <span>调用历史</span>
              <span className="history-count-pill tabular-nums">{filteredHistory.length}</span>
            </div>
            <div className="right-sidebar-header-actions">
              {history.length > 0 && (
                <button
                  type="button"
                  className="icon-btn icon-btn-danger"
                  onClick={handleClearHistory}
                  title="清除全部历史"
                  aria-label="清除全部历史"
                >
                  <Icon name={FaTrashAlt} />
                </button>
              )}
              <button
                type="button"
                className="icon-btn"
                onClick={() => setShowHistory(false)}
                title="收起历史栏"
                aria-label="收起历史栏"
              >
                <Icon name={FaChevronRight} />
              </button>
            </div>
          </div>

          {history.length > 0 && (
            <div className="history-filter-bar">
              <div className="search-bar">
                <Icon name={FaSearch} className="search-icon" />
                <input
                  type="text"
                  placeholder="筛选方法/服务/环境/状态"
                  className="search-input"
                  value={historySearch}
                  onChange={(e) => setHistorySearch(e.target.value)}
                />
                {historySearch && (
                  <button
                    type="button"
                    className="icon-btn search-clear-btn"
                    onClick={() => setHistorySearch('')}
                    title="清空筛选"
                    aria-label="清空筛选"
                  >
                    <Icon name={FaTimes} />
                  </button>
                )}
              </div>

              <div className="segmented-control segmented-control-full">
                <button
                  type="button"
                  className={`segmented-btn segmented-btn-sm ${historyFilter === 'all' ? 'active' : ''}`}
                  onClick={() => setHistoryFilter('all')}
                >
                  全部
                </button>
                <button
                  type="button"
                  className={`segmented-btn segmented-btn-sm ${historyFilter === 'ok' ? 'active' : ''}`}
                  onClick={() => setHistoryFilter('ok')}
                >
                  成功
                </button>
                <button
                  type="button"
                  className={`segmented-btn segmented-btn-sm ${historyFilter === 'err' ? 'active' : ''}`}
                  onClick={() => setHistoryFilter('err')}
                >
                  失败
                </button>
                {selectedProject && (
                  <button
                    type="button"
                    className={`segmented-btn segmented-btn-sm ${historyFilter === 'project' ? 'active' : ''}`}
                    onClick={() => setHistoryFilter('project')}
                  >
                    当前项目
                  </button>
                )}
              </div>
            </div>
          )}

          <div className="sidebar-content">
            {history.length === 0 ? (
              <div className="tree-empty">
                暂无历史调用记录
              </div>
            ) : paginatedHistory.length === 0 ? (
              <div className="tree-empty">
                当前筛选条件下无匹配记录
              </div>
            ) : (
              <div className="history-list">
                {paginatedHistory.map(h => {
                  const isOk = h.grpc_status === 'OK' || /^[2]\d{2}/.test(h.grpc_status);
                  const isWarn = h.grpc_status === 'PARTIAL' || h.grpc_status === 'CANCELLED';
                  const relTime = formatRelativeTime(h.created_at);
                  const badgeClass = isOk
                    ? 'status-badge-ok'
                    : isWarn
                    ? 'status-badge-warn'
                    : 'status-badge-error';
                  const titleColor = isOk
                    ? 'var(--color-success)'
                    : isWarn
                    ? 'var(--bg-batch)'
                    : 'var(--color-error)';
                  return (
                    <div
                      key={h.id}
                      className={`history-card ${activeHistoryId === h.id ? 'active' : ''}`}
                      onClick={() => handleRestoreHistory(h)}
                      title={h.is_batch ? '点击还原批量请求参数与完整批量结果到工作台' : '点击还原请求与响应到工作台'}
                    >
                      <div className="history-card-header">
                        <span className="history-card-method" style={{ color: titleColor }}>
                          {h.is_batch && (
                            <span className="history-batch-badge">
                              <Icon name={FaBolt} /> 批量
                            </span>
                          )}
                          {h.method_name}
                        </span>
                        <span className={`status-badge ${badgeClass}`}>
                          {h.grpc_status}
                        </span>
                      </div>
                      <div className="history-card-service">
                        {h.project_name ? `${h.project_name} · ` : ''}{h.service_name}
                      </div>
                      {h.is_batch && h.batch_summary && (
                        <div className="history-batch-summary tabular-nums">{h.batch_summary}</div>
                      )}
                      <div className="history-card-meta">
                        <span className="history-card-env" title={h.environment_name}>
                          {h.environment_name || '未知环境'}
                        </span>
                        <span className="history-card-timing">
                          {relTime && (
                            <span className="history-card-time">
                              <Icon name={FaClock} /> {relTime}
                            </span>
                          )}
                          <span className="tabular-nums">{h.elapsed_ms}ms</span>
                        </span>
                      </div>
                    </div>
                  );
                })}
              </div>
            )}
          </div>

          {filteredHistory.length > 0 && (
            <div className="history-pagination">
              <div className="history-pagination-row">
                <div className="history-page-size-wrap">
                  <select
                    className="history-page-select"
                    value={historyPageSize}
                    onChange={(e) => {
                      const newSize = Number(e.target.value);
                      setHistoryPageSize(newSize);
                      localStorage.setItem('historyPageSize', String(newSize));
                      setHistoryCurrentPage(1);
                    }}
                  >
                    <option value={10}>10 条/页</option>
                    <option value={20}>20 条/页</option>
                    <option value={50}>50 条/页</option>
                    <option value={100}>100 条/页</option>
                  </select>
                  <span className="tabular-nums">共 {filteredHistory.length} 条</span>
                </div>
                <div className="history-page-btn-group">
                  <button
                    type="button"
                    className="history-page-btn"
                    disabled={activePage === 1}
                    onClick={() => setHistoryCurrentPage(activePage - 1)}
                    title="上一页"
                  >
                    <Icon name={FaChevronLeft} />
                  </button>
                  <span className="history-page-indicator tabular-nums">
                    {activePage} / {totalPages || 1}
                  </span>
                  <button
                    type="button"
                    className="history-page-btn"
                    disabled={activePage === totalPages}
                    onClick={() => setHistoryCurrentPage(activePage + 1)}
                    title="下一页"
                  >
                    <Icon name={FaChevronRight} />
                  </button>
                </div>
              </div>
            </div>
          )}
        </aside>
      </div>

      {/* 批量请求配置弹窗 */}
      <BatchConfigModal
        open={showBatchModal}
        onClose={() => setShowBatchModal(false)}
        onStart={executeBatchInvoke}
        initialConfig={batchConfig}
        protocolLabel={selectedProject?.project_type === 'restful' ? 'RESTful' : selectedProject?.project_type === 'soap' ? 'SOAP' : 'gRPC'}
        methodTitle={selectedMethod ? `${selectedMethod.service_name} · ${selectedMethod.method_name}` : ''}
        targetEndpoint={selectedEnvEndpoint}
        running={batchRunning}
      />

      {/* Modal 1: Import Proto Dialog */}
      {showImportModal && (
        <div
          className="modal-overlay"
          onMouseDown={(e) => {
            if (e.target === e.currentTarget) setShowImportModal(false);
          }}
        >
          <form className="modal-content" onSubmit={handleImportProject}>
            <div className="modal-header">
              <h3>新建项目</h3>
              <button type="button" className="icon-btn" onClick={() => setShowImportModal(false)} aria-label="关闭弹窗">
                <Icon name={FaTimes} />
              </button>
            </div>

            <div className="modal-body">
              {importError && (
                <div className="modal-error-banner">
                  <Icon name={FaExclamationCircle} /> {importError}
                </div>
              )}

              <div className="form-group">
                <label>项目名称</label>
                <input
                  type="text"
                  placeholder="例如: Order Service"
                  className="form-input"
                  value={importProjName}
                  onChange={(e) => setImportProjName(e.target.value)}
                  required
                />
              </div>

              <div className="form-group">
                <label>版本号 (可选，留空默认使用当前毫秒时间戳)</label>
                <div className="version-input-row">
                  <input
                    type="text"
                    placeholder="例如: v1.0.0 或留空自动生成 ms 时间戳"
                    className="form-input"
                    value={importVersion}
                    onChange={(e) => setImportVersion(e.target.value)}
                    maxLength={64}
                  />
                  <button
                    type="button"
                    className="btn btn-sm"
                    onClick={() => setImportVersion(String(Date.now()))}
                    title="填入当前毫秒时间戳"
                  >
                    当前ms
                  </button>
                </div>
              </div>

              <div className="form-group">
                <label>项目类型</label>
                <div className="segmented-control segmented-control-full">
                  <button
                    type="button"
                    className={`segmented-btn ${importProjectType === 'grpc' ? 'active' : ''}`}
                    onClick={() => {
                      setImportProjectType('grpc');
                      setImportFile(null);
                      setImportFolderLocalPath('');
                      setImportFilePath('');
                    }}
                  >
                    gRPC 项目 (Proto)
                  </button>
                  <button
                    type="button"
                    className={`segmented-btn ${importProjectType === 'restful' ? 'active' : ''}`}
                    onClick={() => {
                      setImportProjectType('restful');
                      setImportFile(null);
                      setImportFolderLocalPath('');
                      setImportFilePath('');
                    }}
                  >
                    RESTful (Apifox / OpenAPI / SoapUI)
                  </button>
                  <button
                    type="button"
                    className={`segmented-btn ${importProjectType === 'soap' ? 'active' : ''}`}
                    onClick={() => {
                      setImportProjectType('soap');
                      setImportFile(null);
                      setImportFolderLocalPath('');
                      setImportFilePath('');
                    }}
                  >
                    SOAP / WSDL
                  </button>
                </div>
              </div>

              <div className="form-group">
                <label>配置来源</label>
                <div className="segmented-control segmented-control-full">
                  <button
                    type="button"
                    className={`segmented-btn ${importSourceType === 'file' ? 'active' : ''}`}
                    onClick={() => {
                      setImportSourceType('file');
                      setImportURL('');
                    }}
                  >
                    本地文件 / 文件夹
                  </button>
                  <button
                    type="button"
                    className={`segmented-btn ${importSourceType === 'url' ? 'active' : ''}`}
                    onClick={() => {
                      setImportSourceType('url');
                      setImportFile(null);
                      setImportFolderLocalPath('');
                      setImportFilePath('');
                    }}
                  >
                    URL 地址导入
                  </button>
                </div>
              </div>

              {importSourceType === 'file' ? (
                <div className="form-group">
                  <label>
                    {importProjectType === 'grpc'
                      ? 'Proto 文件、压缩包或本地文件夹'
                      : importProjectType === 'soap'
                      ? 'WSDL / XSD 压缩包或 Apifox / SoapUI 导出文件'
                      : 'API 导出配置文件'}
                  </label>
                  <div
                    id="import-drop-zone"
                    className={`file-upload-area ${dragOverImport ? 'dragover' : ''}`}
                    onDragOver={(e) => {
                      e.preventDefault();
                      setDragOverImport(true);
                    }}
                    onDragLeave={() => setDragOverImport(false)}
                    onDrop={async (e) => {
                      e.preventDefault();
                      setDragOverImport(false);
                      if (e.dataTransfer.files && e.dataTransfer.files.length > 0) {
                        await handleDroppedFile(e.dataTransfer.files[0]);
                      }
                    }}
                  >
                    <Icon name={FaUpload} />
                    {importProjectType === 'grpc' ? (
                      <>
                        <p>
                          <span className="upload-link" onClick={() => document.getElementById('proto-file-input')?.click()}>点击选择文件</span>
                          {" 或 "}
                          <span className="upload-link" onClick={handleSelectFolder}>选择本地文件夹</span>
                          {" 或拖拽至此处"}
                        </p>
                        <p style={{ fontSize: '0.75rem', opacity: 0.8 }}>
                          支持单个 .proto 文件，压缩包 (.zip, .tar, .tar.gz) 或本地文件夹
                        </p>
                      </>
                    ) : importProjectType === 'soap' ? (
                      <>
                        <p>
                          <span className="upload-link" onClick={() => document.getElementById('proto-file-input')?.click()}>点击选择文件</span>
                          {" 或拖拽至此处"}
                        </p>
                        <p style={{ fontSize: '0.75rem', opacity: 0.8 }}>
                          支持 .wsdl / .xml (WSDL &amp; SoapUI)、含外部 .xsd 的 .zip 压缩包以及 Apifox 导出的 .json
                        </p>
                      </>
                    ) : (
                      <>
                        <p>
                          <span className="upload-link" onClick={() => document.getElementById('proto-file-input')?.click()}>点击选择文件</span>
                          {" 或拖拽至此处"}
                        </p>
                        <p style={{ fontSize: '0.75rem', opacity: 0.8 }}>
                          支持 Apifox 导出的 JSON, OpenAPI JSON (.json) 或 SoapUI 导出的 XML (.xml) 文件
                        </p>
                      </>
                    )}
                  </div>
                  <input
                    type="file"
                    id="proto-file-input"
                    style={{ display: 'none' }}
                    accept={importProjectType === 'grpc' ? ".proto,.zip,.tar,.gz,.tgz" : importProjectType === 'soap' ? ".wsdl,.xml,.zip,.json" : ".json,.xml"}
                    onChange={(e) => {
                      if (e.target.files && e.target.files.length > 0) {
                        setImportFile(e.target.files[0]);
                        setImportFolderLocalPath('');
                        setImportFilePath('');
                      }
                    }}
                  />

                  {importFile && (
                    <div className="file-selected-info">
                      <span>{importFile.name} ({(importFile.size / 1024).toFixed(1)} KB)</span>
                      <button type="button" className="icon-btn icon-btn-danger" onClick={() => setImportFile(null)}>
                        <Icon name={FaTrash} />
                      </button>
                    </div>
                  )}

                  {importFolderLocalPath && (
                    <div className="file-selected-info">
                      <span style={{ wordBreak: 'break-all' }}>文件夹: {importFolderLocalPath}</span>
                      <button type="button" className="icon-btn icon-btn-danger" onClick={() => setImportFolderLocalPath('')}>
                        <Icon name={FaTrash} />
                      </button>
                    </div>
                  )}

                  {importFilePath && (
                    <div className="file-selected-info">
                      <span style={{ wordBreak: 'break-all' }}>文件: {importFilePath}</span>
                      <button type="button" className="icon-btn icon-btn-danger" onClick={() => setImportFilePath('')}>
                        <Icon name={FaTrash} />
                      </button>
                    </div>
                  )}
                </div>
              ) : (
                <div className="form-group">
                  <label>URL 配置文件地址</label>
                  <input
                    type="url"
                    placeholder={
                      importProjectType === 'grpc'
                        ? "例如: http://example.com/service.proto 或 zip 文件地址"
                        : importProjectType === 'soap'
                        ? "例如: http://example.com/ws/service?wsdl"
                        : "例如: http://example.com/openapi.json 或 apifox 导出 URL"
                    }
                    className="form-input"
                    value={importURL}
                    onChange={(e) => setImportURL(e.target.value)}
                    required
                  />
                  <p style={{ fontSize: '0.75rem', opacity: 0.8, marginTop: '4px' }}>
                    {importProjectType === 'soap'
                      ? '支持在线 ?wsdl 地址（自动递归拉取外部引用 XSD / WSDL）以及远程 ZIP / Apifox / SoapUI 配置。'
                      : '支持通过 HTTP(S) URL 加载接口配置文件（例如 Swagger API Docs URL）并导入项目。'}
                  </p>
                </div>
              )}
            </div>

            <div className="modal-footer">
              <button type="button" className="btn" onClick={() => setShowImportModal(false)}>
                取消
              </button>
              <button type="submit" className="btn btn-primary" disabled={importLoading}>
                {importLoading ? <div className="spinner" style={{ width: '14px', height: '14px' }} /> : '立即创建'}
              </button>
            </div>
          </form>
        </div>
      )}

      {/* Modal 1.5: Update Proto Dialog */}
      {showUpdateModal && selectedProject && (
        <div
          className="modal-overlay"
          onMouseDown={(e) => {
            if (e.target === e.currentTarget) setShowUpdateModal(false);
          }}
        >
          <form className="modal-content" onSubmit={handleUpdateProject}>
            <div className="modal-header">
              <h3>更新项目</h3>
              <button type="button" className="icon-btn" onClick={() => setShowUpdateModal(false)} aria-label="关闭弹窗">
                <Icon name={FaTimes} />
              </button>
            </div>

            <div className="modal-body">
              {updateError && (
                <div className="modal-error-banner">
                  <Icon name={FaExclamationCircle} /> {updateError}
                </div>
              )}

              <div className="form-group">
                <label>项目名称 (只读)</label>
                <input
                  type="text"
                  className="form-input"
                  value={selectedProject.name}
                  disabled
                  readOnly
                />
              </div>

              <div className="form-group">
                <label>新版本号 (可选，当前版本: {selectedProject.current_version || '-'})</label>
                <div className="version-input-row">
                  <input
                    type="text"
                    placeholder="留空默认生成当前毫秒时间戳，支持自定义"
                    className="form-input"
                    value={updateVersion}
                    onChange={(e) => setUpdateVersion(e.target.value)}
                    maxLength={64}
                  />
                  <button
                    type="button"
                    className="btn btn-sm"
                    onClick={() => setUpdateVersion(String(Date.now()))}
                    title="填入当前毫秒时间戳"
                  >
                    当前ms
                  </button>
                </div>
              </div>

              <div className="form-group">
                <label>更新来源</label>
                <div className="segmented-control segmented-control-full">
                  <button
                    type="button"
                    className={`segmented-btn ${updateSourceType === 'file' ? 'active' : ''}`}
                    onClick={() => {
                      setUpdateSourceType('file');
                      setUpdateURL('');
                    }}
                  >
                    {selectedProject.project_type === 'restful' || selectedProject.project_type === 'soap' ? '本地文件' : '本地文件 / 文件夹'}
                  </button>
                  <button
                    type="button"
                    className={`segmented-btn ${updateSourceType === 'url' ? 'active' : ''}`}
                    onClick={() => {
                      setUpdateSourceType('url');
                      setUpdateFile(null);
                      setUpdateFolderLocalPath('');
                      setUpdateFilePath('');
                    }}
                  >
                    URL 地址更新
                  </button>
                </div>
              </div>

              {updateSourceType === 'file' ? (
                <div className="form-group">
                  <label>
                    {selectedProject.project_type === 'restful'
                      ? 'API 导出配置文件'
                      : selectedProject.project_type === 'soap'
                      ? 'WSDL / XSD 压缩包或 Apifox / SoapUI 导出文件'
                      : 'Proto 文件、压缩包或本地文件夹'}
                  </label>
                  <div
                    id="update-drop-zone"
                    className={`file-upload-area ${dragOverUpdate ? 'dragover' : ''}`}
                    onDragOver={(e) => {
                      e.preventDefault();
                      setDragOverUpdate(true);
                    }}
                    onDragLeave={() => setDragOverUpdate(false)}
                    onDrop={async (e) => {
                      e.preventDefault();
                      setDragOverUpdate(false);
                      if (e.dataTransfer.files && e.dataTransfer.files.length > 0) {
                        await handleDroppedFileForUpdate(e.dataTransfer.files[0]);
                      }
                    }}
                  >
                    <Icon name={FaUpload} />
                    <p>
                      <span className="upload-link" onClick={() => document.getElementById('proto-update-file-input')?.click()}>点击选择新文件</span>
                      {selectedProject.project_type !== 'restful' && selectedProject.project_type !== 'soap' && (
                        <>
                          {" 或 "}
                          <span className="upload-link" onClick={handleSelectFolderForUpdate}>选择本地文件夹</span>
                        </>
                      )}
                      {" 或拖拽至此处"}
                    </p>
                    <p style={{ fontSize: '0.75rem', opacity: 0.8 }}>
                      {selectedProject.project_type === 'restful'
                        ? "支持 Apifox 导出的 JSON, OpenAPI JSON (.json) 或 SoapUI 导出的 XML (.xml) 文件"
                        : selectedProject.project_type === 'soap'
                        ? "支持 .wsdl / .xml (WSDL & SoapUI)、含外部 .xsd 的 .zip 压缩包以及 Apifox 导出的 .json"
                        : "支持单个 .proto 文件，压缩包 (.zip, .tar, .tar.gz) 或本地文件夹"}
                    </p>
                  </div>
                  <input
                    type="file"
                    id="proto-update-file-input"
                    style={{ display: 'none' }}
                    accept={
                      selectedProject.project_type === 'restful'
                        ? ".json,.xml"
                        : selectedProject.project_type === 'soap'
                        ? ".wsdl,.xml,.zip,.json"
                        : ".proto,.zip,.tar,.gz,.tgz"
                    }
                    onChange={(e) => {
                      if (e.target.files && e.target.files.length > 0) {
                        setUpdateFile(e.target.files[0]);
                        setUpdateFolderLocalPath('');
                        setUpdateFilePath('');
                      }
                    }}
                  />

                  {updateFile && (
                    <div className="file-selected-info">
                      <span>{updateFile.name} ({(updateFile.size / 1024).toFixed(1)} KB)</span>
                      <button type="button" className="icon-btn icon-btn-danger" onClick={() => setUpdateFile(null)}>
                        <Icon name={FaTrash} />
                      </button>
                    </div>
                  )}

                  {updateFolderLocalPath && (
                    <div className="file-selected-info">
                      <span style={{ wordBreak: 'break-all' }}>文件夹: {updateFolderLocalPath}</span>
                      <button type="button" className="icon-btn icon-btn-danger" onClick={() => setUpdateFolderLocalPath('')}>
                        <Icon name={FaTrash} />
                      </button>
                    </div>
                  )}

                  {updateFilePath && (
                    <div className="file-selected-info">
                      <span style={{ wordBreak: 'break-all' }}>文件: {updateFilePath}</span>
                      <button type="button" className="icon-btn icon-btn-danger" onClick={() => setUpdateFilePath('')}>
                        <Icon name={FaTrash} />
                      </button>
                    </div>
                  )}
                </div>
              ) : (
                <div className="form-group">
                  <label>URL 配置文件地址</label>
                  <input
                    type="url"
                    placeholder="例如: http://example.com/openapi.json 或 apifox 导出 URL"
                    className="form-input"
                    value={updateURL}
                    onChange={(e) => setUpdateURL(e.target.value)}
                    required
                  />
                  <p style={{ fontSize: '0.75rem', opacity: 0.8, marginTop: '4px' }}>
                    支持通过 HTTP(S) URL 加载最新的接口定义配置文件并更新项目。
                  </p>
                </div>
              )}
            </div>

            <div className="modal-footer">
              <button type="button" className="btn" onClick={() => setShowUpdateModal(false)}>
                取消
              </button>
              <button type="submit" className="btn btn-primary" disabled={updateLoading}>
                {updateLoading ? <div className="spinner" style={{ width: '14px', height: '14px' }} /> : '立即更新'}
              </button>
            </div>
          </form>
        </div>
      )}

      {/* Modal 2: Environment Manager Dialog */}
      {showEnvModal && (
        <div
          className="modal-overlay"
          onMouseDown={(e) => {
            if (e.target === e.currentTarget) setShowEnvModal(false);
          }}
        >
          <div className="modal-content env-modal-content">
            <div className="modal-header">
              <h3>请求环境配置管理</h3>
              <button type="button" className="icon-btn" onClick={() => setShowEnvModal(false)} aria-label="关闭弹窗">
                <Icon name={FaTimes} />
              </button>
            </div>

            <div className="modal-body env-modal-body">
              {/* Left Column: Existing environments list */}
              <div className="env-modal-sidebar">
                <div className="env-modal-sidebar-head">
                  <span className="env-modal-sidebar-title">环境列表</span>
                  <button
                    type="button"
                    className="btn btn-xs"
                    onClick={() => {
                      setEditingEnv({});
                      setEnvFormMetadata([{ key: '', value: '', enabled: true }]);
                      setProjectEnvOverrides({});
                    }}
                  >
                    <Icon name={FaPlus} /> 新建环境
                  </button>
                </div>
                <div className="env-manager-list">
                  {envs.map(env => {
                    const isEditing = editingEnv?.id === env.id;
                    return (
                      <div
                        key={env.id}
                        className={`env-manager-item ${isEditing ? 'active' : ''}`}
                        onClick={() => openEnvModal(env)}
                      >
                        <div className="env-manager-item-info">
                          <div className="env-manager-item-name">
                            <span className="env-manager-item-name-text">{env.name}</span>
                            {env.tls_enabled && <span className="env-tls-tag">TLS</span>}
                          </div>
                          <div className="env-manager-item-url">{env.host}:{env.port}</div>
                        </div>
                        <div className="env-manager-actions" onClick={e => e.stopPropagation()}>
                          <button
                            type="button"
                            className="icon-btn icon-btn-danger"
                            onClick={() => handleDeleteEnv(env.id)}
                            title="删除环境"
                          >
                            <Icon name={FaTrash} />
                          </button>
                        </div>
                      </div>
                    );
                  })}
                </div>
              </div>

              {/* Right Column: Edit / Create Form */}
              <div className="env-modal-form-pane">
                <form id="env-form" className="env-form" onSubmit={handleSaveEnv}>
                  <div className="env-form-heading">
                    {editingEnv?.id ? '修改环境参数' : '新建环境配置'}
                  </div>

                  <div className="form-group">
                    <label>环境名称</label>
                    <input
                      type="text"
                      placeholder="例如: Staging 环境"
                      className="form-input"
                      value={editingEnv?.name || ''}
                      onChange={(e) => setEditingEnv({ ...editingEnv, name: e.target.value })}
                      required
                    />
                  </div>

                  <div className="form-row">
                    <div className="form-group" style={{ flex: 3 }}>
                      <label>Host 主机</label>
                      <input
                        type="text"
                        placeholder="localhost 或 ip/域名"
                        className="form-input"
                        value={editingEnv?.host || ''}
                        onChange={(e) => setEditingEnv({ ...editingEnv, host: e.target.value })}
                        required
                      />
                    </div>
                    <div className="form-group" style={{ flex: 1.2 }}>
                      <label>Port 端口</label>
                      <input
                        type="number"
                        placeholder="50051"
                        className="form-input"
                        value={editingEnv?.port || ''}
                        onChange={(e) => setEditingEnv({ ...editingEnv, port: e.target.value ? Number(e.target.value) : '' as any })}
                        required
                      />
                    </div>
                    <div className="form-group" style={{ flex: 1.4 }}>
                      <label>请求超时 (秒)</label>
                      <input
                        type="number"
                        placeholder="30"
                        title="输入 0 表示无超时限制 (Debug时推荐)"
                        className="form-input"
                        value={editingEnv?.timeout_sec !== undefined && editingEnv?.timeout_sec !== null ? editingEnv.timeout_sec : 30}
                        onChange={(e) => setEditingEnv({ ...editingEnv, timeout_sec: e.target.value ? Number(e.target.value) : 0 })}
                      />
                      <span className="form-hint">0 表示无限制 (Debug)</span>
                    </div>
                  </div>

                  <label className="checkbox-label">
                    <input
                      type="checkbox"
                      className="custom-checkbox"
                      checked={!!editingEnv?.tls_enabled}
                      onChange={(e) => setEditingEnv({ ...editingEnv, tls_enabled: e.target.checked })}
                    />
                    <span>启用 TLS 连接安全加密 (自动跳过自签名证书验证)</span>
                  </label>

                  {projects.length > 0 && (
                    <div className="form-group">
                      <label>项目请求路径与端口覆盖 (可选)</label>
                      <div className="env-override-list">
                        {projects.map(proj => {
                          const override = projectEnvOverrides[proj.id] || { port: '', basePath: '' };
                          return (
                            <div key={proj.id} className="env-override-row">
                              <div className="env-override-name" title={proj.name}>
                                {proj.name}
                              </div>
                              <input
                                type="number"
                                placeholder="覆盖端口"
                                className="form-input env-override-port"
                                value={override.port}
                                onChange={(e) => {
                                  setProjectEnvOverrides({
                                    ...projectEnvOverrides,
                                    [proj.id]: { ...override, port: e.target.value }
                                  });
                                }}
                              />
                              <input
                                type="text"
                                placeholder="路径前缀 (如 /api/v1)"
                                className="form-input env-override-path"
                                value={override.basePath}
                                onChange={(e) => {
                                  setProjectEnvOverrides({
                                    ...projectEnvOverrides,
                                    [proj.id]: { ...override, basePath: e.target.value }
                                  });
                                }}
                              />
                            </div>
                          );
                        })}
                      </div>
                    </div>
                  )}

                  {/* Form Metadata header */}
                  <div className="form-group">
                    <label>预设环境 Headers / Metadata (可选)</label>
                    <div style={{ display: 'flex', flexDirection: 'column', gap: '8px' }}>
                      {envFormMetadata.map((item, idx) => (
                        <div key={idx} className="metadata-row">
                          <input
                            type="text"
                            placeholder="Key (如 token)"
                            className="metadata-input"
                            value={item.key}
                            onChange={(e) => handleEnvMetadataChange(idx, 'key', e.target.value)}
                          />
                          <input
                            type="text"
                            placeholder="Value"
                            className="metadata-input"
                            value={item.value}
                            onChange={(e) => handleEnvMetadataChange(idx, 'value', e.target.value)}
                          />
                          <button type="button" className="btn btn-danger btn-sm" onClick={() => removeEnvMetadataRow(idx)}>
                            <Icon name={FaTrash} />
                          </button>
                        </div>
                      ))}
                      <button type="button" className="btn btn-sm" onClick={addEnvMetadataRow} style={{ alignSelf: 'flex-start' }}>
                        <Icon name={FaPlus} /> 新增键值
                      </button>
                    </div>
                  </div>
                </form>
              </div>
            </div>

            <div className="modal-footer">
              {editingEnv?.id && (
                <button
                  type="button"
                  className="btn"
                  onClick={() => {
                    setEditingEnv({});
                    setEnvFormMetadata([{ key: '', value: '', enabled: true }]);
                    setProjectEnvOverrides({});
                  }}
                >
                  切换到新建
                </button>
              )}
              <button type="button" className="btn" onClick={() => setShowEnvModal(false)}>
                关闭
              </button>
              <button type="submit" form="env-form" className="btn btn-primary">
                {editingEnv?.id ? '保存修改' : '创建环境'}
              </button>
            </div>
          </div>
        </div>
      )}

      {/* Modal 3: Save Example Dialog */}
      {showSaveExampleModal && (
        <div
          className="modal-overlay"
          onMouseDown={(e) => {
            if (e.target === e.currentTarget) setShowSaveExampleModal(false);
          }}
        >
          <form className="modal-content" onSubmit={handleSaveExample}>
            <div className="modal-header">
              <h3>保存当前参数为样例</h3>
              <button type="button" className="icon-btn" onClick={() => setShowSaveExampleModal(false)} aria-label="关闭弹窗">
                <Icon name={FaTimes} />
              </button>
            </div>

            <div className="modal-body">
              {examples.length > 0 && (
                <div className="form-group">
                  <label>保存方式</label>
                  <div className="segmented-control segmented-control-full">
                    <button
                      type="button"
                      className={`segmented-btn ${saveMode === 'new' ? 'active' : ''}`}
                      onClick={() => {
                        setSaveMode('new');
                        setExampleSaveName('');
                      }}
                    >
                      保存为新样例
                    </button>
                    <button
                      type="button"
                      className={`segmented-btn ${saveMode === 'overwrite' ? 'active' : ''}`}
                      onClick={() => {
                        setSaveMode('overwrite');
                        const defaultEx = selectedExample || (examples.length > 0 ? examples[0] : null);
                        if (defaultEx) {
                          setOverwriteExampleId(defaultEx.id);
                          setExampleSaveName(defaultEx.name);
                        }
                      }}
                    >
                      覆盖已有样例
                    </button>
                  </div>
                </div>
              )}

              {saveMode === 'overwrite' && examples.length > 0 && (
                <div className="form-group">
                  <label>选择要覆盖的样例</label>
                  <select
                    className="form-input form-select"
                    value={overwriteExampleId}
                    onChange={(e) => {
                      const id = Number(e.target.value);
                      setOverwriteExampleId(id);
                      const ex = examples.find(x => x.id === id);
                      if (ex) {
                        setExampleSaveName(ex.name);
                      }
                    }}
                    required
                  >
                    {examples.map((ex) => (
                      <option key={ex.id} value={ex.id}>
                        {ex.name}
                      </option>
                    ))}
                  </select>
                </div>
              )}

              <div className="form-group">
                <label>样例别名</label>
                <input
                  type="text"
                  placeholder="如: 测试空数据、常规下单请求"
                  className="form-input"
                  value={exampleSaveName}
                  onChange={(e) => setExampleSaveName(e.target.value)}
                  required
                  autoFocus
                />
              </div>

              {batchResult && (
                <div className="save-example-batch-hint">
                  <Icon name={FaBolt} />
                  <span>
                    将同时保存当前批量结果快照（成功 {batchResult.success_count} / {batchResult.completed_count}，QPS {batchResult.qps.toFixed(1)}）
                  </span>
                </div>
              )}
            </div>

            <div className="modal-footer">
              <button type="button" className="btn" onClick={() => setShowSaveExampleModal(false)}>
                取消
              </button>
              <button type="submit" className="btn btn-primary">
                确认保存
              </button>
            </div>
          </form>
        </div>
      )}

      {/* 项目版本管理弹窗 */}
      <ProjectVersionsModal
        open={showVersionsModal}
        project={selectedProject}
        versions={projectVersions}
        loading={versionsLoading}
        onClose={() => setShowVersionsModal(false)}
        onSwitch={handleSwitchVersion}
        onRename={handleRenameVersion}
        onDelete={handleDeleteVersion}
        onExportVersion={handleExportVersionZip}
      />

      {/* 全局统一样式确认弹窗 */}
      <ConfirmDialog
        open={!!confirmState?.open}
        title={confirmState?.title || ''}
        message={confirmState?.message || ''}
        confirmText={confirmState?.confirmText}
        variant={confirmState?.variant}
        onConfirm={() => {
          confirmState?.onConfirm();
        }}
        onCancel={() => setConfirmState(null)}
      />
    </div>
  );
}
