package main

import (
	"testing"

	"github.com/php-any/origami/tools/lsp/analysis"
)

func TestCollectReferenceLocations(t *testing.T) {
	analysisSession = analysis.NewSession()
	globalConn = nil
	documents = make(map[string]*DocumentInfo)

	uri := "file:///tmp/refs.php"
	content := `<?php
class A { public function foo() {} }
function bar() { foo(); }
`
	path := uriToPath(uri)
	fs := analysis.ScanSource(path, content)
	analysisSession.Index.Upsert(fs)
	documents[uri] = &DocumentInfo{Content: content}

	// 第 2 行 `function bar() { foo(); }` 中 foo 调用处（0-based）
	locs := collectReferenceLocations(uri, content, 2, 18, true)
	if len(locs) < 2 {
		t.Fatalf("expected references for foo, got %d", len(locs))
	}
}