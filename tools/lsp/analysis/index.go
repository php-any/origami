package analysis

import (
	"path/filepath"
	"strings"
	"sync"
)

// Index is an in-memory declaration index. Updates are file-granular.
type Index struct {
	mu    sync.RWMutex
	files map[string]*FileSymbols          // normalized path -> symbols
	byFQN map[string][]Decl                // FQN -> decls
	byShort map[string][]Decl              // short name -> decls
}

func NewIndex() *Index {
	return &Index{
		files:   make(map[string]*FileSymbols),
		byFQN:   make(map[string][]Decl),
		byShort: make(map[string][]Decl),
	}
}

func normalizePath(p string) string {
	if p == "" {
		return ""
	}
	p = strings.TrimPrefix(p, "file://")
	return filepath.Clean(p)
}

// Upsert replaces all symbols for a file.
func (idx *Index) Upsert(fs FileSymbols) {
	key := normalizePath(fs.File)
	fs.File = key

	idx.mu.Lock()
	defer idx.mu.Unlock()

	if old, ok := idx.files[key]; ok {
		idx.removeLocked(old)
	}
	cp := fs
	cp.Decls = append([]Decl(nil), fs.Decls...)
	for i := range cp.Decls {
		cp.Decls[i].File = key
	}
	idx.files[key] = &cp
	idx.addLocked(&cp)
}

// RemoveFile drops a file's symbols.
func (idx *Index) RemoveFile(file string) {
	key := normalizePath(file)
	idx.mu.Lock()
	defer idx.mu.Unlock()
	if old, ok := idx.files[key]; ok {
		idx.removeLocked(old)
		delete(idx.files, key)
	}
}

func (idx *Index) addLocked(fs *FileSymbols) {
	for _, d := range fs.Decls {
		if d.FQN != "" {
			idx.byFQN[d.FQN] = append(idx.byFQN[d.FQN], d)
			idx.byFQN[strings.ToLower(d.FQN)] = append(idx.byFQN[strings.ToLower(d.FQN)], d)
		}
		if d.Name != "" {
			idx.byShort[d.Name] = append(idx.byShort[d.Name], d)
			idx.byShort[strings.ToLower(d.Name)] = append(idx.byShort[strings.ToLower(d.Name)], d)
		}
	}
}

func (idx *Index) removeLocked(fs *FileSymbols) {
	removeFrom := func(m map[string][]Decl, key string, file string) {
		arr := m[key]
		if len(arr) == 0 {
			return
		}
		n := arr[:0]
		for _, d := range arr {
			if d.File != file {
				n = append(n, d)
			}
		}
		if len(n) == 0 {
			delete(m, key)
		} else {
			m[key] = n
		}
	}
	for _, d := range fs.Decls {
		if d.FQN != "" {
			removeFrom(idx.byFQN, d.FQN, fs.File)
			removeFrom(idx.byFQN, strings.ToLower(d.FQN), fs.File)
		}
		if d.Name != "" {
			removeFrom(idx.byShort, d.Name, fs.File)
			removeFrom(idx.byShort, strings.ToLower(d.Name), fs.File)
		}
	}
}

// LookupFQN returns declarations for an FQN (case-insensitive fallback).
func (idx *Index) LookupFQN(fqn string) []Decl {
	idx.mu.RLock()
	defer idx.mu.RUnlock()
	if d, ok := idx.byFQN[fqn]; ok {
		return append([]Decl(nil), d...)
	}
	return append([]Decl(nil), idx.byFQN[strings.ToLower(fqn)]...)
}

// LookupName returns declarations matching a short name.
func (idx *Index) LookupName(name string) []Decl {
	idx.mu.RLock()
	defer idx.mu.RUnlock()
	if d, ok := idx.byShort[name]; ok {
		return append([]Decl(nil), d...)
	}
	return append([]Decl(nil), idx.byShort[strings.ToLower(name)]...)
}

