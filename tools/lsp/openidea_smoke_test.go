package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/php-any/origami/tools/lsp/analysis"
)

// Smoke-test zy-lsp against OpenIDEA's fixtures/php-app the same way the IDE
// would: stdio JSON-RPC, initialize with rootUri, didOpen a PHP file, then
// hover / definition / documentSymbol / completion.
//
//	OPENIDEA_ROOT=/path/to/openidea go test -count=1 -run TestOpenIDEASmoke -v .
func TestOpenIDEASmoke(t *testing.T) {
	root := os.Getenv("OPENIDEA_ROOT")
	if root == "" {
		// Common cloud-agent clone location
		if st, err := os.Stat("/agent/repos/openidea"); err == nil && st.IsDir() {
			root = "/agent/repos/openidea"
		}
	}
	if root == "" {
		t.Skip("OPENIDEA_ROOT not set and /agent/repos/openidea missing")
	}

	phpApp := filepath.Join(root, "fixtures", "php-app")
	shipment := filepath.Join(phpApp, "src", "Shipping", "Shipment.php")
	if _, err := os.Stat(shipment); err != nil {
		t.Fatalf("openidea php fixture missing: %v", err)
	}

	// 1) Lexer-only workspace index must see OpenIDEA fixture types.
	sess := analysis.NewSession()
	files, decls := sess.IndexWorkspace([]string{phpApp})
	if files == 0 || decls == 0 {
		t.Fatalf("analysis index empty: files=%d decls=%d", files, decls)
	}
	hits := sess.Index.LookupName("Shipment")
	if len(hits) == 0 {
		t.Fatalf("expected Shipment in index after scanning %s (%d files, %d decls)", phpApp, files, decls)
	}
	t.Logf("analysis index ok: files=%d decls=%d shipment=%v", files, decls, hits[0].FQN)

	bin, err := exec.LookPath("zy-lsp")
	if err != nil {
		// Fall back to freshly built binary next to test
		cand := filepath.Join(t.TempDir(), "zy-lsp")
		build := exec.Command("go", "build", "-o", cand, ".")
		build.Dir = "."
		if out, err := build.CombinedOutput(); err != nil {
			t.Fatalf("build zy-lsp: %v\n%s", err, out)
		}
		bin = cand
	}

	content, err := os.ReadFile(shipment)
	if err != nil {
		t.Fatal(err)
	}

	ctxDeadline := 20 * time.Second
	cmd := exec.Command(bin, "--stdio", "-log-level", "2", "-console-log=false", "-log-file", filepath.Join(t.TempDir(), "lsp.log"))
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		_ = stdin.Close()
		_ = cmd.Process.Kill()
		_, _ = cmd.Process.Wait()
	}()

	rpc := &lspClient{w: stdin, r: bufio.NewReader(stdout)}
	done := make(chan error, 1)
	go func() {
		done <- runOpenIDEAProtocol(rpc, phpApp, shipment, string(content))
	}()

	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("protocol smoke failed: %v\nstderr:\n%s", err, stderr.String())
		}
	case <-time.After(ctxDeadline):
		t.Fatalf("protocol smoke timed out (possible hang)\nstderr:\n%s", stderr.String())
	}
	t.Log("OpenIDEA stdio protocol smoke passed")
}

