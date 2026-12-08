# gRPC Workbench 设计文档

## 目标

构建一个以 Windows 为主要使用场景的桌面工具，用于可视化管理和调用基于 proto 定义的 gRPC 接口。工具需要支持上传或更新 proto 文件及其依赖包，浏览服务和方法，编辑 JSON 请求参数，选择不同请求环境，执行调用，保存调用样例，并查询历史请求和响应结果。

## 技术方案

- 桌面外壳：Wails，在 Windows 上使用 Microsoft WebView2。
- 后端语言：Go。
- 前端技术：React + TypeScript。
- 本地存储：SQLite。
- gRPC 调用：Go 后端动态加载上传后的 proto 描述信息，并执行 unary gRPC 方法调用。

推荐使用 Go 作为后端语言，原因是 Go 的 gRPC 和 protobuf 生态成熟，Windows 下编译和分发简单，启动速度快，并且在“动态解析 proto 后进行调用”这个场景里，实现路径比 Rust 更稳妥。

## 第一版范围

第一版支持以下能力：

- 上传单个 `.proto` 文件。
- 上传从根目录打包的 proto 依赖包：
  - `.zip`
  - `.tar`
  - `.tar.gz`
- 通过重新上传文件或压缩包来更新已有 proto 项目。
- 解析上传的 proto 文件，提取 package、service、method、请求消息类型和响应消息类型。
- 在页面中浏览 service 和 method。
- 根据选中的 method 渲染可编辑的 JSON 请求体。
- 管理请求环境：
  - 环境名称
  - Host
  - Port
  - 是否启用 TLS
  - Metadata 键值对
- 根据选中的环境执行 unary gRPC 请求。
- 展示响应 JSON、gRPC 状态、错误信息和耗时。
- 为每个 method 保存多个请求样例。
- 为每个 method 保存可选的响应样例。
- 根据 proto 项目、service、method、环境、状态和时间查询调用历史。

第一版不实现 streaming 调用。client streaming、server streaming 和 bidirectional streaming 需要不同的交互模型，后续作为独立增强功能设计。

`.rar` 上传支持作为扩展点保留。如果本机没有可用的解压依赖，页面应提示当前不支持该压缩格式。

## 用户体验

应用以桌面窗口形式打开，不需要跳转到外部浏览器标签页。

主界面是一个 gRPC 调用工作台：

- 左侧导航：
  - Proto 项目
  - Service 列表
  - Method 列表
- 顶部区域：
  - 当前环境选择器
  - 上传/更新 proto 按钮
  - 环境管理入口
- 中间编辑区：
  - 当前选中的 package、service 和 method
  - JSON 请求编辑器
  - Metadata 编辑器
  - 调用按钮
- 结果区域：
  - 响应 JSON
  - gRPC 状态
  - 错误详情
  - 请求耗时
- 辅助区域：
  - 已保存样例
  - 调用历史

界面风格应接近运维和接口调试工具，重点是信息密度、可扫描性和操作效率，不做营销型首页。

## 数据模型

应用状态存储在本地 SQLite 中。

核心表：

- `proto_projects`
  - `id`
  - `name`
  - `source_type`
  - `root_path`
  - `created_at`
  - `updated_at`
- `proto_files`
  - `id`
  - `project_id`
  - `relative_path`
  - `content_hash`
  - `created_at`
- `rpc_methods`
  - `id`
  - `project_id`
  - `package_name`
  - `service_name`
  - `method_name`
  - `request_type`
  - `response_type`
  - `client_streaming`
  - `server_streaming`
- `environments`
  - `id`
  - `name`
  - `host`
  - `port`
  - `tls_enabled`
  - `metadata_json`
  - `created_at`
  - `updated_at`
- `request_examples`
  - `id`
  - `method_id`
  - `name`
  - `request_json`
  - `metadata_json`
  - `response_example_json`
  - `created_at`
  - `updated_at`
