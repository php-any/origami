package analysis

import (
	"strings"

	"github.com/php-any/origami/lexer"
	"github.com/php-any/origami/token"
)

// ScanSource extracts declarations using the shared lexer only.
// It never invokes the recursive-descent parser or node.GetValue.
func ScanSource(file, content string) FileSymbols {
	out := FileSymbols{File: file, Decls: nil}
	if content == "" {
		return out
	}

	tokens := lexer.NewLexer().Tokenize(content)
	ns := ""
	i := 0
	for i < len(tokens) {
		tok := tokens[i]
		switch tok.Type() {
		case token.NEWLINE:
			i++
			continue
		case token.NAMESPACE:
			name, next := readName(tokens, i+1)
			i = next
			if name != "" {
				ns = strings.TrimPrefix(name, "\\")
				out.Decls = append(out.Decls, Decl{
					Kind:      KindNamespace,
					Name:      ns,
					FQN:       ns,
					Namespace: ns,
					File:      file,
					Line:      tok.Line(),
					Character: tok.Pos(),
					EndLine:   tok.Line(),
					EndChar:   tok.Pos() + len(tok.Literal()),
				})
			}
			// skip optional ; or { ... }
			i = skipNamespaceTail(tokens, i)
		case token.CLASS, token.INTERFACE, token.TRAIT, token.ENUM:
			kind := kindFromToken(tok.Type())
			// skip modifiers already consumed if we landed on CLASS directly;
			// also accept abstract/final before class by scanning back is hard —
			// instead allow CLASS after modifiers by falling through from IDENT path.
			name, next := readName(tokens, i+1)
			i = next
			if name == "" {
				continue
			}
			fqn := qualify(ns, name)
			d := Decl{
				Kind:      kind,
				Name:      name,
				FQN:       fqn,
				Namespace: ns,
				File:      file,
				Line:      tok.Line(),
				Character: tok.Pos(),
				EndLine:   tok.Line(),
				EndChar:   tok.Pos() + len(name),
			}
			out.Decls = append(out.Decls, d)
			i = scanTypeBody(tokens, i, file, ns, fqn, &out)
		case token.ABSTRACT, token.FINAL, token.READONLY:
			// Peek ahead for class/function
			j := i + 1
			for j < len(tokens) && (tokens[j].Type() == token.NEWLINE || isVisibility(tokens[j].Type()) || tokens[j].Type() == token.STATIC || tokens[j].Type() == token.ABSTRACT || tokens[j].Type() == token.FINAL || tokens[j].Type() == token.READONLY) {
				j++
			}
			if j < len(tokens) && isTypeKeyword(tokens[j].Type()) {
				i = j
				continue
			}
			if j < len(tokens) && tokens[j].Type() == token.FUNC {
				i = j
				continue
			}
			i++
		case token.PUBLIC, token.PRIVATE, token.PROTECTED, token.STATIC:
			j := i + 1
			for j < len(tokens) && (tokens[j].Type() == token.NEWLINE || isVisibility(tokens[j].Type()) || tokens[j].Type() == token.STATIC || tokens[j].Type() == token.ABSTRACT || tokens[j].Type() == token.FINAL || tokens[j].Type() == token.READONLY) {
				j++
			}
			if j < len(tokens) && tokens[j].Type() == token.FUNC {
				i = j
				continue
			}
			if j < len(tokens) && isTypeKeyword(tokens[j].Type()) {
				i = j
				continue
			}
			i++
		case token.FUNC:
			name, next := readFunctionName(tokens, i+1)
			i = next
			if name == "" || name == "(" {
				// anonymous function — skip
				i = skipBalanced(tokens, i, token.LBRACE, token.RBRACE)
				continue
			}
			fqn := qualify(ns, name)
			out.Decls = append(out.Decls, Decl{
				Kind:      KindFunction,
				Name:      name,
				FQN:       fqn,
				Namespace: ns,
				File:      file,
				Line:      tok.Line(),
				Character: tok.Pos(),
				EndLine:   tok.Line(),
				EndChar:   tok.Pos() + len(name),
				Detail:    "function",
			})
			i = skipSignatureAndBody(tokens, i)
		case token.CONST:
			consts, next := readConstNames(tokens, i+1)
			i = next
			for _, cname := range consts {
				out.Decls = append(out.Decls, Decl{
					Kind:      KindConstant,
					Name:      cname,
					FQN:       qualify(ns, cname),
					Namespace: ns,
					File:      file,
					Line:      tok.Line(),
					Character: tok.Pos(),
					EndLine:   tok.Line(),
					EndChar:   tok.Pos() + len(cname),
				})
			}
		default:
			i++
		}
	}
	return out
}

