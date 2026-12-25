package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"

	"github.com/php-any/origami/tools/lsp/analysis"
	"github.com/php-any/origami/tools/lsp/defines"
	"github.com/sirupsen/logrus"
	"github.com/sourcegraph/jsonrpc2"
)

func fileSymbolsForURI(uri string) analysis.FileSymbols {
	path := uriToPath(uri)
	if fs, ok := analysisSession.Index.FileSymbols(path); ok {
		return fs
	}
	return analysis.ScanSource(path, contentForURI(uri))
}

func resolveSearchNameAt(uri string, content string, line, char int) (string, *analysis.Decl) {
	fs := fileSymbolsForURI(uri)
	decls := analysis.ResolveDeclsAt(analysisSession.Index, fs, line, char, content)
	if len(decls) == 0 {
		ctxx := analysis.CursorContextAt(content, line, char)
		decls = analysis.ResolveDecls(analysisSession.Index, fs, ctxx)
		if len(decls) == 0 {
			name := ctxx.Word
			if ctxx.Member != "" {
				name = ctxx.Member
			}
			name = strings.TrimPrefix(name, "$")
			if name != "" {
				decls = analysisSession.Index.LookupName(name)
			}
		}
	}
	if len(decls) == 0 {
		return "", nil
	}
	d := decls[0]
	return d.Name, &d
}

func collectReferenceLocations(uri, content string, line, char int, includeDecl bool) []defines.Location {
	searchName, decl := resolveSearchNameAt(uri, content, line, char)
	if searchName == "" {
		return nil
	}
	var locs []defines.Location
	if includeDecl && decl != nil {
		locs = append(locs, declToLocation(*decl))
	}
	for _, path := range analysisSession.Index.AllFilePaths() {
		text := contentForPath(path)
		if text == "" {
			if b, err := os.ReadFile(path); err == nil {
				text = string(b)
			}
		}
		if text == "" {
			continue
		}
		for _, occ := range analysis.FindOccurrences(text, searchName) {
			locs = append(locs, defines.Location{
				URI: pathToURI(path),
				Range: defines.Range{
					Start: defines.Position{Line: uint32(occ[0]), Character: uint32(occ[1])},
					End:   defines.Position{Line: uint32(occ[2]), Character: uint32(occ[3])},
				},
			})
		}
	}
	return locs
}

func handleTextDocumentReferences(ctx context.Context, req *jsonrpc2.Request) (interface{}, error) {
	var params defines.ReferenceParams
	if err := json.Unmarshal(*req.Params, &params); err != nil {
		return nil, err
	}
	uri := params.TextDocument.URI
	content := contentForURI(uri)
	locs := collectReferenceLocations(uri, content, int(params.Position.Line), int(params.Position.Character), params.Context.IncludeDeclaration)
	if locs == nil {
		return []defines.Location{}, nil
	}
	return locs, nil
}

func handleTextDocumentSignatureHelp(ctx context.Context, req *jsonrpc2.Request) (interface{}, error) {
	var params defines.SignatureHelpParams
	if err := json.Unmarshal(*req.Params, &params); err != nil {
		return nil, err
	}
	uri := params.TextDocument.URI
	content := contentForURI(uri)
	line := int(params.Position.Line)
	char := int(params.Position.Character)
	fs := fileSymbolsForURI(uri)

	// Find call: walk backward to '(' on current line
	lineStr := ""
	lines := strings.Split(content, "\n")
	if line < len(lines) {
		lineStr = lines[line]
		if char > len(lineStr) {
			char = len(lineStr)
		}
	}
	prefix := lineStr[:char]
	paren := strings.LastIndex(prefix, "(")
	if paren < 0 {
		return nil, nil
	}
	beforeParen := strings.TrimSpace(prefix[:paren])
	// strip trailing :: or ->
	if i := strings.LastIndex(beforeParen, "::"); i >= 0 {
		beforeParen = strings.TrimSpace(beforeParen[i+2:])
	}
	if i := strings.LastIndex(beforeParen, "->"); i >= 0 {
		beforeParen = strings.TrimSpace(beforeParen[i+2:])
	}
	callee := beforeParen
	if idx := strings.LastIndexAny(callee, " \t,=(."); idx >= 0 {
		callee = strings.TrimSpace(callee[idx+1:])
	}

	ctxx := analysis.CursorContext{Word: callee}
	decls := analysis.ResolveDecls(analysisSession.Index, fs, ctxx)
	if len(decls) == 0 {
		decls = analysisSession.Index.LookupName(callee)
	}
	if len(decls) == 0 {
		return nil, nil
	}
	d := decls[0]
	label := d.FQN
	if strings.Contains(d.Detail, "(") {
		label += strings.TrimPrefix(strings.TrimPrefix(d.Detail, "function"), "method of "+d.Container)
	} else {
		label += d.Detail
	}
	sig := defines.SignatureInformation{Label: label}
	return &defines.SignatureHelp{Signatures: []defines.SignatureInformation{sig}}, nil
}

func handleTextDocumentPrepareRename(ctx context.Context, req *jsonrpc2.Request) (interface{}, error) {
	var params defines.PrepareRenameParams
	if err := json.Unmarshal(*req.Params, &params); err != nil {
		return nil, err
	}
	uri := params.TextDocument.URI
	content := contentForURI(uri)
	sl, sc, el, ec := analysis.WordRangeAt(content, int(params.Position.Line), int(params.Position.Character))
	if sl == el && sc == ec {
		return nil, nil
	}
	return defines.Range{
		Start: defines.Position{Line: uint32(sl), Character: uint32(sc)},
		End:   defines.Position{Line: uint32(el), Character: uint32(ec)},
	}, nil
}

