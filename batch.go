package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"grpc-workbench/internal/db"
	"grpc-workbench/internal/grpc"
	"grpc-workbench/internal/proto"
	"grpc-workbench/internal/restful"
	"grpc-workbench/internal/soap"

	"github.com/jhump/protoreflect/desc"
	"github.com/wailsapp/wails/v2/pkg/runtime"
	googlegrpc "google.golang.org/grpc"
)

// BatchInvokeRequest 定义批量并发请求入参
type BatchInvokeRequest struct {
	MethodID      int64  `json:"method_id"`
	EnvironmentID int64  `json:"environment_id"`
	RequestJSON   string `json:"request_json"`
	MetadataJSON  string `json:"metadata_json"`
	RequestType   string `json:"request_type"` // 可选，RESTful 模式下由前端传入当前选中的 payload 类型
	SOAPVersion   string `json:"soap_version"` // 可选，SOAP 模式下由前端传入当前选中的协议版本 (soap11 / soap12)
	SOAPAction    string `json:"soap_action"`  // 可选，SOAP 模式下由前端传入当前覆盖的 SOAPAction
	TotalRequests int    `json:"total_requests"`
	Concurrency   int    `json:"concurrency"`
	DelayMS       int    `json:"delay_ms"`
	SaveHistory   bool   `json:"save_history"`
}

// BatchCallItem 记录批量执行中的单次请求结果明细
type BatchCallItem struct {
	Index        int    `json:"index"`
	RequestJSON  string `json:"request_json"`
	MetadataJSON string `json:"metadata_json"`
	ResponseJSON string `json:"response_json"`
	Status       string `json:"status"`
	Success      bool   `json:"success"`
	ErrorMessage string `json:"error_message"`
	ElapsedMS    int64  `json:"elapsed_ms"`
	StartedAt    string `json:"started_at"`
}

// BatchCallResult 汇总整批并发调用的统计指标与明细列表
type BatchCallResult struct {
	TotalRequests  int             `json:"total_requests"`
	CompletedCount int             `json:"completed_count"`
	SuccessCount   int             `json:"success_count"`
	FailureCount   int             `json:"failure_count"`
	Cancelled      bool            `json:"cancelled"`
	TotalElapsedMS int64           `json:"total_elapsed_ms"`
	QPS            float64         `json:"qps"`
	MinMS          int64           `json:"min_ms"`
	MaxMS          int64           `json:"max_ms"`
	AvgMS          float64         `json:"avg_ms"`
	P50MS          int64           `json:"p50_ms"`
	P95MS          int64           `json:"p95_ms"`
	P99MS          int64           `json:"p99_ms"`
	StatusCounts   map[string]int  `json:"status_counts"`
	Items          []BatchCallItem `json:"items"`
}

// BatchProgressEvent 用于向前端实时推送批量请求执行进度
type BatchProgressEvent struct {
	CompletedCount int   `json:"completed_count"`
	TotalRequests  int   `json:"total_requests"`
	SuccessCount   int   `json:"success_count"`
	FailureCount   int   `json:"failure_count"`
	ElapsedMS      int64 `json:"elapsed_ms"`
}

