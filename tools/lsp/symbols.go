package main

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/php-any/origami/tools/lsp/analysis"
	"github.com/php-any/origami/tools/lsp/defines"
	"github.com/sirupsen/logrus"
	"github.com/sourcegraph/jsonrpc2"
)

func handleTextDocumentDocumentSymbol(ctx context.Context, req *jsonrpc2.Request) (interface{}, error) {
	logLSPCommunication("textDocument/documentSymbol", true, req.Params)

	var params defines.DocumentSymbolParams
	if err := json.Unmarshal(*req.Params, &params); err != nil {
		return nil, fmt.Errorf("failed to unmarshal documentSymbol params: %v", err)
	}

	uri := params.TextDocument.URI
	path := uriToPath(uri)
	decls := analysisSession.Index.FileDecls(path)
	if len(decls) == 0 {
		// Fallback: scan current overlay without waiting for debounce.
		if doc, ok := analysisSession.Get(uri); ok {
			fs := analysis.ScanSource(path, doc.Content)
			decls = fs.Decls
		}
	}

	symbols := make([]defines.DocumentSymbol, 0, len(decls))
	for _, d := range decls {
		if d.Kind == analysis.KindNamespace {
			continue
		}
		detail := d.Kind.String()
		name := d.Name
		if d.Kind == analysis.KindMethod {
			name = d.Name
			detail = d.Detail
		}
		symbols = append(symbols, defines.DocumentSymbol{
			Name:   name,
			Detail: &detail,
			Kind:   symbolKindFromDecl(d),
			Range: defines.Range{
				Start: defines.Position{Line: uint32(d.Line), Character: uint32(d.Character)},
				End:   defines.Position{Line: uint32(d.EndLine), Character: uint32(d.EndChar)},
			},
			SelectionRange: defines.Range{
				Start: defines.Position{Line: uint32(d.Line), Character: uint32(d.Character)},
				End:   defines.Position{Line: uint32(d.EndLine), Character: uint32(d.EndChar)},
			},
		})
	}

	logrus.Infof("documentSymbol: %s -> %d symbols (analysis index)", uri, len(symbols))
	return symbols, nil
}
