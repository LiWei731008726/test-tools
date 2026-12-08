# Proto API Workbench

基于 **Go + Wails v2 + React + TypeScript + SQLite** 构建的本地桌面端 **gRPC & RESTful 接口调试工作台**。

## 核心功能

- **多协议项目导入与本地数据库存储**：
  - 支持单个 `.proto`、`.zip` / `.tar` / `.tar.gz` 压缩包、本地文件夹及 HTTP(S) URL 导入 gRPC 项目；
  - 支持 Apifox JSON、OpenAPI/Swagger JSON、SoapUI XML 导入 RESTful 项目；
  - 所有源码与接口快照均直接持久化至本地 SQLite 数据库，纯内存解析 `.proto`（含多级子目录 `import` 与内置 Well-Known Types）。
- **项目多版本管理**：
  - 每次更新项目自动保存新版本快照（默认使用当前毫秒时间戳作为版本号，支持导入/更新时自定义及事后随时修改）；
  - 支持历史版本列表查看、一键切换/回滚（无损保留历史预设样例与调用记录）、单版本 ZIP 导出及历史版本删除。
- **环境与公共请求头继承**：
  - 支持多环境配置（Host、端口、TLS、超时时间、项目级端口/BasePath 覆盖）与环境变量模板 `{{var}}`；
  - 环境预设的公共 Headers / Metadata 自动继承注入到单次与批量请求中，并支持单次请求覆盖。
- **并发批量请求与结果快照**：
  - 支持配置总请求数、并发数、间隔延迟及动态变量（`{{uuid}}`、`{{seq}}`、`{{index}}`、`{{timestamp}}`）；
  - 实时进度推送，提供 QPS、成功率、Avg/Min/Max/P50/P95/P99 延迟统计与单条明细查看；
  - 支持将批量结果保存至预设样例，以及将单次批量执行合并为 1 条批量调用历史记录并支持点击还原。
- **桌面原生体验**：单实例防重复启动、系统托盘驻留、工作区多面板拖拽调整大小。

## 目录结构

```text
proto-api/
├── main.go                     # Wails 应用入口与窗口配置
├── app.go                      # 后端业务方法与 Wails 绑定 API
├── batch.go                    # 并发批量请求执行引擎
├── tray.go                     # 系统托盘与最小化控制
├── single_instance.go          # 本地单实例锁与窗口唤醒
├── app_test.go                 # 后端端到端集成测试
├── single_instance_test.go     # 单实例单元测试
├── internal/                   # 内部业务包
│   ├── db/                     # SQLite Schema、迁移与 CRUD
│   ├── grpc/                   # 动态 gRPC 调用客户端
│   ├── proto/                  # .proto 纯内存提取、解析与模板生成
│   └── restful/                # RESTful 配置解析与 HTTP 客户端
├── frontend/                   # React + TypeScript + Vite 前端工程
├── docs/                       # 架构与设计文档
├── scripts/                    # 打包编译脚本 (build.ps1 / build.bat)
└── build/                      # Wails 打包图标与平台资源
```

## 开发与构建

### 开发模式运行
```bash
wails dev
```

### 运行测试
```bash
go test -v ./...
```

### 前端单独构建
```bash
cd frontend
npm install
npm run build
```

### 打包生产可执行文件
```powershell
.\scripts\build.ps1
```
构建产物位于 `build/bin/proto-api.exe`。