- `call_history`
  - `id`
  - `method_id`
  - `environment_id`
  - `request_json`
  - `metadata_json`
  - `response_json`
  - `grpc_status`
  - `error_message`
  - `elapsed_ms`
  - `created_at`

## 后端组件

### Proto 导入服务

负责处理上传的 proto 文件和压缩包。

职责：

- 识别上传类型。
- 将支持的压缩包解压到受管理的项目目录。
- 保留相对路径，确保 proto import 可以从压缩包根目录正确解析。
- 解析 proto 定义。
- 存储解析出的 service 和 method 元数据。
- 更新 proto 项目时替换旧的项目元数据。

### 描述信息服务

根据上传后的 proto 文件构建动态 protobuf 描述信息。

职责：

- 解析 import 依赖。
- 向前端暴露 service、method、请求类型和响应类型元数据。
- 根据 protobuf message 描述生成初始 JSON 请求模板。

### 环境服务

管理本地请求目标。

职责：

- 创建、更新、删除和查询环境。
- 校验 host、port、TLS 和 metadata 输入。

### 调用服务

执行 gRPC 请求。

职责：

- 根据 JSON 构建动态请求消息。
- 应用选中环境的目标地址和 metadata。
- 调用 unary gRPC 方法。
- 将动态响应消息转换为 JSON。
- 存储调用历史。

### 样例服务

管理每个 method 下保存的请求样例和响应样例。

职责：

- 创建、更新、删除和查询样例。
- 将样例加载到请求编辑器。

### 历史服务

提供可查询的调用历史。

职责：

- 保存请求、响应、状态、错误、耗时和环境信息。
- 支持按项目、service、method、环境、状态和时间范围查询。

## 前端组件

- `ProtoProjectPanel`：上传、更新和选择 proto 项目。
- `ServiceTree`：浏览解析出的 package、service 和 method。
- `EnvironmentSelector`：选择当前请求环境。
- `EnvironmentDialog`：管理 host、port、TLS 和 metadata。
- `RequestEditor`：编辑 JSON 请求体并校验 JSON 格式。
- `MetadataEditor`：管理请求 metadata 键值对。
- `ResponseViewer`：展示响应 JSON、gRPC 状态、错误和耗时。
- `ExamplePanel`：保存和加载请求/响应样例。
- `HistoryPanel`：查询历史调用，并将历史请求重新加载到编辑器。

## 错误处理

上传错误需要明确说明：

- 不支持的文件类型。
- 压缩包解压失败。
- 缺失被 import 的 proto 文件。
- proto 解析失败及对应文件路径。
- 重复或无效的项目更新。

调用错误需要展示：

- 连接失败。
- TLS 握手失败。
- 找不到方法。
- 请求 JSON 无效。
- Protobuf JSON 映射失败。
- gRPC 状态码和错误消息。

只要实际发起过请求，即使调用失败，也需要将记录保存到历史中。

## 测试策略

后端测试覆盖：

- 上传类型识别。
- 压缩包解压后的路径保留。
- proto 解析和 import 依赖解析。
- method 发现。
- 初始 JSON 请求模板生成。
- 环境配置校验。
- JSON 请求到动态 protobuf 消息的转换。
- 使用进程内测试 gRPC 服务进行 unary 调用。
- 调用历史持久化和过滤查询。

前端测试覆盖：

- 根据后端 method 元数据渲染 service tree。
- JSON 校验状态。
- 环境表单校验。
- 样例保存和加载流程。
- 历史过滤和请求重新加载行为。

端到端验证覆盖：

- 以开发模式启动 Wails 应用。
- 上传样例 proto 包。
- 创建环境。
- 选择 method。
- 编辑 JSON。
- 调用测试服务。
- 保存样例。
- 在历史中找到对应调用记录。

## 后续扩展点

- Streaming 调用支持。
- 通过可选本地依赖支持 `.rar` 解压。
- 从远程 Git 仓库导入 proto。
- 工作区数据导入和导出。
- 鉴权配置预设。
- 对暴露 gRPC reflection 的服务支持运行时描述信息读取。