// FileDecls returns declarations for one file.
func (idx *Index) FileDecls(file string) []Decl {
	key := normalizePath(file)
	idx.mu.RLock()
	defer idx.mu.RUnlock()
	fs := idx.files[key]
	if fs == nil {
		return nil
	}
	return append([]Decl(nil), fs.Decls...)
}

// AllTypeNames returns class/interface/trait/enum short names for completion.
func (idx *Index) AllTypeNames() []string {
	idx.mu.RLock()
	defer idx.mu.RUnlock()
	seen := make(map[string]struct{})
	var out []string
	for _, fs := range idx.files {
		for _, d := range fs.Decls {
			switch d.Kind {
			case KindClass, KindInterface, KindTrait, KindEnum:
				if _, ok := seen[d.FQN]; ok {
					continue
				}
				seen[d.FQN] = struct{}{}
				out = append(out, d.FQN)
			}
		}
	}
	return out
}

// AllFunctionNames returns function FQNs.
func (idx *Index) AllFunctionNames() []string {
	idx.mu.RLock()
	defer idx.mu.RUnlock()
	seen := make(map[string]struct{})
	var out []string
	for _, fs := range idx.files {
		for _, d := range fs.Decls {
			if d.Kind != KindFunction {
				continue
			}
			if _, ok := seen[d.FQN]; ok {
				continue
			}
			seen[d.FQN] = struct{}{}
			out = append(out, d.FQN)
		}
	}
	return out
}

// MethodsOf returns methods for a type FQN.
func (idx *Index) MethodsOf(typeFQN string) []Decl {
	idx.mu.RLock()
	defer idx.mu.RUnlock()
	var out []Decl
	for _, fs := range idx.files {
		for _, d := range fs.Decls {
			if d.Kind == KindMethod && strings.EqualFold(d.Container, typeFQN) {
				out = append(out, d)
			}
		}
	}
	return out
}

// PropertiesOf returns property declarations for a type FQN.
func (idx *Index) PropertiesOf(typeFQN string) []Decl {
	idx.mu.RLock()
	defer idx.mu.RUnlock()
	var out []Decl
	for _, fs := range idx.files {
		for _, d := range fs.Decls {
			if d.Kind == KindProperty && strings.EqualFold(d.Container, typeFQN) {
				out = append(out, d)
			}
		}
	}
	return out
}

// SearchSymbols returns declarations whose FQN or short name contains query (case-insensitive).
func (idx *Index) SearchSymbols(query string) []Decl {
	query = strings.TrimSpace(query)
	idx.mu.RLock()
	defer idx.mu.RUnlock()
	q := strings.ToLower(query)
	var out []Decl
	seen := make(map[string]struct{})
	for _, fs := range idx.files {
		for _, d := range fs.Decls {
			if d.Kind == KindNamespace || d.Kind == KindUseImport {
				continue
			}
			if query != "" {
				if !strings.Contains(strings.ToLower(d.FQN), q) && !strings.Contains(strings.ToLower(d.Name), q) {
					continue
				}
			}
			key := d.File + "|" + d.FQN + "|" + d.Kind.String()
			if _, ok := seen[key]; ok {
				continue
			}
			seen[key] = struct{}{}
			out = append(out, d)
		}
	}
	return out
}

// FileSymbols returns a copy of FileSymbols for a path if indexed.
func (idx *Index) FileSymbols(file string) (FileSymbols, bool) {
	key := normalizePath(file)
	idx.mu.RLock()
	defer idx.mu.RUnlock()
	fs := idx.files[key]
	if fs == nil {
		return FileSymbols{}, false
	}
	return *fs, true
}

// AllFilePaths returns indexed file paths.
func (idx *Index) AllFilePaths() []string {
	idx.mu.RLock()
	defer idx.mu.RUnlock()
	out := make([]string, 0, len(idx.files))
	for p := range idx.files {
		out = append(out, p)
	}
	return out
}