func runOpenIDEAProtocol(c *lspClient, root, filePath, content string) error {
	rootURI := "file://" + root
	fileURI := "file://" + filePath

	initRes, err := c.request("initialize", map[string]any{
		"processId": os.Getpid(),
		"rootUri":   rootURI,
		"capabilities": map[string]any{
			"textDocument": map[string]any{
				"hover":          map[string]any{},
				"completion":     map[string]any{},
				"definition":     map[string]any{},
				"documentSymbol": map[string]any{},
			},
		},
		"workspaceFolders": []map[string]any{{"uri": rootURI, "name": "php-app"}},
	})
	if err != nil {
		return fmt.Errorf("initialize: %w", err)
	}
	var initObj map[string]any
	if err := json.Unmarshal(initRes, &initObj); err != nil {
		return err
	}
	caps, _ := initObj["capabilities"].(map[string]any)
	if caps == nil {
		return fmt.Errorf("initialize missing capabilities: %s", string(initRes))
	}

	if err := c.notify("initialized", map[string]any{}); err != nil {
		return err
	}

	// Give workspace indexer a moment (async).
	time.Sleep(300 * time.Millisecond)

	if err := c.notify("textDocument/didOpen", map[string]any{
		"textDocument": map[string]any{
			"uri":        fileURI,
			"languageId": "php",
			"version":    1,
			"text":       content,
		},
	}); err != nil {
		return err
	}
	time.Sleep(200 * time.Millisecond)

	// Hover on "Shipment" class name (line with "final class Shipment")
	hoverLine, hoverChar := findIdentPos(content, "Shipment")
	hoverRaw, err := c.request("textDocument/hover", map[string]any{
		"textDocument": map[string]any{"uri": fileURI},
		"position":     map[string]any{"line": hoverLine, "character": hoverChar},
	})
	if err != nil {
		return fmt.Errorf("hover: %w", err)
	}
	if string(hoverRaw) == "null" || len(hoverRaw) == 0 {
		return fmt.Errorf("hover returned empty for Shipment")
	}

	defRaw, err := c.request("textDocument/definition", map[string]any{
		"textDocument": map[string]any{"uri": fileURI},
		"position":     map[string]any{"line": hoverLine, "character": hoverChar},
	})
	if err != nil {
		return fmt.Errorf("definition: %w", err)
	}
	if string(defRaw) == "null" || string(defRaw) == "[]" {
		return fmt.Errorf("definition returned empty for Shipment: %s", string(defRaw))
	}

	symRaw, err := c.request("textDocument/documentSymbol", map[string]any{
		"textDocument": map[string]any{"uri": fileURI},
	})
	if err != nil {
		return fmt.Errorf("documentSymbol: %w", err)
	}
	if !bytes.Contains(symRaw, []byte("Shipment")) && !bytes.Contains(symRaw, []byte("add")) {
		return fmt.Errorf("documentSymbol missing expected names: %s", string(symRaw))
	}

	compRaw, err := c.request("textDocument/completion", map[string]any{
		"textDocument": map[string]any{"uri": fileURI},
		"position":     map[string]any{"line": hoverLine, "character": hoverChar},
	})
	if err != nil {
		return fmt.Errorf("completion: %w", err)
	}
	if !bytes.Contains(compRaw, []byte("Shipment")) && !bytes.Contains(compRaw, []byte("Parcel")) {
		return fmt.Errorf("completion missing fixture types: %s", string(compRaw))
	}

	return nil
}

func findIdentPos(content, ident string) (line, character int) {
	lines := strings.Split(content, "\n")
	for i, l := range lines {
		if idx := strings.Index(l, ident); idx >= 0 {
			// Prefer the class declaration line
			if strings.Contains(l, "class "+ident) || strings.Contains(l, "final class "+ident) {
				return i, idx
			}
			if line == 0 && character == 0 {
				line, character = i, idx
			}
		}
	}
	return line, character
}

type lspClient struct {
	w   io.Writer
	r   *bufio.Reader
	id  int
	buf bytes.Buffer
}

func (c *lspClient) nextID() int {
	c.id++
	return c.id
}

func (c *lspClient) writeMessage(payload any) error {
	body, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	header := fmt.Sprintf("Content-Length: %d\r\n\r\n", len(body))
	if _, err := io.WriteString(c.w, header); err != nil {
		return err
	}
	_, err = c.w.Write(body)
	return err
}

func (c *lspClient) notify(method string, params any) error {
	return c.writeMessage(map[string]any{
		"jsonrpc": "2.0",
		"method":  method,
		"params":  params,
	})
}

func (c *lspClient) request(method string, params any) (json.RawMessage, error) {
	id := c.nextID()
	if err := c.writeMessage(map[string]any{
		"jsonrpc": "2.0",
		"id":      id,
		"method":  method,
		"params":  params,
	}); err != nil {
		return nil, err
	}
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		msg, err := c.readMessage()
		if err != nil {
			return nil, err
		}
		var envelope struct {
			ID     any             `json:"id"`
			Result json.RawMessage `json:"result"`
			Error  *struct {
				Message string `json:"message"`
			} `json:"error"`
			Method string `json:"method"`
		}
		if err := json.Unmarshal(msg, &envelope); err != nil {
			return nil, err
		}
		// Skip server notifications (diagnostics etc.)
		if envelope.Method != "" && envelope.ID == nil {
			continue
		}
		if envelope.Error != nil {
			return nil, fmt.Errorf("%s error: %s", method, envelope.Error.Message)
		}
		// Match numeric id
		switch v := envelope.ID.(type) {
		case float64:
			if int(v) == id {
				return envelope.Result, nil
			}
		case json.Number:
			n, _ := v.Int64()
			if int(n) == id {
				return envelope.Result, nil
			}
		}
	}
	return nil, fmt.Errorf("timeout waiting for %s response", method)
}

func (c *lspClient) readMessage() ([]byte, error) {
	var contentLength int
	for {
		line, err := c.r.ReadString('\n')
		if err != nil {
			return nil, err
		}
		line = strings.TrimRight(line, "\r\n")
		if line == "" {
			break
		}
		if strings.HasPrefix(strings.ToLower(line), "content-length:") {
			fmt.Sscanf(line, "Content-Length: %d", &contentLength)
			// also accept lowercase
			if contentLength == 0 {
				fmt.Sscanf(line, "content-length: %d", &contentLength)
			}
		}
	}
	if contentLength <= 0 {
		return nil, fmt.Errorf("missing content-length")
	}
	body := make([]byte, contentLength)
	if _, err := io.ReadFull(c.r, body); err != nil {
		return nil, err
	}
	return body, nil
}
