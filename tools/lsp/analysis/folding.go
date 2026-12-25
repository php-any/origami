package analysis

import (
	"github.com/php-any/origami/lexer"
	"github.com/php-any/origami/token"
)

// FoldingRanges returns brace-based folding regions (lexer-only).
func FoldingRanges(content string) [][4]uint32 {
	tokens := lexer.NewLexer().Tokenize(content)
	type frame struct {
		line, char uint32
	}
	var stack []frame
	var out [][4]uint32

	push := func(line, char uint32) {
		stack = append(stack, frame{line, char})
	}
	pop := func(endLine, endChar uint32) {
		if len(stack) == 0 {
			return
		}
		f := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if endLine > f.line {
			out = append(out, [4]uint32{f.line, f.char, endLine, endChar})
		}
	}

	for _, tok := range tokens {
		ln := uint32(tok.Line())
		ch := uint32(tok.Pos())
		switch tok.Type() {
		case token.LBRACE:
			push(ln, ch)
		case token.RBRACE:
			pop(ln, ch)
		}
	}
	return out
}