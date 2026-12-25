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

	items := completionFromIndex(uri, doc.Content, position)

	// Legacy AST-backed completion only when AST exists (edit path keeps AST nil).
	if doc.AST != nil {
		provider := &LSPSymbolProvider{doc: doc, vm: globalLspVM}
		items = append(items, getCompletionItemsWithNodeSupport(doc, position, provider, globalLspVM)...)
	}

	result := defines.CompletionList{IsIncomplete: false, Items: dedupeCompletion(items)}
	logLSPResponse("textDocument/completion", result, nil)
	return result, nil
}

func completionFromIndex(uri, content string, position defines.Position) []defines.CompletionItem {
	line := ""
	lines := strings.Split(content, "\n")
	if int(position.Line) < len(lines) {
		line = lines[position.Line]
		if int(position.Character) <= len(line) {
			line = line[:position.Character]
		}
	}

	fs := fileSymbolsForURI(uri)
	ctx := analysis.CursorContextAt(content, int(position.Line), int(position.Character))

	items := make([]defines.CompletionItem, 0, 64)
	kindClass := defines.CompletionItemKindClass
	kindFunc := defines.CompletionItemKindFunction
	kindMethod := defines.CompletionItemKindMethod
	kindProp := defines.CompletionItemKindProperty
	kindVar := defines.CompletionItemKindVariable

	// use imports
	for _, u := range fs.Uses {
		label := u.Alias
		if label == "" {
			label = u.FQN
			if i := strings.LastIndex(label, "\\"); i >= 0 {
				label = label[i+1:]
			}
		}
		detail := u.FQN
		items = append(items, defines.CompletionItem{Label: label, Kind: &kindClass, Detail: &detail})
	}

	// Local variable hints
	for _, v := range fs.VarHints {
		label := "$" + v.Name
		detail := v.TypeFQN
		items = append(items, defines.CompletionItem{Label: label, Kind: &kindVar, Detail: &detail})
	}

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

	// :: static members
	if ctx.Access == "::" && ctx.StaticType != "" {
		typeFQN := qualifyTypeNameForCompletion(fs, ctx.StaticType)
		appendMembers(&items, typeFQN, kindMethod, kindProp)
		return items
	}

	// obj-> instance members
	if ctx.Access == "->" {
		typeFQN := ""
		if strings.EqualFold(strings.TrimSpace(ctx.Receiver), "$this") {
			typeFQN = fs.EnclosingClassFQN(int(position.Line))
		} else {
			typeFQN = receiverTypeForCompletion(fs, ctx.Receiver)
		}
		if typeFQN != "" {
			appendMembers(&items, typeFQN, kindMethod, kindProp)
			return items
		}
	}

	// after new |
	if strings.HasSuffix(strings.TrimSpace(line), "new ") || strings.HasSuffix(strings.TrimSpace(line), "new") {
		return items
	}

	return items
}

func qualifyTypeNameForCompletion(fs analysis.FileSymbols, name string) string {
	for _, u := range fs.Uses {
		alias := u.Alias
		if alias == "" {
			alias = u.FQN
			if i := strings.LastIndex(alias, "\\"); i >= 0 {
				alias = alias[i+1:]
			}
		}
		if strings.EqualFold(alias, name) {
			return u.FQN
		}
	}
	if !strings.Contains(name, "\\") && fs.Namespace != "" {
		return fs.Namespace + "\\" + strings.TrimPrefix(name, "\\")
	}
	return strings.TrimPrefix(name, "\\")
}

func receiverTypeForCompletion(fs analysis.FileSymbols, recv string) string {
	recv = strings.TrimSpace(recv)
	if strings.HasPrefix(recv, "$") {
		vname := strings.TrimPrefix(recv, "$")
		for _, v := range fs.VarHints {
			if v.Name == vname {
				return qualifyTypeNameForCompletion(fs, v.TypeFQN)
			}
		}
	}
	return qualifyTypeNameForCompletion(fs, recv)
}

func appendMembers(items *[]defines.CompletionItem, typeFQN string, kindMethod, kindProp defines.CompletionItemKind) {
	for _, m := range analysisSession.Index.MethodsOf(typeFQN) {
		detail := m.FQN
		*items = append(*items, defines.CompletionItem{Label: m.Name, Kind: &kindMethod, Detail: &detail})
	}
	for _, p := range analysisSession.Index.PropertiesOf(typeFQN) {
		detail := p.FQN
		*items = append(*items, defines.CompletionItem{Label: p.Name, Kind: &kindProp, Detail: &detail})
	}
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
