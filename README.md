# Proto API Workbench (Viva 原生桌面版)

基于 **Go + Viva (`github.com/vivaui/viva`) + SQLite** 构建的纯原生 GPU 渲染桌面端 **gRPC / RESTful / SOAP 接口调试工作台**。

本分支 (`feat/viva-ui`) 彻底移除了 Wails、WebView 与前端 Node.js/React 构建链，所有界面直接通过操作系统原生窗口与 GPU 接口渲染（Windows Direct3D 11 / macOS Metal / Linux Vulkan），单可执行文件分发，静止时零轮询、零空闲 CPU 占用。

## 核心功能

- **多协议项目导入与本地数据库存储**：
  - 支持单个 `.proto`、`.zip` / `.tar` / `.tar.gz` 压缩包、本地文件夹、拖拽及 HTTP(S) URL 导入 gRPC 项目；
  - 支持 Apifox JSON、OpenAPI/Swagger JSON、SoapUI XML 导入 RESTful 项目；
  - 支持 WSDL / XSD 压缩包、在线 `?wsdl`、Apifox 与 SoapUI 导入 SOAP 1.1 / 1.2 项目；
  - 所有源码与接口快照均直接持久化至本地 SQLite 数据库。
- **项目多版本管理**：
  - 支持历史版本列表查看、一键切换/回滚、行内修改版本号、单版本 ZIP 导出及历史版本删除。
- **环境与公共请求头继承**：
  - 支持多环境配置（Host、端口、TLS、超时时间、项目级端口/BasePath 覆盖）与环境变量模板 `{{var}}`；
  - 环境预设的公共 Headers / Metadata 自动继承注入到单次与批量请求中，并支持单次请求勾选禁用或覆盖。
- **并发批量请求与结果快照**：
  - 支持配置总请求数、并发协程数、间隔延迟及动态变量（`{{uuid}}`、`{{seq}}`、`{{index}}`、`{{timestamp}}`）；
  - 实时进度推送，提供 QPS、成功率、Avg/Min/Max/P50/P95/P99 延迟统计与单条明细查看。
- **桌面原生体验**：单实例防重复启动、Viva 原生系统托盘驻留（事件驱动无轮询）、多面板自由拖拽调整大小、暗色/亮色主题切换。

## 目录结构

```text
proto-api/
├── main.go                     # Viva 原生应用入口、单实例监听与窗口生命周期
├── app.go                      # 后端核心业务与对话框适配
├── batch.go                    # 并发批量请求执行引擎
├── tray.go                     # Viva 原生系统托盘 (StatusItem)
├── single_instance.go          # 本地单实例锁与窗口唤醒
├── ui_model.go                 # Viva 工作台状态模型与异步调度
├── ui_layout.go                # 顶部导航与三栏工作区主布局
├── ui_sidebar.go               # 左侧项目、版本、接口树与预设样例边栏
├── ui_workspace.go             # 中央请求编辑与单次响应面板
├── ui_batch.go                 # 批量并发配置弹窗与结果统计面板
├── ui_history.go               # 右侧调用历史抽屉与分页筛选
├── ui_modals.go                # 导入/更新/环境/保存样例/版本/确认弹窗
├── ui_theme.go                 # 工作台深浅主题与复用组件
├── ui_formatters.go            # JSON/XML 格式化、文件响应与 Metadata 工具
├── headless_viva.go            # 无头 UI 验证入口 (-tags vivahead)
├── internal/                   # 内部业务包 (db / grpc / proto / restful / soap)
├── scripts/                    # 原生编译脚本 (build.ps1 / build.bat)
└── build/                      # 应用图标资源与编译输出目录
```

## 开发与构建

### 直接运行
```bash
go run .
```

### 运行测试（含 Viva 无头驱动 UI 测试）
```bash
go test -v -count=1 ./...
```

### 无头布局与可访问性检查
```bash
go build -tags vivahead -o build/bin/proto-api-head.exe .
VIVA_HEADLESS=1 ./build/bin/proto-api-head.exe
```

### 打包生产可执行文件
```powershell
.\scripts\build.ps1
```
构建产物位于 `build/bin/proto-api.exe`。