// BatchInvoke 执行并发批量调用（支持 gRPC 与 RESTful），返回汇总统计与单次明细
func (a *App) BatchInvoke(req BatchInvokeRequest) (*BatchCallResult, error) {
	if a.sqlDB == nil {
		return nil, fmt.Errorf("database not initialized")
	}

	// 1. 校验并发与数量边界，防止误操作造成资源耗尽
	if req.TotalRequests < 1 || req.TotalRequests > 1000 {
		return nil, fmt.Errorf("total_requests must be between 1 and 1000")
	}
	if req.Concurrency < 1 || req.Concurrency > 200 {
		return nil, fmt.Errorf("concurrency must be between 1 and 200")
	}
	if req.DelayMS < 0 || req.DelayMS > 60000 {
		return nil, fmt.Errorf("delay_ms must be between 0 and 60000")
	}

	effectiveConcurrency := req.Concurrency
	if effectiveConcurrency > req.TotalRequests {
		effectiveConcurrency = req.TotalRequests
	}

	// 2. 同一时刻仅允许运行一个批量任务，确保状态与取消控制清晰
	a.batchMu.Lock()
	if a.batchCancel != nil {
		a.batchMu.Unlock()
		fmt.Printf("[WARN] Rejected batch invoke because another batch request is already running\n")
		return nil, fmt.Errorf("a batch request is already running")
	}
	batchCtx, cancel := context.WithCancel(context.Background())
	a.batchCancel = cancel
	a.batchMu.Unlock()

	defer func() {
		cancel()
		a.batchMu.Lock()
		a.batchCancel = nil
		a.batchMu.Unlock()
	}()

	// 3. 预先读取接口、项目及环境配置，避免在并发工作协程内重复查库
	m, err := db.GetMethod(a.sqlDB, req.MethodID)
	if err != nil {
		return nil, fmt.Errorf("failed to load method %d: %w", req.MethodID, err)
	}
	proj, err := db.GetProject(a.sqlDB, m.ProjectID)
	if err != nil {
		return nil, fmt.Errorf("failed to load project %d: %w", m.ProjectID, err)
	}
	env, err := db.GetEnvironment(a.sqlDB, req.EnvironmentID)
	if err != nil {
		return nil, fmt.Errorf("failed to load environment %d: %w", req.EnvironmentID, err)
	}

	var envVars map[string]string
	if env.MetadataJSON != "" && env.MetadataJSON != "{}" {
		if err := json.Unmarshal([]byte(env.MetadataJSON), &envVars); err != nil {
			fmt.Printf("[WARN] Failed to parse environment metadata JSON for env=%d: %v\n", env.ID, err)
		}
	}

	port := env.Port
	basePath := ""
	cfg, err := db.GetProjectEnvConfig(a.sqlDB, proj.ID, env.ID)
	if err == nil && cfg != nil {
		if cfg.Port > 0 {
			port = cfg.Port
		}
		basePath = cfg.BasePath
	}

	isRestful := proj.ProjectType == "restful"
	isSOAP := proj.ProjectType == "soap"
	fmt.Printf("[INFO] Starting batch invoke: project=%s method=%s protocol=%s total=%d concurrency=%d delay_ms=%d save_history=%v\n",
		proj.Name, m.MethodName, proj.ProjectType, req.TotalRequests, effectiveConcurrency, req.DelayMS, req.SaveHistory)

	// 4. 初始化协议连接或连接池
	var grpcConn *googlegrpc.ClientConn
	var grpcMethodDesc *desc.MethodDescriptor
	var httpClient *http.Client
	var httpTransport *http.Transport
	var httpMethod string
	var effectiveReqType string
	var effectiveSOAPVersion string
	var defaultSOAPAction string

	if !isRestful && !isSOAP {
		versionID, files, loadErr := a.loadProjectVersionProtoFiles(proj)
		if loadErr != nil {
			fmt.Printf("[ERROR] Failed to load proto files from database for batch invoke: %v\n", loadErr)
			return nil, fmt.Errorf("failed to load proto files from database: %w", loadErr)
		}
		grpcMethodDesc, err = proto.GetMethodDescriptorFromFiles(versionID, files, m.PackageName, m.ServiceName, m.MethodName)
		if err != nil {
			fmt.Printf("[ERROR] Failed to resolve gRPC method descriptor for batch invoke: %v\n", err)
			return nil, fmt.Errorf("failed to get method descriptor: %w", err)
		}
		if grpcMethodDesc.IsClientStreaming() || grpcMethodDesc.IsServerStreaming() {
			return nil, fmt.Errorf("streaming methods are not supported in batch invoke")
		}

		grpcConn, err = grpc.DialGRPC(batchCtx, env.Host, port, env.TLSEnabled)
		if err != nil {
			// 若连不上目标服务，按约定的批量结构返回全量 UNAVAILABLE 明细
			if errors.Is(batchCtx.Err(), context.Canceled) {
				return &BatchCallResult{
					TotalRequests: req.TotalRequests,
					Cancelled:     true,
					StatusCounts:  map[string]int{},
					Items:         []BatchCallItem{},
				}, nil
			}
			fmt.Printf("[WARN] Failed to connect to gRPC server %s:%d during batch invoke: %v\n", env.Host, port, err)
			return buildUnavailableBatchResult(req, envVars, err.Error()), nil
		}
		defer grpcConn.Close()
	} else if isSOAP {
		httpClient, httpTransport = soap.NewHTTPClient(effectiveConcurrency)
		defer httpTransport.CloseIdleConnections()

		effectiveSOAPVersion = m.RequestType
		if strings.TrimSpace(req.SOAPVersion) != "" {
			effectiveSOAPVersion = req.SOAPVersion
		}
		effectiveSOAPVersion = soap.NormalizeSOAPVersion(effectiveSOAPVersion)

		meta := soap.UnmarshalMethodMeta(m.ResponseType)
		defaultSOAPAction = meta.SOAPAction
		if strings.TrimSpace(req.SOAPAction) != "" {
			defaultSOAPAction = req.SOAPAction
		}
	} else {
		httpClient, httpTransport = restful.NewHTTPClient(effectiveConcurrency)
		defer httpTransport.CloseIdleConnections()

		parts := strings.SplitN(m.MethodName, " - ", 2)
		httpMethod = "GET"
		if len(parts) > 0 && strings.TrimSpace(parts[0]) != "" {
			httpMethod = strings.ToUpper(strings.TrimSpace(parts[0]))
		}
		effectiveReqType = strings.TrimSpace(req.RequestType)
		if effectiveReqType == "" {
			effectiveReqType = m.RequestType
		}
	}

	// 5. 构建任务队列并启动 Worker Pool 并发执行
	batchStart := time.Now()
	jobs := make(chan int, req.TotalRequests)
	for i := 1; i <= req.TotalRequests; i++ {
		jobs <- i
	}
	close(jobs)

	var (
		itemsMu        sync.Mutex
		items          = make([]BatchCallItem, 0, req.TotalRequests)
		completedCount atomic.Int64
		successCount   atomic.Int64
		failureCount   atomic.Int64
		emitMu         sync.Mutex
		lastEmitTime   time.Time
		wg             sync.WaitGroup
	)

	// 发送初始进度事件，便于前端立即进入进度条展示
	a.emitBatchProgress(BatchProgressEvent{
		CompletedCount: 0,
		TotalRequests:  req.TotalRequests,
		SuccessCount:   0,
		FailureCount:   0,
		ElapsedMS:      0,
	})

	for w := 0; w < effectiveConcurrency; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			firstJob := true

			for idx := range jobs {
				if batchCtx.Err() != nil {
					return
				}

				// 除每个 worker 的首个请求外，按配置的间隔节流
				if req.DelayMS > 0 && !firstJob {
					timer := time.NewTimer(time.Duration(req.DelayMS) * time.Millisecond)
					select {
					case <-batchCtx.Done():
						timer.Stop()
						return
					case <-timer.C:
					}
				}
				firstJob = false

				if batchCtx.Err() != nil {
					return
				}

				renderedReq := renderTemplateWithSeq(req.RequestJSON, envVars, idx)
				effectiveMeta := mergeEnvAndRequestMetadata(envVars, req.MetadataJSON, idx)
				startedAt := time.Now().Format("15:04:05.000")

				var item BatchCallItem
				if !isRestful && !isSOAP {
					res, callErr := grpc.InvokeGRPCWithConn(batchCtx, grpcConn, grpcMethodDesc, effectiveMeta, renderedReq, env.TimeoutSec)
					if batchCtx.Err() != nil {
						return
					}
					if callErr != nil {
						item = BatchCallItem{
							Index:        idx,
							RequestJSON:  renderedReq,
							MetadataJSON: effectiveMeta,
							Status:       "ERROR",
							Success:      false,
							ErrorMessage: callErr.Error(),
							StartedAt:    startedAt,
						}
					} else {
						item = BatchCallItem{
							Index:        idx,
							RequestJSON:  renderedReq,
							MetadataJSON: effectiveMeta,
							ResponseJSON: res.ResponseJSON,
							Status:       res.Status,
							Success:      res.Status == "OK",
							ErrorMessage: res.ErrorMessage,
							ElapsedMS:    res.Elapsed.Milliseconds(),
							StartedAt:    startedAt,
						}
					}
				} else if isSOAP {
					renderedPath := renderTemplateWithSeq(m.ServiceName, envVars, idx)
					if basePath != "" {
						renderedBasePath := renderTemplateWithSeq(basePath, envVars, idx)
						renderedPath = renderedBasePath + "/" + strings.TrimPrefix(renderedPath, "/")
						renderedPath = strings.ReplaceAll(renderedPath, "//", "/")
						if !strings.HasPrefix(renderedPath, "/") {
							renderedPath = "/" + renderedPath
						}
					}
					renderedAction := renderTemplateWithSeq(defaultSOAPAction, envVars, idx)

					res, callErr := soap.InvokeSOAPWithClient(
						batchCtx,
						httpClient,
						renderedPath,
						env.Host,
						port,
						env.TLSEnabled,
						effectiveSOAPVersion,
						renderedAction,
						effectiveMeta,
						renderedReq,
						env.TimeoutSec,
					)
					if batchCtx.Err() != nil {
						return
					}
					if callErr != nil {
						item = BatchCallItem{
							Index:        idx,
							RequestJSON:  renderedReq,
							MetadataJSON: effectiveMeta,
							Status:       "HTTP_ERROR",
							Success:      false,
							ErrorMessage: callErr.Error(),
							StartedAt:    startedAt,
						}
					} else {
						item = BatchCallItem{
							Index:        idx,
							RequestJSON:  renderedReq,
							MetadataJSON: effectiveMeta,
							ResponseJSON: res.ResponseXML,
							Status:       res.Status,
							Success:      strings.HasPrefix(res.Status, "2") && !res.IsFault,
							ErrorMessage: res.ErrorMessage,
							ElapsedMS:    res.Elapsed.Milliseconds(),
							StartedAt:    startedAt,
						}
					}
				} else {
					renderedPath := renderTemplateWithSeq(m.ServiceName, envVars, idx)
					if basePath != "" {
						renderedBasePath := renderTemplateWithSeq(basePath, envVars, idx)
						renderedPath = renderedBasePath + "/" + strings.TrimPrefix(renderedPath, "/")
						renderedPath = strings.ReplaceAll(renderedPath, "//", "/")
						if !strings.HasPrefix(renderedPath, "/") {
							renderedPath = "/" + renderedPath
						}
					}

					res, callErr := restful.InvokeRESTfulWithClient(
						batchCtx,
						httpClient,
						httpMethod,
						renderedPath,
						env.Host,
						port,
						env.TLSEnabled,
						effectiveMeta,
						renderedReq,
						effectiveReqType,
						env.TimeoutSec,
					)
					if batchCtx.Err() != nil {
						return
					}
					if callErr != nil {
						item = BatchCallItem{
							Index:        idx,
							RequestJSON:  renderedReq,
							MetadataJSON: effectiveMeta,
							Status:       "HTTP_ERROR",
							Success:      false,
							ErrorMessage: callErr.Error(),
							StartedAt:    startedAt,
						}
					} else {
						item = BatchCallItem{
							Index:        idx,
							RequestJSON:  renderedReq,
							MetadataJSON: effectiveMeta,
							ResponseJSON: res.ResponseJSON,
							Status:       res.Status,
							Success:      strings.HasPrefix(res.Status, "2"),
							ErrorMessage: res.ErrorMessage,
							ElapsedMS:    res.Elapsed.Milliseconds(),
							StartedAt:    startedAt,
						}
					}
				}

				itemsMu.Lock()
				items = append(items, item)
				itemsMu.Unlock()

				doneCnt := int(completedCount.Add(1))
				var okCnt, errCnt int
				if item.Success {
					okCnt = int(successCount.Add(1))
					errCnt = int(failureCount.Load())
				} else {
					okCnt = int(successCount.Load())
					errCnt = int(failureCount.Add(1))
				}

				// 节流推送进度事件（每 80ms 或最后一条时立即推送）
				emitMu.Lock()
				now := time.Now()
				if doneCnt == req.TotalRequests || now.Sub(lastEmitTime) >= 80*time.Millisecond {
					lastEmitTime = now
					a.emitBatchProgress(BatchProgressEvent{
						CompletedCount: doneCnt,
						TotalRequests:  req.TotalRequests,
						SuccessCount:   okCnt,
						FailureCount:   errCnt,
						ElapsedMS:      time.Since(batchStart).Milliseconds(),
					})
				}
				emitMu.Unlock()
			}
		}()
	}

	wg.Wait()

	totalElapsed := time.Since(batchStart)
	cancelled := errors.Is(batchCtx.Err(), context.Canceled)

	// 6. 按序号排序并聚合统计指标
	sort.Slice(items, func(i, j int) bool {
		return items[i].Index < items[j].Index
	})

	result := aggregateBatchResult(req.TotalRequests, items, totalElapsed, cancelled)

	// 补充推送一次最终完成进度
	a.emitBatchProgress(BatchProgressEvent{
		CompletedCount: result.CompletedCount,
		TotalRequests:  req.TotalRequests,
		SuccessCount:   result.SuccessCount,
		FailureCount:   result.FailureCount,
		ElapsedMS:      result.TotalElapsedMS,
	})

	// 7. 如用户勾选写入历史，则将整批结果合并为 1 条批量历史记录落库
	if req.SaveHistory && len(items) > 0 {
		batchResultBytes, err := json.Marshal(result)
		if err != nil {
			fmt.Printf("[ERROR] Failed to marshal batch result for history: %v\n", err)
			return nil, fmt.Errorf("failed to marshal batch result for history: %w", err)
		}

		overallStatus := "OK"
		if result.Cancelled {
			overallStatus = "CANCELLED"
		} else if result.SuccessCount == 0 {
			overallStatus = "FAILED"
		} else if result.FailureCount > 0 {
			overallStatus = "PARTIAL"
		}

		errSummary := ""
		if result.FailureCount > 0 {
			errSummary = fmt.Sprintf("%d/%d requests failed", result.FailureCount, result.CompletedCount)
		}

		batchSummary := fmt.Sprintf("%d/%d 成功 · QPS %.1f · Avg %.0fms",
			result.SuccessCount, result.CompletedCount, result.QPS, result.AvgMS)
		if result.Cancelled {
			batchSummary += " · 已中断"
		}

		batchHistory := &db.CallHistory{
			MethodID:      req.MethodID,
			EnvironmentID: req.EnvironmentID,
			RequestJSON:   req.RequestJSON,
			MetadataJSON:  req.MetadataJSON,
			ResponseJSON:  string(batchResultBytes),
			GRPCStatus:    overallStatus,
			ErrorMessage:  errSummary,
			ElapsedMS:     result.TotalElapsedMS,
			IsBatch:       true,
			BatchSummary:  batchSummary,
		}
		if _, err := db.InsertCallHistory(a.sqlDB, batchHistory); err != nil {
			fmt.Printf("[ERROR] Failed to persist merged batch call history: %v\n", err)
			return nil, fmt.Errorf("failed to persist batch call history: %w", err)
		}
		fmt.Printf("[INFO] Persisted merged batch call history: method_id=%d status=%s summary=%q\n",
			req.MethodID, overallStatus, batchSummary)
	}

	fmt.Printf("[INFO] Finished batch invoke: completed=%d/%d success=%d failure=%d cancelled=%v elapsed_ms=%d qps=%.2f\n",
		result.CompletedCount, result.TotalRequests, result.SuccessCount, result.FailureCount, result.Cancelled, result.TotalElapsedMS, result.QPS)

	return result, nil
}

