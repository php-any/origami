package main

import (
	"strings"

	"github.com/php-any/origami/tools/lsp/analysis"
	"github.com/php-any/origami/tools/lsp/defines"
)

// diagnosticsFromFileSymbols 将 lexer 级诊断与轻量未定义符号检查转为 LSP Diagnostic。
func diagnosticsFromFileSymbols(content string, fs analysis.FileSymbols) []defines.Diagnostic {
	src := "origami-lsp"
	var diags []defines.Diagnostic

	appendLex := func(ld analysis.LexDiag) {
		sev := defines.DiagnosticSeverity(ld.Severity)
		msg := ld.Message
		diags = append(diags, defines.Diagnostic{
			Range: defines.Range{
				Start: defines.Position{Line: uint32(ld.Line), Character: uint32(ld.Character)},
				End:   defines.Position{Line: uint32(ld.EndLine), Character: uint32(ld.EndChar)},
			},
			Severity: &sev,
			Source:   &src,
			Message:  msg,
		})
	}

	for _, ld := range fs.DiagTokens {
		appendLex(ld)
	}
	for _, ld := range analysis.UndefinedSymbolDiagnostics(fs, analysisSession.Index) {
		appendLex(ld)
	}

	if strings.TrimSpace(content) != "" && len(fs.Decls) == 0 && !looksLikeEmptyOrMarkup(content) && len(diags) == 0 {
		sev := defines.DiagnosticSeverityInfo
		diags = append(diags, defines.Diagnostic{
			Range: defines.Range{
				Start: defines.Position{Line: 0, Character: 0},
				End:   defines.Position{Line: 0, Character: 1},
			},
			Severity: &sev,
			Source:   &src,
			Message:  "分析：未扫描到声明（缓冲区可能不完整或超时）",
		})
	}
	return diags
}