func kindFromToken(t token.TokenType) Kind {
	switch t {
	case token.INTERFACE:
		return KindInterface
	case token.TRAIT:
		return KindTrait
	case token.ENUM:
		return KindEnum
	default:
		return KindClass
	}
}

func isTypeKeyword(t token.TokenType) bool {
	return t == token.CLASS || t == token.INTERFACE || t == token.TRAIT || t == token.ENUM
}

func isVisibility(t token.TokenType) bool {
	return t == token.PUBLIC || t == token.PRIVATE || t == token.PROTECTED
}

func qualify(ns, name string) string {
	name = strings.TrimPrefix(name, "\\")
	if ns == "" {
		return name
	}
	return ns + "\\" + name
}

func readName(tokens []lexer.Token, i int) (string, int) {
	i = skipNL(tokens, i)
	if i >= len(tokens) {
		return "", i
	}
	parts := make([]string, 0, 4)
	for i < len(tokens) {
		t := tokens[i]
		switch t.Type() {
		case token.NEWLINE:
			i++
			continue
		case token.IDENTIFIER, token.STRING:
			parts = append(parts, t.Literal())
			i++
		case token.NAMESPACE_SEPARATOR:
			i++
		default:
			return strings.Join(parts, "\\"), i
		}
		// stop if next is not separator/ident continuation handled above
		if i < len(tokens) && tokens[i].Type() != token.NAMESPACE_SEPARATOR && tokens[i].Type() != token.IDENTIFIER {
			break
		}
	}
	return strings.Join(parts, "\\"), i
}

func readFunctionName(tokens []lexer.Token, i int) (string, int) {
	i = skipNL(tokens, i)
	if i >= len(tokens) {
		return "", i
	}
	// function &name / function name
	if tokens[i].Type() == token.BIT_AND {
		i++
		i = skipNL(tokens, i)
	}
	if i < len(tokens) && tokens[i].Type() == token.IDENTIFIER {
		name := tokens[i].Literal()
		return name, i + 1
	}
	return "", i
}

func readConstNames(tokens []lexer.Token, i int) ([]string, int) {
	var names []string
	for i < len(tokens) {
		i = skipNL(tokens, i)
		if i >= len(tokens) {
			break
		}
		if tokens[i].Type() == token.IDENTIFIER {
			names = append(names, tokens[i].Literal())
			i++
		}
		i = skipNL(tokens, i)
		if i < len(tokens) && tokens[i].Type() == token.ASSIGN {
			// skip until comma or semicolon at depth 0
			depth := 0
			for i < len(tokens) {
				tt := tokens[i].Type()
				if tt == token.LPAREN || tt == token.LBRACE || tt == token.LBRACKET {
					depth++
				} else if tt == token.RPAREN || tt == token.RBRACE || tt == token.RBRACKET {
					if depth > 0 {
						depth--
					}
				} else if depth == 0 && (tt == token.COMMA || tt == token.SEMICOLON) {
					break
				}
				i++
			}
		}
		i = skipNL(tokens, i)
		if i < len(tokens) && tokens[i].Type() == token.COMMA {
			i++
			continue
		}
		break
	}
	return names, i
}

func skipNL(tokens []lexer.Token, i int) int {
	for i < len(tokens) && tokens[i].Type() == token.NEWLINE {
		i++
	}
	return i
}

func skipNamespaceTail(tokens []lexer.Token, i int) int {
	i = skipNL(tokens, i)
	if i < len(tokens) && tokens[i].Type() == token.SEMICOLON {
		return i + 1
	}
	if i < len(tokens) && tokens[i].Type() == token.LBRACE {
		return skipBalanced(tokens, i, token.LBRACE, token.RBRACE)
	}
	return i
}

