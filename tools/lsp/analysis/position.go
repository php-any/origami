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
		memberPart := prefix[memberStart:]
		ctx.Receiver = recv
		if access == "::" {
			ctx.StaticType = strings.TrimPrefix(recv, "\\")
		}
		// extract member identifier
		end := 0
		for end < len(memberPart) && isIdentByte(memberPart[end]) {
			end++
		}
		ctx.Member = memberPart[:end]
		ctx.Word = ctx.Member
		return ctx
	}

	// Qualified name or variable at cursor
	start := character
	for start > 0 && isIdentByte(prefix[start-1]) {
		start--
	}
	end := character
	for end < len(lineStr) && isIdentByte(lineStr[end]) {
		end++
	}
	if start == end && character > 0 {
		// try expand from char before cursor
		start = character - 1
		for start > 0 && isIdentByte(lineStr[start-1]) {
			start--
		}
		for end < len(lineStr) && isIdentByte(lineStr[end]) {
			end++
		}
	}
	word := lineStr[start:end]
	ctx.Word = word
	ctx.Qualified = word
	return ctx
}

// WordRangeAt returns the range of the identifier at the cursor (same rules as CursorContextAt).
func WordRangeAt(content string, line, character int) (startLine, startChar, endLine, endChar int) {
	lineStr := lineAt(content, line)
	if lineStr == "" {
		return line, character, line, character
	}
	ctx := CursorContextAt(content, line, character)
	word := ctx.Word
	if word == "" {
		return line, character, line, character
	}
	// find word in line near character
	idx := strings.Index(lineStr, word)
	if idx < 0 {
		// fallback: scan backward for ident
		if character > len(lineStr) {
			character = len(lineStr)
		}
		s := character
		for s > 0 && isIdentByte(lineStr[s-1]) {
			s--
		}
		e := character
		for e < len(lineStr) && isIdentByte(lineStr[e]) {
			e++
		}
		return line, s, line, e
	}
	return line, idx, line, idx + len(word)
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
