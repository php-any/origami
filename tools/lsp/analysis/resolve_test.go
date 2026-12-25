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

func TestWordRangeAtMemberAndLaterCall(t *testing.T) {
	line := "$a->foo(); bar();"
	content := line + "\n"
	// foo 在列 4-7（不含括号）
	for _, col := range []int{4, 5, 6} {
		_, sc, _, ec := WordRangeAt(content, 0, col)
		if sc != 4 || ec != 7 {
			t.Fatalf("foo col=%d: range [%d,%d)", col, sc, ec)
		}
	}
	ctx := CursorContextAt(content, 0, 5)
	if ctx.Word != "foo" || ctx.Access != "->" || ctx.Receiver != "$a" {
		t.Fatalf("member ctx=%+v", ctx)
	}
	// 光标在 -> 的 '>' 上（列 3），不应匹配标识符
	_, sc, _, ec := WordRangeAt(content, 0, 3)
	if sc != 3 || ec != 3 {
		t.Fatalf("on '>' want empty range at 3, got [%d,%d)", sc, ec)
	}
	// 分号后空格再 bar，列 11-14
	_, sc, _, ec = WordRangeAt(content, 0, 12)
	if sc != 11 || ec != 14 {
		t.Fatalf("bar: range [%d,%d) want [11,14)", sc, ec)
	}
	if ctx := CursorContextAt(content, 0, 12); ctx.Word != "bar" || ctx.Access != "" {
		t.Fatalf("bar ctx=%+v want plain bar", ctx)
	}
}