// CancelBatchInvoke 中断当前正在执行的批量并发请求任务
func (a *App) CancelBatchInvoke() bool {
	a.batchMu.Lock()
	defer a.batchMu.Unlock()

	if a.batchCancel != nil {
		fmt.Printf("[WARN] Cancelling active batch invoke task\n")
		a.batchCancel()
		return true
	}
	return false
}

// emitBatchProgress 仅在 Wails 运行时就绪后向前端派发进度事件，避免单元测试时触发 runtime nil context panic
func (a *App) emitBatchProgress(ev BatchProgressEvent) {
	if a.wailsReady && a.ctx != nil {
		runtime.EventsEmit(a.ctx, "batch:progress", ev)
	}
}

func buildUnavailableBatchResult(req BatchInvokeRequest, envVars map[string]string, errMsg string) *BatchCallResult {
	items := make([]BatchCallItem, 0, req.TotalRequests)
	nowStr := time.Now().Format("15:04:05.000")
	for i := 1; i <= req.TotalRequests; i++ {
		items = append(items, BatchCallItem{
			Index:        i,
			RequestJSON:  renderTemplateWithSeq(req.RequestJSON, envVars, i),
			MetadataJSON: renderTemplateWithSeq(req.MetadataJSON, envVars, i),
			Status:       "UNAVAILABLE",
			Success:      false,
			ErrorMessage: errMsg,
			ElapsedMS:    0,
			StartedAt:    nowStr,
		})
	}
	return aggregateBatchResult(req.TotalRequests, items, 0, false)
}

