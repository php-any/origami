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

// CursorContextAt extracts navigation/completion context at pos.
func CursorContextAt(content string, line, character int) CursorContext {
	lineStr := lineAt(content, line)
	if lineStr == "" {
		return CursorContext{}
	}
	if character > len(lineStr) {
		character = len(lineStr)
	}
	prefix := lineStr[:character]

	// Member access: find last -> or ::
	access := ""
	memberStart := -1
	for i := len(prefix) - 1; i >= 1; i-- {
		if i >= 1 && prefix[i-1] == '-' && prefix[i] == '>' {
			access = "->"
			memberStart = i + 1
			break
		}
		if i >= 1 && prefix[i-1] == ':' && prefix[i] == ':' {
			access = "::"
			memberStart = i + 1
			break
		}
	}

	var ctx CursorContext
	ctx.Access = access

	if memberStart >= 0 && memberStart <= len(prefix) {
		recv := strings.TrimSpace(prefix[:memberStart-len(access)])
		ctx.Receiver = recv
		if access == "::" {
			ctx.StaticType = strings.TrimPrefix(recv, "\\")
		}
		memberPart := prefix[memberStart:]
		e := 0
		for e < len(memberPart) && isIdentByte(memberPart[e]) {
			e++
		}
		if e > 0 {
			ctx.Member = memberPart[:e]
		} else if member, _, _, ok := memberRangeAtLine(lineStr, character); ok {
			ctx.Member = member
		}
		ctx.Word = ctx.Member
		return ctx
	}

	start, end := identRangeAtLine(lineStr, character)
	word := lineStr[start:end]
	ctx.Word = word
	ctx.Qualified = word
	return ctx
}

// identRangeAtLine 返回光标所在或紧邻的标识符字节范围（不含行内其它同名子串）。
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
	if start == end && character > 0 {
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

// memberRangeAtLine 若在光标前找到 -> / ::，返回其后成员名的范围。
func memberRangeAtLine(lineStr string, character int) (member string, start, end int, ok bool) {
	if character > len(lineStr) {
		character = len(lineStr)
	}
	prefix := lineStr[:character]
	memberStart := -1
	accessLen := 0
	for i := len(prefix) - 1; i >= 1; i-- {
		if prefix[i-1] == '-' && prefix[i] == '>' {
			memberStart = i + 1
			accessLen = 2
			break
		}
		if prefix[i-1] == ':' && prefix[i] == ':' {
			memberStart = i + 1
			accessLen = 2
			break
		}
	}
	if memberStart < 0 || memberStart > len(prefix) {
		return "", 0, 0, false
	}
	_ = accessLen
	memberPart := prefix[memberStart:]
	e := 0
	for e < len(memberPart) && isIdentByte(memberPart[e]) {
		e++
	}
	if e == 0 {
		// 成员名在光标之后
		rest := lineStr[memberStart:]
		e2 := 0
		for e2 < len(rest) && isIdentByte(rest[e2]) {
			e2++
		}
		if e2 > 0 && memberStart <= character && character <= memberStart+e2 {
			return rest[:e2], memberStart, memberStart + e2, true
		}
		return "", 0, 0, false
	}
	return memberPart[:e], memberStart, memberStart + e, true
}

// WordRangeAt returns the range of the identifier at the cursor (same rules as CursorContextAt).
func WordRangeAt(content string, line, character int) (startLine, startChar, endLine, endChar int) {
	lineStr := lineAt(content, line)
	if lineStr == "" {
		return line, character, line, character
	}
	if character > len(lineStr) {
		character = len(lineStr)
	}
	if _, ms, me, ok := memberRangeAtLine(lineStr, character); ok {
		return line, ms, line, me
	}
	start, end := identRangeAtLine(lineStr, character)
	if start == end {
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
