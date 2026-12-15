package analysis

import (
	"strings"
	"testing"
)

func TestScanSourceClassMethodFunction(t *testing.T) {
	src := `<?php
namespace App\Demo;

class Greeter {
    public function hello($name) {
        return $name;
    }
}

function helper(): void {}
`
	fs := ScanSource("/tmp/demo.php", src)
	var kinds []string
	var names []string
	for _, d := range fs.Decls {
		kinds = append(kinds, d.Kind.String())
		names = append(names, d.FQN)
	}
	joined := strings.Join(names, ",")
	if !strings.Contains(joined, "App\\Demo") {
		t.Fatalf("missing namespace decl: %v", names)
	}
	if !strings.Contains(joined, "App\\Demo\\Greeter") {
		t.Fatalf("missing class: %v", names)
	}
	if !strings.Contains(joined, "App\\Demo\\Greeter::hello") {
		t.Fatalf("missing method: %v", names)
	}
	if !strings.Contains(joined, "App\\Demo\\helper") {
		t.Fatalf("missing function: %v", names)
	}
}

func TestScanSourceIncompleteStillYieldsClass(t *testing.T) {
	// Intentionally incomplete method body — scanner must still see the class.
	src := `<?php
namespace X;
class Broken {
    public function foo( {
`
	fs := ScanSource("mem.php", src)
	found := false
	for _, d := range fs.Decls {
		if d.Kind == KindClass && d.Name == "Broken" {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected class Broken in incomplete buffer, got %#v", fs.Decls)
	}
}

func TestIndexUpsertReplace(t *testing.T) {
	idx := NewIndex()
	idx.Upsert(ScanSource("/a.php", "<?php class A {}"))
	if len(idx.LookupName("A")) != 1 {
		t.Fatalf("want 1 A")
	}
	idx.Upsert(ScanSource("/a.php", "<?php class B {}"))
	if len(idx.LookupName("A")) != 0 {
		t.Fatalf("A should be removed after upsert")
	}
	if len(idx.LookupName("B")) != 1 {
		t.Fatalf("want B")
	}
}