func aggregateBatchResult(totalRequests int, items []BatchCallItem, totalElapsed time.Duration, cancelled bool) *BatchCallResult {
	completed := len(items)
	totalElapsedMS := totalElapsed.Milliseconds()

	statusCounts := make(map[string]int)
	latencies := make([]int64, 0, completed)

	var (
		successCount int
		failureCount int
		sumMS        int64
		minMS        int64
		maxMS        int64
	)

	for i, item := range items {
		if item.Success {
			successCount++
		} else {
			failureCount++
		}
		statusKey := item.Status
		if statusKey == "" {
			statusKey = "UNKNOWN"
		}
		statusCounts[statusKey]++

		latencies = append(latencies, item.ElapsedMS)
		sumMS += item.ElapsedMS
		if i == 0 || item.ElapsedMS < minMS {
			minMS = item.ElapsedMS
		}
		if i == 0 || item.ElapsedMS > maxMS {
			maxMS = item.ElapsedMS
		}
	}

	var avgMS float64
	var p50MS, p95MS, p99MS int64
	if completed > 0 {
		avgMS = math.Round((float64(sumMS)/float64(completed))*100) / 100
		sort.Slice(latencies, func(i, j int) bool { return latencies[i] < latencies[j] })
		p50MS = percentile(latencies, 0.50)
		p95MS = percentile(latencies, 0.95)
		p99MS = percentile(latencies, 0.99)
	}

	var qps float64
	if completed > 0 && totalElapsed.Seconds() > 0 {
		qps = math.Round((float64(completed)/totalElapsed.Seconds())*100) / 100
	}

	return &BatchCallResult{
		TotalRequests:  totalRequests,
		CompletedCount: completed,
		SuccessCount:   successCount,
		FailureCount:   failureCount,
		Cancelled:      cancelled,
		TotalElapsedMS: totalElapsedMS,
		QPS:            qps,
		MinMS:          minMS,
		MaxMS:          maxMS,
		AvgMS:          avgMS,
		P50MS:          p50MS,
		P95MS:          p95MS,
		P99MS:          p99MS,
		StatusCounts:   statusCounts,
		Items:          items,
	}
}

func percentile(sortedLatencies []int64, p float64) int64 {
	n := len(sortedLatencies)
	if n == 0 {
		return 0
	}
	idx := int(math.Ceil(p*float64(n))) - 1
	if idx < 0 {
		idx = 0
	}
	if idx >= n {
		idx = n - 1
	}
	return sortedLatencies[idx]
}
