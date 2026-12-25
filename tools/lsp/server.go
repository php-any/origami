package main

import (
	"path/filepath"
	"strings"

	"github.com/php-any/origami/tools/lsp/analysis"
	"github.com/php-any/origami/tools/lsp/defines"
	"github.com/sirupsen/logrus"
)

// analysisSession is the LSP-side overlay + declaration index.
// It must not modify runtime parser hot paths.
var analysisSession = analysis.NewSession()

func uriToPath(uri string) string {
	if strings.HasPrefix(uri, "file://") {
		return uriToFilePath(uri)
	}
	return uri
}

func pathToURI(path string) string {
	if path == "" {
		return ""
	}
	if strings.HasPrefix(path, "file://") {
		return path
	}
	abs := path
	if a, err := filepath.Abs(path); err == nil {
		abs = a
	}
	return filePathToURI(abs)
}

func declToLocation(d analysis.Decl) defines.Location {
	uri := pathToURI(d.File)
	return defines.Location{
		URI: uri,
		Range: defines.Range{
			Start: defines.Position{Line: uint32(d.Line), Character: uint32(d.Character)},
			End:   defines.Position{Line: uint32(d.EndLine), Character: uint32(d.EndChar)},
		},
	}
}

func declHoverMarkdown(d analysis.Decl) string {
	switch d.Kind {
	case analysis.KindClass, analysis.KindInterface, analysis.KindTrait, analysis.KindEnum:
		return "**" + d.Kind.String() + "** `" + d.FQN + "`"
	case analysis.KindFunction:
		sig := strings.TrimPrefix(d.Detail, "function")
		return "**function** `" + d.FQN + "`" + sig
	case analysis.KindMethod:
		sig := d.Detail
		if strings.HasPrefix(sig, "method of ") {
			sig = strings.TrimPrefix(sig, "method of "+d.Container)
		}
		return "**method** `" + d.Name + "`" + sig
	case analysis.KindProperty:
		return "**property** `" + d.FQN + "`"
	case analysis.KindConstant:
		return "**const** `" + d.FQN + "`"
	case analysis.KindNamespace:
		return "**namespace** `" + d.FQN + "`"
	default:
		return "`" + d.FQN + "`"
	}
}

func symbolKindFromDecl(d analysis.Decl) defines.SymbolKind {
	switch d.Kind {
	case analysis.KindClass, analysis.KindTrait, analysis.KindEnum:
		return defines.SymbolKindClass
	case analysis.KindInterface:
		return defines.SymbolKindInterface
	case analysis.KindFunction, analysis.KindMethod:
		return defines.SymbolKindFunction
	case analysis.KindConstant:
		return defines.SymbolKindConstant
	case analysis.KindNamespace:
		return defines.SymbolKindNamespace
	default:
		return defines.SymbolKindVariable
	}
}

func indexWorkspaceRoots(roots []string) {
	files, decls := analysisSession.IndexWorkspace(roots)
	logrus.Infof("analysis index: scanned %d files, %d declarations (lexer-only, no exec parse)", files, decls)
}

func contentForPath(path string) string {
	path = strings.TrimPrefix(path, "file://")
	for uri, doc := range documents {
		if uriToPath(uri) == path || uri == path {
			return doc.Content
		}
	}
	if d, ok := analysisSession.Get(pathToURI(path)); ok {
		return d.Content
	}
	return ""
}
