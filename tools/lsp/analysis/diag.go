package analysis

import (
	"strings"

	"github.com/php-any/origami/lexer"
	"github.com/php-any/origami/token"
)

// LexDiag is a lightweight diagnostic from token scanning (no parser).
type LexDiag struct {
	Line      int
	Character int
	EndLine   int
	EndChar   int
	Message   string
	Severity  int // 1=error 2=warning
}

// LexicalDiagnostics reports bracket imbalance and obviously broken tokens.
func LexicalDiagnostics(content string, tokens []lexer.Token) []LexDiag {
	var diags []LexDiag
	if strings.TrimSpace(content) == "" {
		return diags
	}

	depthParen, depthBrace, depthBracket := 0, 0, 0
	openLine, openChar := 0, 0

	record := func(line, ch, endCh int, msg string, sev int) {
		diags = append(diags, LexDiag{
			Line: line, Character: ch, EndLine: line, EndChar: endCh,
			Message: msg, Severity: sev,
		})
	}

	for _, tok := range tokens {
		tt := tok.Type()
		switch tt {
		case token.LPAREN:
			if depthParen == 0 {
				openLine, openChar = tok.Line(), tok.Pos()
			}
			depthParen++
		case token.RPAREN:
			depthParen--
			if depthParen < 0 {
				record(tok.Line(), tok.Pos(), tok.Pos()+1, "多余的 ')'", 1)
				depthParen = 0
			}
		case token.LBRACE:
			if depthBrace == 0 {
				openLine, openChar = tok.Line(), tok.Pos()
			}
			depthBrace++
		case token.RBRACE:
			depthBrace--
			if depthBrace < 0 {
				record(tok.Line(), tok.Pos(), tok.Pos()+1, "多余的 '}'", 1)
				depthBrace = 0
			}
		case token.LBRACKET:
			if depthBracket == 0 {
				openLine, openChar = tok.Line(), tok.Pos()
			}
			depthBracket++
		case token.RBRACKET:
			depthBracket--
			if depthBracket < 0 {
				record(tok.Line(), tok.Pos(), tok.Pos()+1, "多余的 ']'", 1)
				depthBracket = 0
			}
		}
	}

	if depthParen > 0 {
		record(openLine, openChar, openChar+1, "未闭合的 '('", 1)
	}
	if depthBrace > 0 {
		record(openLine, openChar, openChar+1, "未闭合的 '{'", 1)
	}
	if depthBracket > 0 {
		record(openLine, openChar, openChar+1, "未闭合的 '['", 1)
	}

	return diags
}

// UndefinedSymbolDiagnostics checks referenced type names against the index.
func UndefinedSymbolDiagnostics(fs FileSymbols, idx *Index) []LexDiag {
	if idx == nil {
		return nil
	}
	var out []LexDiag
	for _, ref := range fs.RefSites {
		if !ref.IsType {
			continue
		}
		name := ref.Name
		if name == "" {
			continue
		}
		low := strings.ToLower(name)
		if low == "self" || low == "static" || low == "parent" || low == "array" || low == "string" ||
			low == "int" || low == "float" || low == "bool" || low == "void" || low == "mixed" ||
			low == "null" || low == "object" || low == "callable" || low == "iterable" {
			continue
		}
		resolved := resolveNameInFile(fs, name)
		if len(idx.LookupFQN(resolved)) > 0 || len(idx.LookupName(shortName(resolved))) > 0 {
			continue
		}
		out = append(out, LexDiag{
			Line: ref.Line, Character: ref.Character, EndLine: ref.EndLine, EndChar: ref.EndChar,
			Message: "未找到类型: " + name, Severity: 2,
		})
	}
	return out
}

func shortName(fqn string) string {
	if i := strings.LastIndex(fqn, "\\"); i >= 0 {
		return fqn[i+1:]
	}
	return fqn
}

func resolveNameInFile(fs FileSymbols, name string) string {
	name = strings.TrimPrefix(name, "\\")
	for _, u := range fs.Uses {
		alias := u.Alias
		if alias == "" {
			alias = shortName(u.FQN)
		}
		if strings.EqualFold(alias, name) {
			return u.FQN
		}
		if strings.EqualFold(u.FQN, name) {
			return u.FQN
		}
	}
	if fs.Namespace != "" && !strings.Contains(name, "\\") {
		return fs.Namespace + "\\" + name
	}
	return name
}