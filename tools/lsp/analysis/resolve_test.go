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