func skipSignatureAndBody(tokens []lexer.Token, i int) int {
	i = skipNL(tokens, i)
	// skip (...)
	if i < len(tokens) && tokens[i].Type() == token.LPAREN {
		i = skipBalanced(tokens, i, token.LPAREN, token.RPAREN)
	}
	i = skipNL(tokens, i)
	// return type : Foo
	if i < len(tokens) && tokens[i].Type() == token.COLON {
		i++
		_, i = readName(tokens, i)
	}
	i = skipNL(tokens, i)
	if i < len(tokens) && tokens[i].Type() == token.LBRACE {
		return skipBalanced(tokens, i, token.LBRACE, token.RBRACE)
	}
	if i < len(tokens) && tokens[i].Type() == token.SEMICOLON {
		return i + 1
	}
	return i
}

func skipBalanced(tokens []lexer.Token, i int, open, close token.TokenType) int {
	if i >= len(tokens) || tokens[i].Type() != open {
		return i
	}
	depth := 0
	for i < len(tokens) {
		t := tokens[i].Type()
		if t == open {
			depth++
		} else if t == close {
			depth--
			if depth == 0 {
				return i + 1
			}
		}
		i++
	}
	return i
}

// scanTypeBody walks a class/interface/trait/enum body for methods/constants.
func scanTypeBody(tokens []lexer.Token, i int, file, ns, container string, out *FileSymbols) int {
	// skip extends / implements lists
	for i < len(tokens) {
		i = skipNL(tokens, i)
		if i >= len(tokens) {
			return i
		}
		switch tokens[i].Type() {
		case token.EXTENDS, token.IMPLEMENTS:
			i++
			for {
				_, i = readName(tokens, i)
				i = skipNL(tokens, i)
				if i < len(tokens) && tokens[i].Type() == token.COMMA {
					i++
					continue
				}
				break
			}
		case token.LBRACE:
			goto body
		case token.SEMICOLON:
			return i + 1
		default:
			return i
		}
	}
body:
	if i >= len(tokens) || tokens[i].Type() != token.LBRACE {
		return i
	}
	i++ // enter body
	depth := 1
	for i < len(tokens) && depth > 0 {
		tok := tokens[i]
		if tok.Type() == token.LBRACE {
			depth++
			i++
			continue
		}
		if tok.Type() == token.RBRACE {
			depth--
			i++
			continue
		}
		if depth != 1 {
			i++
			continue
		}
		switch tok.Type() {
		case token.NEWLINE:
			i++
		case token.PUBLIC, token.PRIVATE, token.PROTECTED, token.STATIC, token.ABSTRACT, token.FINAL, token.READONLY:
			i++
		case token.FUNC:
			name, next := readFunctionName(tokens, i+1)
			i = next
			if name != "" {
				out.Decls = append(out.Decls, Decl{
					Kind:      KindMethod,
					Name:      name,
					FQN:       container + "::" + name,
					Namespace: ns,
					Container: container,
					File:      file,
					Line:      tok.Line(),
					Character: tok.Pos(),
					EndLine:   tok.Line(),
					EndChar:   tok.Pos() + len(name),
					Detail:    "method of " + container,
				})
			}
			i = skipSignatureAndBody(tokens, i)
		case token.CONST:
			consts, next := readConstNames(tokens, i+1)
			i = next
			for _, cname := range consts {
				out.Decls = append(out.Decls, Decl{
					Kind:      KindConstant,
					Name:      cname,
					FQN:       container + "::" + cname,
					Namespace: ns,
					Container: container,
					File:      file,
					Line:      tok.Line(),
					Character: tok.Pos(),
					EndLine:   tok.Line(),
					EndChar:   tok.Pos() + len(cname),
				})
			}
		case token.USE:
			// trait use inside class — skip until ;
			for i < len(tokens) && tokens[i].Type() != token.SEMICOLON && tokens[i].Type() != token.RBRACE {
				i++
			}
			if i < len(tokens) && tokens[i].Type() == token.SEMICOLON {
				i++
			}
		default:
			i++
		}
	}
	return i
}