func handleTextDocumentRename(ctx context.Context, req *jsonrpc2.Request) (interface{}, error) {
	var params defines.RenameParams
	if err := json.Unmarshal(*req.Params, &params); err != nil {
		return nil, err
	}
	uri := params.TextDocument.URI
	content := contentForURI(uri)
	sl, sc, el, ec := analysis.WordRangeAt(content, int(params.Position.Line), int(params.Position.Character))
	oldName := ""
	if sl < len(strings.Split(content, "\n")) {
		lines := strings.Split(content, "\n")
		if sl < len(lines) && ec <= len(lines[sl]) {
			oldName = lines[sl][sc:ec]
		}
	}
	if oldName == "" {
		return nil, fmt.Errorf("无可重命名符号")
	}

	locs := collectReferenceLocations(uri, content, int(params.Position.Line), int(params.Position.Character), true)
	if len(locs) == 0 {
		locs = []defines.Location{{
			URI: uri,
			Range: defines.Range{
				Start: defines.Position{Line: uint32(sl), Character: uint32(sc)},
				End:   defines.Position{Line: uint32(el), Character: uint32(ec)},
			},
		}}
	}

	edits := make(map[string][]defines.TextEdit)
	for _, loc := range locs {
		edits[loc.URI] = append(edits[loc.URI], defines.TextEdit{
			Range:   loc.Range,
			NewText: params.NewName,
		})
	}
	return defines.WorkspaceEdit{Changes: edits}, nil
}

func handleWorkspaceSymbol(ctx context.Context, req *jsonrpc2.Request) (interface{}, error) {
	var params defines.WorkspaceSymbolParams
	if err := json.Unmarshal(*req.Params, &params); err != nil {
		return nil, err
	}
	decls := analysisSession.Index.SearchSymbols(params.Query)
	out := make([]defines.WorkspaceSymbol, 0, len(decls))
	for _, d := range decls {
		container := d.Namespace
		if d.Container != "" {
			container = d.Container
		}
		cn := container
		out = append(out, defines.WorkspaceSymbol{
			Name:          d.Name,
			Kind:          symbolKindFromDecl(d),
			Location:      declToLocation(d),
			ContainerName: &cn,
		})
	}
	return out, nil
}

func handleTextDocumentDocumentHighlight(ctx context.Context, req *jsonrpc2.Request) (interface{}, error) {
	var params defines.DocumentHighlightParams
	if err := json.Unmarshal(*req.Params, &params); err != nil {
		return nil, err
	}
	uri := params.TextDocument.URI
	content := contentForURI(uri)
	sl, sc, el, ec := analysis.WordRangeAt(content, int(params.Position.Line), int(params.Position.Character))
	if sl == el && sc == ec {
		return nil, nil
	}
	name := ""
	lines := strings.Split(content, "\n")
	if sl < len(lines) {
		name = lines[sl][sc:ec]
	}
	kind := defines.DocumentHighlightKindRead
	var out []defines.DocumentHighlight
	for _, occ := range analysis.FindOccurrences(content, name) {
		out = append(out, defines.DocumentHighlight{
			Range: defines.Range{
				Start: defines.Position{Line: uint32(occ[0]), Character: uint32(occ[1])},
				End:   defines.Position{Line: uint32(occ[2]), Character: uint32(occ[3])},
			},
			Kind: &kind,
		})
	}
	return out, nil
}

func handleTextDocumentFoldingRange(ctx context.Context, req *jsonrpc2.Request) (interface{}, error) {
	var params defines.FoldingRangeParams
	if err := json.Unmarshal(*req.Params, &params); err != nil {
		return nil, err
	}
	content := contentForURI(params.TextDocument.URI)
	ranges := analysis.FoldingRanges(content)
	out := make([]defines.FoldingRange, 0, len(ranges))
	for _, r := range ranges {
		out = append(out, defines.FoldingRange{
			StartLine: r[0],
			EndLine:   r[2],
		})
	}
	return out, nil
}

func handleWorkspaceDidChangeWatchedFiles(ctx context.Context, conn *jsonrpc2.Conn, req *jsonrpc2.Request) (interface{}, error) {
	var params defines.DidChangeWatchedFilesParams
	if err := json.Unmarshal(*req.Params, &params); err != nil {
		return nil, err
	}
	for _, ch := range params.Changes {
		path := uriToPath(ch.URI)
		switch ch.Type {
		case 3: // deleted
			analysisSession.Index.RemoveFile(path)
		default:
			if b, err := os.ReadFile(path); err == nil {
				fs := analysis.ScanSource(path, string(b))
				analysisSession.Index.Upsert(fs)
			}
		}
	}
	logrus.Infof("workspace/didChangeWatchedFiles: %d events", len(params.Changes))
	return nil, nil
}

func handleTextDocumentDidSave(ctx context.Context, conn *jsonrpc2.Conn, req *jsonrpc2.Request) (interface{}, error) {
	var params defines.DidSaveTextDocumentParams
	if err := json.Unmarshal(*req.Params, &params); err != nil {
		return nil, err
	}
	uri := params.TextDocument.URI
	path := uriToPath(uri)
	content := contentForURI(uri)
	if params.Text != nil {
		content = *params.Text
	}
	version := int32(0)
	if doc, ok := documents[uri]; ok {
		version = doc.Version
	}
	fs := analysisSession.Save(uri, path, content, version)
	publishAnalysisDiagnostics(conn, uri, content, fs)
	return nil, nil
}