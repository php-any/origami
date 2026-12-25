package analysis

import "testing"

func TestResolveUseAlias(t *testing.T) {
	src := `<?php
namespace App;
use Other\Shipment;
class Worker {
    public function run(Shipment $s) {}
}
`
	fs := ScanSource("/w.php", src)
	idx := NewIndex()
	idx.Upsert(ScanSource("/other.php", `<?php namespace Other; class Shipment {}`))
	ctx := CursorContextAt(src, 2, 15)
	decls := ResolveDecls(idx, fs, ctx)
	if len(decls) == 0 || decls[0].Name != "Shipment" {
		t.Fatalf("expected Shipment type resolve, got %#v ctx=%+v", decls, ctx)
	}
}

func TestFindOccurrences(t *testing.T) {
	occ := FindOccurrences("foo(); foo();", "foo")
	if len(occ) < 2 {
		t.Fatalf("want 2 foo occurrences, got %d", len(occ))
	}
}

func TestWordRangeAtCursorOnSecondIdentifier(t *testing.T) {
	content := "foobar(); foo();\n"
	line := "foobar(); foo();"
	// 第二个 foo 起始于列 10
	wantStart, wantEnd := 10, 13
	for _, col := range []int{10, 11, 12} {
		sl, sc, el, ec := WordRangeAt(content, 0, col)
		if sl != 0 || el != 0 || sc != wantStart || ec != wantEnd {
			t.Fatalf("col=%d: range=(%d,%d)-(%d,%d) want [%d,%d)", col, sl, sc, el, ec, wantStart, wantEnd)
		}
		if got := line[sc:ec]; got != "foo" {
			t.Fatalf("col=%d: word %q", col, got)
		}
	}
	ctx := CursorContextAt(content, 0, 11)
	if ctx.Word != "foo" {
		t.Fatalf("CursorContextAt word=%q want foo", ctx.Word)
	}
}