package main

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/php-any/origami/tools/lsp/analysis"
	"github.com/php-any/origami/tools/lsp/defines"
	"github.com/sirupsen/logrus"
	"github.com/sourcegraph/jsonrpc2"
)

// handleTextDocumentDidOpen indexes via lexer declaration scan only.
// It does NOT run the execution parser on the request path.
func handleTextDocumentDidOpen(ctx context.Context, conn *jsonrpc2.Conn, req *jsonrpc2.Request) (interface{}, error) {
	logLSPCommunication("textDocument/didOpen", false, req.Params)

	var params defines.DidOpenTextDocumentParams
	if err := json.Unmarshal(*req.Params, &params); err != nil {
		return nil, fmt.Errorf("failed to unmarshal didOpen params: %v", err)
	}

	uri := params.TextDocument.URI
	content := params.TextDocument.Text
	version := int32(params.TextDocument.Version)
	path := uriToPath(uri)

	logrus.Infof("文档已打开（analysis scan）：%s", uri)

	fs := analysisSession.Open(uri, path, content, version)
	documents[uri] = &DocumentInfo{
		Content: content,
		Version: version,
		AST:     nil, // intentionally unused on edit path
		Parser:  nil,
	}

	publishAnalysisDiagnostics(conn, uri, content, fs)
	return nil, nil
}

func handleTextDocumentDidChange(ctx context.Context, conn *jsonrpc2.Conn, req *jsonrpc2.Request) (interface{}, error) {
	logLSPCommunication("textDocument/didChange", false, req.Params)

	var params defines.DidChangeTextDocumentParams
	if err := json.Unmarshal(*req.Params, &params); err != nil {
		return nil, fmt.Errorf("failed to unmarshal didChange params: %v", err)
	}

	uri := params.TextDocument.URI
	version := int32(params.TextDocument.Version)
	path := uriToPath(uri)

	var content string
	for _, change := range params.ContentChanges {
		content = change.Text
	}

	if doc, ok := documents[uri]; ok {
		doc.Content = content
		doc.Version = version
		doc.AST = nil
	} else {
		documents[uri] = &DocumentInfo{Content: content, Version: version}
	}

	analysisSession.Change(uri, path, content, version)

	logrus.Infof("文档已变更（debounced analysis scan）：%s v%d", uri, version)
	return nil, nil
}

func contentForURI(uri string) string {
	if d, ok := analysisSession.Get(uri); ok {
		return d.Content
	}
	if doc, ok := documents[uri]; ok {
		return doc.Content
	}
	return ""
}

func handleTextDocumentDidClose(ctx context.Context, conn *jsonrpc2.Conn, req *jsonrpc2.Request) (interface{}, error) {
	logLSPCommunication("textDocument/didClose", false, req.Params)

	var params defines.DidCloseTextDocumentParams
	if err := json.Unmarshal(*req.Params, &params); err != nil {
		return nil, fmt.Errorf("failed to unmarshal didClose params: %v", err)
	}

	uri := params.TextDocument.URI
	logrus.Infof("文档已关闭：%s", uri)
	analysisSession.Close(uri)
	if doc, ok := documents[uri]; ok {
		doc.Content = ""
		doc.AST = nil
	}
	// Clear diagnostics
	conn.Notify(context.Background(), "textDocument/publishDiagnostics", defines.PublishDiagnosticsParams{
		URI:         uri,
		Diagnostics: []defines.Diagnostic{},
	})
	return nil, nil
}

func publishAnalysisDiagnostics(conn *jsonrpc2.Conn, uri, content string, fs analysis.FileSymbols) {
	if conn == nil {
		return
	}
	if !strings.HasSuffix(uri, ".zy") && !strings.HasSuffix(uri, ".php") &&
		!strings.HasSuffix(uriToPath(uri), ".zy") && !strings.HasSuffix(uriToPath(uri), ".php") {
		return
	}

	diags := []defines.Diagnostic{}
	// Incomplete buffers are expected; only warn when scan budget yielded nothing
	// on non-empty content (timeout / hard failure signal).
	if strings.TrimSpace(content) != "" && len(fs.Decls) == 0 && !looksLikeEmptyOrMarkup(content) {
		sev := defines.DiagnosticSeverityInfo
		src := "origami-lsp"
		diags = append(diags, defines.Diagnostic{
			Range: defines.Range{
				Start: defines.Position{Line: 0, Character: 0},
				End:   defines.Position{Line: 0, Character: 1},
			},
			Severity: &sev,
			Source:   &src,
			Message:  "analysis: no declarations scanned (buffer may be incomplete or timed out)",
		})
	}

	_ = conn.Notify(context.Background(), "textDocument/publishDiagnostics", defines.PublishDiagnosticsParams{
		URI:         uri,
		Diagnostics: diags,
	})
}

func looksLikeEmptyOrMarkup(content string) bool {
	trim := strings.TrimSpace(content)
	if trim == "" || trim == "<?php" || trim == "<?" {
		return true
	}
	return false
}
