package main

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/php-any/origami/tools/lsp/defines"
	"github.com/sirupsen/logrus"
	"github.com/sourcegraph/jsonrpc2"
)

func handleTextDocumentCompletion(ctx context.Context, req *jsonrpc2.Request) (interface{}, error) {
	logLSPCommunication("textDocument/completion", true, req.Params)

	var params defines.CompletionParams
	if err := json.Unmarshal(*req.Params, &params); err != nil {
		return nil, fmt.Errorf("failed to unmarshal completion params: %v", err)
	}

	uri := params.TextDocument.URI
	position := params.Position

	logrus.Infof("请求代码补全：%s 位置 %d:%d", uri, position.Line, position.Character)

	doc, exists := documents[uri]
	if !exists {
		if d, ok := analysisSession.Get(uri); ok {
			doc = &DocumentInfo{Content: d.Content, Version: d.Version}
			exists = true
		}
	}
	if !exists {
		return defines.CompletionList{IsIncomplete: false, Items: []defines.CompletionItem{}}, nil
	}

	items := completionFromIndex(doc.Content, position)

	// Legacy AST-backed completion only when AST exists (edit path keeps AST nil).
	if doc.AST != nil {
		provider := &LSPSymbolProvider{doc: doc, vm: globalLspVM}
		items = append(items, getCompletionItemsWithNodeSupport(doc, position, provider, globalLspVM)...)
	}

	result := defines.CompletionList{IsIncomplete: false, Items: dedupeCompletion(items)}
	logLSPResponse("textDocument/completion", result, nil)
	return result, nil
}

func completionFromIndex(content string, position defines.Position) []defines.CompletionItem {
	line := ""
	lines := strings.Split(content, "\n")
	if int(position.Line) < len(lines) {
		line = lines[position.Line]
		if int(position.Character) <= len(line) {
			line = line[:position.Character]
		}
	}

	items := make([]defines.CompletionItem, 0, 64)
	kindClass := defines.CompletionItemKindClass
	kindFunc := defines.CompletionItemKindFunction
	kindMethod := defines.CompletionItemKindMethod

	// new / bare type names
	for _, fqn := range analysisSession.Index.AllTypeNames() {
		short := fqn
		if i := strings.LastIndex(fqn, "\\"); i >= 0 {
			short = fqn[i+1:]
		}
		detail := fqn
		items = append(items, defines.CompletionItem{
			Label:  short,
			Kind:   &kindClass,
			Detail: &detail,
		})
	}
	for _, fqn := range analysisSession.Index.AllFunctionNames() {
		short := fqn
		if i := strings.LastIndex(fqn, "\\"); i >= 0 {
			short = fqn[i+1:]
		}
		detail := fqn
		items = append(items, defines.CompletionItem{
			Label:  short,
			Kind:   &kindFunc,
			Detail: &detail,
		})
	}

	// obj->  : offer methods of types when we can guess a class name before ->
	if idx := strings.LastIndex(line, "->"); idx >= 0 {
		recv := strings.TrimSpace(line[:idx])
		recv = strings.TrimPrefix(recv, "$")
		// Heuristic: $this or ClassName:: or variable name unknown — offer all methods is too noisy.
		// If receiver looks like a class static call leftover, skip.
		if recv != "" && !strings.Contains(recv, "(") {
			for _, fqn := range analysisSession.Index.AllTypeNames() {
				for _, m := range analysisSession.Index.MethodsOf(fqn) {
					detail := m.FQN
					items = append(items, defines.CompletionItem{
						Label:  m.Name,
						Kind:   &kindMethod,
						Detail: &detail,
					})
				}
			}
		}
	}

	return items
}

func dedupeCompletion(items []defines.CompletionItem) []defines.CompletionItem {
	seen := make(map[string]struct{}, len(items))
	out := make([]defines.CompletionItem, 0, len(items))
	for _, it := range items {
		key := it.Label
		if it.Detail != nil {
			key += "|" + *it.Detail
		}
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		out = append(out, it)
	}
	return out
}
