# gRPC Workbench Design

## Goal

Build a Windows-first desktop tool for visually managing and invoking gRPC APIs from uploaded proto definitions. The tool should let users upload or update proto files and dependency archives, browse services and methods, edit JSON request payloads, select request environments, execute calls, save examples, and query call history.

## Technology

- Desktop shell: Wails, using Microsoft WebView2 on Windows.
- Backend: Go.
- Frontend: React with TypeScript.
- Local storage: SQLite.
- gRPC invocation: Go backend dynamically loads uploaded proto descriptors and invokes unary gRPC methods.

Go is the recommended backend because it has strong gRPC and protobuf support, compiles cleanly to Windows executables, starts quickly, and has a simpler implementation path for dynamic proto invocation than Rust for this specific domain.

## First Version Scope

The first version supports:

- Uploading a single `.proto` file.
- Uploading proto dependency archives from a root directory package:
  - `.zip`
  - `.tar`
  - `.tar.gz`
- Updating an existing proto project by re-uploading a file or archive.
- Parsing uploaded proto files into packages, services, methods, request message types, and response message types.
- Browsing services and methods in the UI.
- Rendering an editable JSON request body for the selected method.
- Managing environments with:
  - Name
  - Host
  - Port
  - TLS enabled or disabled
  - Metadata key/value entries
- Executing unary gRPC requests against the selected environment.
- Displaying response JSON, status, error message, and elapsed time.
- Saving multiple request examples per method.
- Saving optional response examples per method.
- Querying call history by proto project, service, method, environment, status, and time.

The first version does not implement streaming calls. Client streaming, server streaming, and bidirectional streaming will be designed as a later enhancement because they need a different request/response interaction model.

`.rar` upload support is designed as an extension point. The UI can mention unsupported archive type if no local extraction dependency is available.

## User Experience

The app opens as a desktop window, not an external browser tab.

The main screen is a gRPC workbench:

- Left navigation:
  - Proto projects
  - Services
  - Methods
- Top bar:
  - Current environment selector
  - Upload/update proto button
  - Environment management entry
- Main editor:
  - Selected package, service, and method
  - JSON request editor
  - Metadata editor
  - Invoke button
- Result panel:
  - Response JSON
  - gRPC status
  - Error details
  - Elapsed time
- Supporting panels:
  - Saved examples
  - Call history

The UI should feel like an operational tool rather than a marketing page: dense, predictable, and easy to scan.

## Data Model

SQLite stores the application state locally.

Core tables:

- `proto_projects`
  - id
  - name
  - source_type
  - root_path
  - created_at
  - updated_at
- `proto_files`
  - id
  - project_id
  - relative_path
  - content_hash
  - created_at
- `rpc_methods`
  - id
  - project_id
  - package_name
  - service_name
  - method_name
  - request_type
  - response_type
  - client_streaming
  - server_streaming
- `environments`
  - id
  - name
  - host
  - port
  - tls_enabled
  - metadata_json
  - created_at
  - updated_at
- `request_examples`
  - id
  - method_id
  - name
  - request_json
  - metadata_json
  - response_example_json
  - created_at
  - updated_at
- `call_history`
  - id
  - method_id
  - environment_id
  - request_json
  - metadata_json
  - response_json
  - grpc_status
  - error_message
  - elapsed_ms
  - created_at

## Backend Components

### Proto Import Service

Handles uploaded files and archives.

Responsibilities:

- Detect upload type.
- Extract supported archives into a managed project directory.
- Preserve relative paths so proto imports resolve from the archive root.
- Parse proto definitions.
- Store discovered service and method metadata.
- Replace existing project metadata when the project is updated.

### Descriptor Service

Builds dynamic protobuf descriptors from uploaded proto files.

Responsibilities:

- Resolve imports.
- Expose service, method, request type, and response type metadata to the UI.
- Generate starter JSON request payloads from protobuf message descriptors.

### Environment Service

Manages local request targets.

Responsibilities:

- Create, update, delete, and list environments.
- Validate host, port, TLS, and metadata input.

### Invocation Service

Executes gRPC calls.

Responsibilities:

- Build a dynamic request message from JSON.
- Apply selected environment target and metadata.
- Invoke unary gRPC methods.
- Convert dynamic response messages back to JSON.
- Store call history.

### Example Service

Manages saved request and response examples per method.

Responsibilities:

- Create, update, delete, and list examples.
- Load an example into the request editor.

### History Service

Provides searchable call history.

Responsibilities:

- Store request, response, status, error, elapsed time, and environment.
- Query by project, service, method, environment, status, and time range.

## Frontend Components

- `ProtoProjectPanel`: upload, update, and select proto projects.
- `ServiceTree`: browse parsed packages, services, and methods.
- `EnvironmentSelector`: pick the active environment.
- `EnvironmentDialog`: manage host, port, TLS, and metadata.
- `RequestEditor`: edit JSON request payload and validate JSON.
- `MetadataEditor`: manage request metadata key/value entries.
- `ResponseViewer`: show JSON response, gRPC status, errors, and elapsed time.
- `ExamplePanel`: save and load request/response examples.
- `HistoryPanel`: query previous calls and reload a request into the editor.

## Error Handling

Upload errors should clearly explain:

- Unsupported file type.
- Archive extraction failure.
- Missing imported proto file.
- Proto parse failure and file path.
- Duplicate or invalid project update.

Invocation errors should show:

- Connection failure.
- TLS handshake failure.
- Method not found.
- Invalid JSON request.
- Protobuf JSON mapping error.
- gRPC status code and message.

The app should keep failed calls in history when a request was attempted.

## Testing Strategy

Backend tests cover:

- Upload type detection.
- Archive extraction path preservation.
- Proto parsing and import resolution.
- Method discovery.
- Starter JSON generation.
- Environment validation.
- JSON request to dynamic protobuf conversion.
- Unary invocation against an in-process test gRPC server.
- Call history persistence and filtering.

Frontend tests cover:

- Service tree rendering from backend method metadata.
- JSON validation states.
- Environment form validation.
- Example save/load flows.
- History filtering and request reload behavior.

End-to-end verification covers:

- Launching the Wails app in development mode.
- Uploading a sample proto package.
- Creating an environment.
- Selecting a method.
- Editing JSON.
- Invoking a test service.
- Saving an example.
- Finding the call in history.

## Open Extension Points

- Streaming call support.
- `.rar` extraction through an optional local dependency.
- Import from remote git repositories.
- Export and import workspace data.
- Authentication helper presets.
- grpc reflection support for services that expose descriptors at runtime.
