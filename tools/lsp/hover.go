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

func handleTextDocumentHover(ctx context.Context, req *jsonrpc2.Request) (interface{}, error) {
	logLSPCommunication("textDocument/hover", true, req.Params)

	var params defines.HoverParams
	if err := json.Unmarshal(*req.Params, &params); err != nil {
		return nil, fmt.Errorf("failed to unmarshal hover params: %v", err)
	}

	uri := params.TextDocument.URI
	position := params.Position

	content := contentForURI(uri)
	fs := fileSymbolsForURI(uri)
	line := int(position.Line)
	char := int(position.Character)
	decls := analysis.ResolveDeclsAt(analysisSession.Index, fs, line, char, content)

	var markdown string
	if len(decls) > 0 {
		markdown = declHoverMarkdown(decls[0])
	} else {
		word := getWordAtPosition(content, position)
		if word == "" {
			return nil, nil
		}
		markdown = hoverFromIndex(word)
	}
	if markdown == "" {
		logrus.Debugf("hover: no index hit at %d:%d", line, char)
		return nil, nil
	}

	result := &defines.Hover{
		Contents: defines.MarkupContent{
			Kind:  defines.MarkupKindMarkdown,
			Value: markdown,
		},
	}
	logLSPResponse("textDocument/hover", result, nil)
	return result, nil
}

func hoverFromIndex(word string) string {
	word = strings.TrimPrefix(word, "$")
	if word == "" {
		return ""
	}

	if decls := analysisSession.Index.LookupFQN(word); len(decls) > 0 {
		return declHoverMarkdown(decls[0])
	}
	if decls := analysisSession.Index.LookupName(word); len(decls) > 0 {
		// Prefer types/functions over namespace noise
		for _, d := range decls {
			if d.Kind.String() != "namespace" {
				return declHoverMarkdown(d)
			}
		}
		return declHoverMarkdown(decls[0])
	}
	return ""
}
