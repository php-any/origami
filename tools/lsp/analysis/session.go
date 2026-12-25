package analysis

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const (
	DefaultDebounce   = 120 * time.Millisecond
	DefaultScanBudget = 2 * time.Second
)

// Document is an overlay buffer tracked by the session.
type Document struct {
	URI     string
	Path    string
	Version int32
	Content string
}

// Session owns overlays + index. All analysis work is LSP-process local.
type Session struct {
	Index *Index

	mu        sync.Mutex
	docs      map[string]*Document // uri -> doc
	timers    map[string]*time.Timer
	cancels   map[string]context.CancelFunc
	debounce  time.Duration
	scanBudget time.Duration

	onIndexed func(uri string, fs FileSymbols)
}

func NewSession() *Session {
	return &Session{
		Index:      NewIndex(),
		docs:       make(map[string]*Document),
		timers:     make(map[string]*time.Timer),
		cancels:    make(map[string]context.CancelFunc),
		debounce:   DefaultDebounce,
		scanBudget: DefaultScanBudget,
	}
}

// SetOnIndexed registers a callback after a document is re-indexed.
func (s *Session) SetOnIndexed(fn func(uri string, fs FileSymbols)) {
	s.mu.Lock()
	s.onIndexed = fn
	s.mu.Unlock()
}

// Open stores overlay and indexes immediately (no debounce).
func (s *Session) Open(uri, path, content string, version int32) FileSymbols {
	s.mu.Lock()
	s.docs[uri] = &Document{URI: uri, Path: path, Version: version, Content: content}
	s.cancelLocked(uri)
	s.mu.Unlock()
	return s.indexNow(uri, path, content, version)
}

// Change updates overlay and schedules debounced re-index.
func (s *Session) Change(uri, path, content string, version int32) {
	s.mu.Lock()
	s.docs[uri] = &Document{URI: uri, Path: path, Version: version, Content: content}
	s.cancelLocked(uri)
	if t := s.timers[uri]; t != nil {
		t.Stop()
	}
	uriCopy, pathCopy, contentCopy, versionCopy := uri, path, content, version
	s.timers[uri] = time.AfterFunc(s.debounce, func() {
		s.indexNow(uriCopy, pathCopy, contentCopy, versionCopy)
	})
	s.mu.Unlock()
}

// Close removes overlay and re-syncs index from disk (or drops buffer-only files).
func (s *Session) Close(uri string) {
	var path string
	s.mu.Lock()
	if d, ok := s.docs[uri]; ok {
		path = d.Path
	}
	s.cancelLocked(uri)
	if t := s.timers[uri]; t != nil {
		t.Stop()
		delete(s.timers, uri)
	}
	delete(s.docs, uri)
	s.mu.Unlock()

	key := path
	if key == "" {
		key = uri
	}
	key = normalizePath(key)
	if b, err := os.ReadFile(key); err == nil {
		fs := ScanSource(key, string(b))
		s.Index.Upsert(fs)
	} else {
		s.Index.RemoveFile(key)
	}
}

// Save indexes saved buffer immediately (typically matches disk).
func (s *Session) Save(uri, path, content string, version int32) FileSymbols {
	s.mu.Lock()
	if d, ok := s.docs[uri]; ok {
		d.Content = content
		d.Version = version
	} else {
		s.docs[uri] = &Document{URI: uri, Path: path, Version: version, Content: content}
	}
	s.mu.Unlock()
	return s.indexNow(uri, path, content, version)
}

// Get returns the overlay document if present.
func (s *Session) Get(uri string) (*Document, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	d, ok := s.docs[uri]
	if !ok {
		return nil, false
	}
	cp := *d
	return &cp, true
}

func (s *Session) cancelLocked(uri string) {
	if c, ok := s.cancels[uri]; ok {
		c()
		delete(s.cancels, uri)
	}
}

func (s *Session) indexNow(uri, path, content string, version int32) FileSymbols {
	ctx, cancel := context.WithTimeout(context.Background(), s.scanBudget)
	s.mu.Lock()
	s.cancelLocked(uri)
	s.cancels[uri] = cancel
	cb := s.onIndexed
	s.mu.Unlock()

	done := make(chan FileSymbols, 1)
	go func() {
		key := path
		if key == "" {
			key = uri
		}
		fs := ScanSource(key, content)
		fs.Version = version
		done <- fs
	}()

	var fs FileSymbols
	select {
	case fs = <-done:
		cancel()
	case <-ctx.Done():
		cancel()
		// keep previous index; report empty with file key for diagnostics hook
		key := path
		if key == "" {
			key = uri
		}
		fs = FileSymbols{File: key, Version: version}
		return fs
	}

	s.Index.Upsert(fs)
	if cb != nil {
		cb(uri, fs)
	}
	return fs
}

// IndexWorkspace walks roots and scans .php/.zy files with the declaration
// scanner only — no full parser, no GetValue, no recursive class load.
func (s *Session) IndexWorkspace(roots []string) (files int, decls int) {
	seen := make(map[string]struct{})
	for _, root := range roots {
		root = filepath.Clean(root)
		if root == "" {
			continue
		}
		_ = filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
			if err != nil || info == nil {
				return nil
			}
			if info.IsDir() {
				name := info.Name()
				if name == ".git" || name == "node_modules" || name == "vendor" || name == "build" || name == "dist" || strings.HasPrefix(name, ".") {
					if path != root {
						return filepath.SkipDir
					}
				}
				return nil
			}
			ext := strings.ToLower(filepath.Ext(path))
			if ext != ".php" && ext != ".zy" {
				return nil
			}
			if _, ok := seen[path]; ok {
				return nil
			}
			seen[path] = struct{}{}
			content, err := os.ReadFile(path)
			if err != nil {
				return nil
			}
			fs := ScanSource(path, string(content))
			s.Index.Upsert(fs)
			files++
			decls += len(fs.Decls)
			return nil
		})
	}
	return files, decls
}
