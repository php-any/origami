package analysis

import (
	"strings"
)

// ResolveDecls finds index declarations for a cursor context within a file.
func ResolveDecls(idx *Index, fs FileSymbols, ctx CursorContext) []Decl {
	if idx == nil || ctx.Word == "" && ctx.Member == "" {
		return nil
	}
	word := ctx.Word
	if ctx.Member != "" {
		word = ctx.Member
	}

	// Static method/property: Type::member
	if ctx.Access == "::" && ctx.StaticType != "" {
		typeFQN := qualifyTypeName(fs, ctx.StaticType)
		if m := idx.LookupFQN(typeFQN + "::" + word); len(m) > 0 {
			return m
		}
		if m := idx.LookupName(word); len(m) > 0 {
			var out []Decl
			for _, d := range m {
				if strings.EqualFold(d.Container, typeFQN) {
					out = append(out, d)
				}
			}
			if len(out) > 0 {
				return out
			}
		}
		// type definition itself when word is typename
		if ctx.Member == "" {
			return resolveTypeName(idx, fs, ctx.StaticType)
		}
	}

	// Instance member ->
	if ctx.Access == "->" && word != "" {
		typeFQN := receiverTypeFQN(fs, ctx.Receiver)
		if typeFQN != "" {
			if m := idx.LookupFQN(typeFQN + "::" + word); len(m) > 0 {
				return m
			}
			for _, d := range idx.MethodsOf(typeFQN) {
				if strings.EqualFold(d.Name, word) {
					return []Decl{d}
				}
			}
			for _, d := range idx.PropertiesOf(typeFQN) {
				if strings.EqualFold(d.Name, word) {
					return []Decl{d}
				}
			}
		}
		return nil
	}

	// Variable: only hints in same file
	if strings.HasPrefix(word, "$") {
		vname := strings.TrimPrefix(word, "$")
		for _, v := range fs.VarHints {
			if v.Name == vname && v.TypeFQN != "" {
				return resolveTypeName(idx, fs, v.TypeFQN)
			}
		}
		return nil
	}

	// Full qualified or short type/function name
	if strings.Contains(word, "\\") {
		if d := idx.LookupFQN(word); len(d) > 0 {
			return d
		}
	}
	if d := idx.LookupFQN(qualifyName(fs, word)); len(d) > 0 {
		return d
	}
	// use alias
	for _, u := range fs.Uses {
		alias := u.Alias
		if alias == "" {
			alias = shortName(u.FQN)
		}
		if strings.EqualFold(alias, word) {
			return idx.LookupFQN(u.FQN)
		}
	}
	if d := idx.LookupName(word); len(d) > 0 {
		return d
	}
	return nil
}

func qualifyName(fs FileSymbols, name string) string {
	name = strings.TrimPrefix(name, "\\")
	if strings.Contains(name, "\\") {
		return name
	}
	if fs.Namespace == "" {
		return name
	}
	return fs.Namespace + "\\" + name
}

func qualifyTypeName(fs FileSymbols, name string) string {
	name = strings.TrimPrefix(name, "\\")
	if strings.Contains(name, "\\") {
		return name
	}
	for _, u := range fs.Uses {
		alias := u.Alias
		if alias == "" {
			alias = shortName(u.FQN)
		}
		if strings.EqualFold(alias, name) {
			return u.FQN
		}
	}
	if fs.Namespace != "" {
		return fs.Namespace + "\\" + name
	}
	return name
}

func resolveTypeName(idx *Index, fs FileSymbols, name string) []Decl {
	fqn := qualifyTypeName(fs, name)
	if d := idx.LookupFQN(fqn); len(d) > 0 {
		return d
	}
	return idx.LookupName(shortName(fqn))
}

func receiverTypeFQN(fs FileSymbols, recv string) string {
	recv = strings.TrimSpace(recv)
	if recv == "" {
		return ""
	}
	if recv == "$this" {
		// enclosing class: pick last class decl that contains receiver line — callers pass line via Context enrichment
		return ""
	}
	if strings.HasPrefix(recv, "$") {
		vname := strings.TrimPrefix(recv, "$")
		for _, v := range fs.VarHints {
			if v.Name == vname {
				return qualifyTypeName(fs, v.TypeFQN)
			}
		}
		return ""
	}
	// expression ended with new ClassName
	if strings.HasPrefix(recv, "new ") {
		tname := strings.TrimSpace(strings.TrimPrefix(recv, "new "))
		if i := strings.Index(tname, "("); i >= 0 {
			tname = tname[:i]
		}
		return qualifyTypeName(fs, strings.TrimSpace(tname))
	}
	return qualifyTypeName(fs, recv)
}

// EnclosingClassFQN returns the class FQN containing line (0-based), if any.
func (fs FileSymbols) EnclosingClassFQN(line int) string {
	var best string
	bestLine := -1
	for _, d := range fs.Decls {
		if d.Kind != KindClass && d.Kind != KindTrait && d.Kind != KindEnum {
			continue
		}
		if d.Line <= line && d.Line >= bestLine {
			bestLine = d.Line
			best = d.FQN
		}
	}
	return best
}

// ResolveDeclsAt combines cursor context with enclosing class for $this.
func ResolveDeclsAt(idx *Index, fs FileSymbols, line, character int, content string) []Decl {
	ctx := CursorContextAt(content, line, character)
	if strings.EqualFold(strings.TrimSpace(ctx.Receiver), "$this") || ctx.Receiver == "$this" {
		if fqn := fs.EnclosingClassFQN(line); fqn != "" {
			word := ctx.Member
			if word == "" {
				word = ctx.Word
			}
			if word != "" {
				if m := idx.LookupFQN(fqn + "::" + word); len(m) > 0 {
					return m
				}
				for _, d := range idx.MethodsOf(fqn) {
					if strings.EqualFold(d.Name, word) {
						return []Decl{d}
					}
				}
			}
		}
	}
	return ResolveDecls(idx, fs, ctx)
}