package grpc

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"time"

	"grpc-workbench/internal/proto"

	"github.com/golang/protobuf/jsonpb"
	"github.com/jhump/protoreflect/desc"
	"github.com/jhump/protoreflect/dynamic"
	"github.com/jhump/protoreflect/dynamic/grpcdynamic"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
)

type CallResult struct {
	ResponseJSON string        `json:"response_json"`
	Status       string        `json:"status"`
	ErrorMessage string        `json:"error_message"`
	Elapsed      time.Duration `json:"elapsed"`
}

// DialGRPC 建立可复用的 gRPC 客户端连接（支持 TLS 与明文模式，默认 5 秒连接超时）
func DialGRPC(ctx context.Context, host string, port int, tlsEnabled bool) (*grpc.ClientConn, error) {
	var dialOpt grpc.DialOption
	if tlsEnabled {
		dialOpt = grpc.WithTransportCredentials(credentials.NewTLS(&tls.Config{
			InsecureSkipVerify: true, // typical for developer testing
		}))
	} else {
		dialOpt = grpc.WithTransportCredentials(insecure.NewCredentials())
	}

	target := fmt.Sprintf("%s:%d", host, port)
	if ctx == nil {
		ctx = context.Background()
	}

	dialCtx, dialCancel := context.WithTimeout(ctx, 5*time.Second)
	defer dialCancel()

	conn, err := grpc.DialContext(dialCtx, target, dialOpt, grpc.WithBlock())
	if err != nil {
		return nil, fmt.Errorf("failed to connect to server %s: %w", target, err)
	}
	return conn, nil
}

// InvokeGRPCWithConn 在已建立的连接与方法描述上执行单次 Unary gRPC 调用，支持父上下文取消
func InvokeGRPCWithConn(
	ctx context.Context,
	conn *grpc.ClientConn,
	md *desc.MethodDescriptor,
	metadataJSON string,
	requestJSON string,
	timeoutSec int,
) (*CallResult, error) {
	if md == nil {
		return nil, fmt.Errorf("method descriptor is nil")
	}
	if md.IsClientStreaming() || md.IsServerStreaming() {
		return nil, fmt.Errorf("streaming methods are not supported in this version")
	}
	if conn == nil {
		return nil, fmt.Errorf("grpc client connection is nil")
	}
	if ctx == nil {
		ctx = context.Background()
	}

	// 构造动态 Protobuf 请求消息
	reqMsg := dynamic.NewMessage(md.GetInputType())
	if err := reqMsg.UnmarshalJSON([]byte(requestJSON)); err != nil {
		return &CallResult{
			Status:       "INVALID_ARGUMENT",
			ErrorMessage: fmt.Sprintf("failed to parse request JSON to protobuf: %v", err),
		}, nil
	}

	// 注入请求 Metadata
	callBaseCtx := ctx
	if metadataJSON != "" && metadataJSON != "{}" {
		var metaMap map[string]string
		if err := json.Unmarshal([]byte(metadataJSON), &metaMap); err == nil && len(metaMap) > 0 {
			mdPairs := make([]string, 0, len(metaMap)*2)
			for k, v := range metaMap {
				mdPairs = append(mdPairs, k, v)
			}
			callBaseCtx = metadata.NewOutgoingContext(callBaseCtx, metadata.Pairs(mdPairs...))
		}
	}

	// 执行 RPC 调用并记录耗时
	stub := grpcdynamic.NewStub(conn)
	startTime := time.Now()

	var callCtx context.Context
	var callCancel context.CancelFunc
	if timeoutSec > 0 {
		callCtx, callCancel = context.WithTimeout(callBaseCtx, time.Duration(timeoutSec)*time.Second)
	} else {
		callCtx, callCancel = context.WithCancel(callBaseCtx)
	}
	defer callCancel()

	resMsg, err := stub.InvokeRpc(callCtx, md, reqMsg)
	elapsed := time.Since(startTime)

	result := &CallResult{
		Elapsed: elapsed,
	}

	if err != nil {
		st, ok := status.FromError(err)
		if ok {
			result.Status = st.Code().String()
			result.ErrorMessage = st.Message()
		} else {
			result.Status = "UNKNOWN"
			result.ErrorMessage = err.Error()
		}
		return result, nil
	}

	// 将响应 Protobuf 消息序列化为格式化 JSON
	marshaler := &jsonpb.Marshaler{
		EmitDefaults: true,
		Indent:       "  ",
	}
	var buf bytes.Buffer
	err = marshaler.Marshal(&buf, resMsg)
	resJSONBytes := buf.Bytes()
	if err != nil {
		return &CallResult{
			Status:       "INTERNAL",
			ErrorMessage: fmt.Sprintf("failed to serialize response message to JSON: %v", err),
			Elapsed:      elapsed,
		}, nil
	}

	result.Status = "OK"
	result.ResponseJSON = string(resJSONBytes)
	return result, nil
}

// InvokeGRPCWithDescriptor 基于已解析的方法描述执行动态 Unary gRPC 调用
func InvokeGRPCWithDescriptor(
	md *desc.MethodDescriptor,
	host string,
	port int,
	tlsEnabled bool,
	metadataJSON string,
	requestJSON string,
	timeoutSec int,
) (*CallResult, error) {
	if md == nil {
		return nil, fmt.Errorf("method descriptor is nil")
	}
	if md.IsClientStreaming() || md.IsServerStreaming() {
		return nil, fmt.Errorf("streaming methods are not supported in this version")
	}

	// 在连接之前预先校验请求体 JSON，避免无效请求触发建连
	reqMsg := dynamic.NewMessage(md.GetInputType())
	if err := reqMsg.UnmarshalJSON([]byte(requestJSON)); err != nil {
		return &CallResult{
			Status:       "INVALID_ARGUMENT",
			ErrorMessage: fmt.Sprintf("failed to parse request JSON to protobuf: %v", err),
		}, nil
	}

	conn, err := DialGRPC(context.Background(), host, port, tlsEnabled)
	if err != nil {
		return &CallResult{
			Status:       "UNAVAILABLE",
			ErrorMessage: err.Error(),
		}, nil
	}
	defer conn.Close()

	return InvokeGRPCWithConn(context.Background(), conn, md, metadataJSON, requestJSON, timeoutSec)
}

// InvokeGRPC executes a dynamic unary gRPC call
func InvokeGRPC(
	projectDir string,
	packageName string,
	serviceName string,
	methodName string,
	host string,
	port int,
	tlsEnabled bool,
	metadataJSON string,
	requestJSON string,
	timeoutSec int,
) (*CallResult, error) {
	// Parse method descriptor first to fail fast on invalid proto
	md, err := proto.GetMethodDescriptor(projectDir, packageName, serviceName, methodName)
	if err != nil {
		return nil, fmt.Errorf("failed to get method descriptor: %w", err)
	}

	return InvokeGRPCWithDescriptor(md, host, port, tlsEnabled, metadataJSON, requestJSON, timeoutSec)
}
