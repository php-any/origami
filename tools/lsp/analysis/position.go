package analysis

import (
	"strings"
)

// Pos is a 0-based line/character position (byte columns, matching existing scan decls).
type Pos struct {
	Line      int
	Character int
}

// CursorContext describes the identifier under or just before the cursor.
type CursorContext struct {
	Word       string // primary identifier (member name after -> or :: when applicable)
	Qualified  string // full textual qualified name when available
	Member     string // method/property after -> or ::
	Receiver   string // expression before -> (trimmed)
	StaticType string // type before ::
	Access     string // "", "->", "::"
}

func lineAt(content string, lineIdx int) string {
	lines := strings.Split(content, "\n")
	if lineIdx < 0 || lineIdx >= len(lines) {
		return ""
	}
	return lines[lineIdx]
}

func isIdentByte(c byte) bool {
	return (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '_' || c == '\\' || c == '$'
}

// accessAtCursorAfterOperator 光标处在 -> / :: 之后、成员名尚未输入时（含行尾与空白后）。
// 不用于光标落在 `>` / `:` 上的情况（前缀以 `-` / 单 `:` 结尾）。
func accessAtCursorAfterOperator(lineStr string, character int) (access, receiver string, ok bool) {
	if character > len(lineStr) {
		character = len(lineStr)
	}
	if character < 2 {
		return "", "", false
	}
	prefix := lineStr[:character]
	trimmed := strings.TrimRight(prefix, " \t")
	if len(trimmed) < 2 {
		return "", "", false
	}
	if strings.HasSuffix(trimmed, "::") {
		recv := strings.TrimSpace(trimmed[:len(trimmed)-2])
		return "::", recv, true
	}
	if strings.HasSuffix(trimmed, "->") {
		recv := strings.TrimSpace(trimmed[:len(trimmed)-2])
		return "->", recv, true
	}
	return "", "", false
}

// accessBeforeIdent 若标识符起点紧挨 -> / ::，返回访问方式与接收表达式。
func accessBeforeIdent(lineStr string, identStart int) (access, receiver string) {
	if identStart < 2 {
		return "", ""
	}
	if lineStr[identStart-2] == ':' && lineStr[identStart-1] == ':' {
		return "::", strings.TrimSpace(lineStr[:identStart-2])
	}
	if lineStr[identStart-2] == '-' && lineStr[identStart-1] == '>' {
		return "->", strings.TrimSpace(lineStr[:identStart-2])
	}
	return "", ""
}

// CursorContextAt extracts navigation/completion context at pos.
func CursorContextAt(content string, line, character int) CursorContext {
	lineStr := lineAt(content, line)
	if lineStr == "" {
		return CursorContext{}
	}
	if character > len(lineStr) {
		character = len(lineStr)
	}

	start, end := identRangeAtLine(lineStr, character)
	if start >= end {
		if acc, recv, ok := accessAtCursorAfterOperator(lineStr, character); ok {
			return CursorContext{
				Access:     acc,
				Receiver:   recv,
				StaticType: strings.TrimPrefix(recv, "\\"),
			}
		}
		return CursorContext{}
	}
	word := lineStr[start:end]
	acc, recv := accessBeforeIdent(lineStr, start)
	if acc != "" {
		return CursorContext{
			Word:       word,
			Qualified:  word,
			Member:     word,
			Receiver:   recv,
			StaticType: strings.TrimPrefix(recv, "\\"),
			Access:     acc,
		}
	}
	return CursorContext{Word: word, Qualified: word}
}

// identRangeAtLine 返回光标所在标识符的完整字节范围；光标不在标识符上则 start==end。
func identRangeAtLine(lineStr string, character int) (start, end int) {
	if lineStr == "" {
		return 0, 0
	}
	if character > len(lineStr) {
		character = len(lineStr)
	}
	start = character
	for start > 0 && isIdentByte(lineStr[start-1]) {
		start--
	}
	end = character
	for end < len(lineStr) && isIdentByte(lineStr[end]) {
		end++
	}
	// 光标落在分隔符上时：仅当前一位仍是标识符字符才向左扩一整词
	if start == end && character > 0 && isIdentByte(lineStr[character-1]) {
		start = character - 1
		for start > 0 && isIdentByte(lineStr[start-1]) {
			start--
		}
		end = character
		for end < len(lineStr) && isIdentByte(lineStr[end]) {
			end++
		}
	}
	return start, end
}

// WordRangeAt 返回光标所在标识符的完整范围（与 CursorContextAt 一致）。
func WordRangeAt(content string, line, character int) (startLine, startChar, endLine, endChar int) {
	lineStr := lineAt(content, line)
	if lineStr == "" {
		return line, character, line, character
	}
	if character > len(lineStr) {
		character = len(lineStr)
	}
	start, end := identRangeAtLine(lineStr, character)
	if start >= end {
		return line, character, line, character
	}
	return line, start, line, end
}

// FindOccurrences finds non-overlapping identifier occurrences of name in content.
func FindOccurrences(content, name string) [][4]int {
	if name == "" {
		return nil
	}
	var out [][4]int
	lines := strings.Split(content, "\n")
	for li, line := range lines {
		i := 0
		for i < len(line) {
			j := strings.Index(line[i:], name)
			if j < 0 {
				break
			}
			pos := i + j
			before := pos == 0 || !isIdentByte(line[pos-1])
			after := pos+len(name) >= len(line) || !isIdentByte(line[pos+len(name)])
			if before && after {
				out = append(out, [4]int{li, pos, li, pos + len(name)})
			}
			i = pos + len(name)
		}
	}
	return out
}