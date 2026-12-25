package main

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/php-any/origami/tools/lsp/defines"
	"github.com/sirupsen/logrus"
	"github.com/sourcegraph/jsonrpc2"
)

// 处理初始化请求
func handleInitialize(ctx context.Context, req *jsonrpc2.Request) (interface{}, error) {
	logLSPCommunication("initialize", true, req.Params)

	var params defines.InitializeParams
	if err := json.Unmarshal(*req.Params, &params); err != nil {
		return nil, fmt.Errorf("failed to unmarshal initialize params: %v", err)
	}

	saveIncText := true
	trueVal := true
	capabilities := defines.ServerCapabilities{
		TextDocumentSync: &defines.TextDocumentSyncOptions{
			OpenClose: &[]bool{true}[0],
			Change:    &[]int{1}[0], // Full sync
			Save:      &defines.SaveOptions{IncludeText: &saveIncText},
		},
		CompletionProvider: &defines.CompletionOptions{
			TriggerCharacters: []string{".", "$", ":", "\\", "(", ">"},
		},
		HoverProvider:            trueVal,
		DefinitionProvider:       trueVal,
		ReferencesProvider:       &trueVal,
		SignatureHelpProvider:    &defines.SignatureHelpOptions{TriggerCharacters: []string{"(", ","}},
		RenameProvider:           &defines.RenameOptions{PrepareProvider: &trueVal},
		DocumentSymbolProvider:   trueVal,
		WorkspaceSymbolProvider:  &trueVal,
		DocumentHighlightProvider: &trueVal,
		FoldingRangeProvider:     trueVal,
	}

	version := lsVersion
	result := defines.InitializeResult{
		Capabilities: capabilities,
		ServerInfo: &defines.ServerInfo{
			Name:    lsName,
			Version: &version,
		},
	}

	logLSPResponse("initialize", result, nil)

	// Async lexer-only workspace index — never full exec-parser walk.
	go func() {
		defer func() {
			if r := recover(); r != nil {
				logrus.Errorf("workspace analysis index panic: %v", r)
			}
		}()
		root := getWorkspaceRoot(params)
		if root == "" {
			logrus.Warn("workspace root empty; skip analysis index")
			return
		}
		logrus.Infof("analysis index start: %s", root)
		indexWorkspaceRoots([]string{root})
	}()

	return result, nil
}

// 处理初始化完成通知
func handleInitialized(ctx context.Context, req *jsonrpc2.Request) (interface{}, error) {
	logLSPCommunication("initialized", false, req.Params)

	logrus.Info("Origami LSP 服务器初始化成功")

	return nil, nil
}

// 处理关闭请求
func handleShutdown(ctx context.Context, req *jsonrpc2.Request) (interface{}, error) {
	logLSPCommunication("shutdown", true, req.Params)

	logrus.Info("正在关闭 Origami LSP 服务器...")

	return nil, nil
}

// 处理设置跟踪请求
func handleSetTrace(ctx context.Context, req *jsonrpc2.Request) (interface{}, error) {
	logLSPCommunication("$/setTrace", false, req.Params)

	var params defines.SetTraceParams
	if err := json.Unmarshal(*req.Params, &params); err != nil {
		return nil, fmt.Errorf("failed to unmarshal setTrace params: %v", err)
	}

	// 设置跟踪级别
	logrus.Infof("设置跟踪值：%s", params.Value)

	return nil, nil
}

// getWorkspaceRoot 从 LSP 参数获取工作区根目录
func getWorkspaceRoot(params defines.InitializeParams) string {
	// 添加 panic 恢复机制
	defer func() {
		if r := recover(); r != nil {
			logrus.Errorf("getWorkspaceRoot 发生 panic：%v", r)
		}
	}()

	// 优先使用 RootURI（更现代的 LSP 客户端）
	if params.RootURI != nil && *params.RootURI != "" {
		uri := *params.RootURI
		// 将 URI 转换为文件路径
		if strings.HasPrefix(uri, "file://") {
			filePath := strings.TrimPrefix(uri, "file://")
			// 在 Windows 上，file:///C:/path 需要特殊处理
			if strings.HasPrefix(filePath, "/") && len(filePath) > 3 && filePath[2] == ':' {
				filePath = filePath[1:] // 移除开头的 /
			}
			return filePath
		}
	}

	// 备选使用 RootPath
	if params.RootPath != nil && *params.RootPath != "" {
		root := *params.RootPath
		// 如果是 .code-workspace 文件，使用其所在目录作为工作区根目录
		if strings.HasSuffix(strings.ToLower(root), ".code-workspace") {
			return filepath.Dir(root)
		}
		return root
	}

	// 如果都没有，尝试使用工作区文件夹
	if len(params.WorkspaceFolders) > 0 {
		uri := params.WorkspaceFolders[0].URI
		if strings.HasPrefix(uri, "file://") {
			filePath := strings.TrimPrefix(uri, "file://")
			if strings.HasPrefix(filePath, "/") && len(filePath) > 3 && filePath[2] == ':' {
				filePath = filePath[1:]
			}
			// 如果是 .code-workspace 文件，使用其所在目录作为工作区根目录
			if strings.HasSuffix(strings.ToLower(filePath), ".code-workspace") {
				return filepath.Dir(filePath)
			}
			return filePath
		}
	}

	logrus.Error("LSP 参数中未找到有效的工作区根目录")
	return ""
}
