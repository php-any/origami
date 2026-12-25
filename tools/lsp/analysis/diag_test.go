package analysis

import (
	"strings"
	"testing"

	"github.com/php-any/origami/lexer"
)

func TestLexicalUnclosedBrace(t *testing.T) {
	src := "<?php function f() {"
	tokens := lexer.NewLexer().Tokenize(src)
	diags := LexicalDiagnostics(src, tokens)
	if len(diags) == 0 {
		t.Fatal("expected unclosed brace diagnostic")
	}
	if !strings.Contains(diags[0].Message, "未闭合") {
		t.Fatalf("message: %s", diags[0].Message)
	}
}