// Package analysis implements an LSP-side declaration index that never
// executes Origami AST nodes and never taxes the runtime parser hot path.
//
// Design constraints (must hold):
//   - Do not add InLSP / AnalysisMode branches to lexer/parser/node hot loops.
//   - Prefer lexer tokenization + brace-aware declaration scanning.
//   - Optional full parse (if used by the server) must stay in the LSP process
//     with an external deadline; this package itself does not call GetValue.
package analysis

// Kind classifies a top-level or member declaration.
type Kind int

const (
	KindNamespace Kind = iota
	KindClass
	KindInterface
	KindTrait
	KindEnum
	KindFunction
	KindMethod
	KindConstant
	KindProperty
	KindUseImport
	KindVariable
)

func (k Kind) String() string {
	switch k {
	case KindNamespace:
		return "namespace"
	case KindClass:
		return "class"
	case KindInterface:
		return "interface"
	case KindTrait:
		return "trait"
	case KindEnum:
		return "enum"
	case KindFunction:
		return "function"
	case KindMethod:
		return "method"
	case KindConstant:
		return "constant"
	case KindProperty:
		return "property"
	case KindUseImport:
		return "use"
	case KindVariable:
		return "variable"
	default:
		return "unknown"
	}
}

// Decl is a scanned declaration. Positions are 0-based UTF-16-unaware byte
// columns from the lexer (good enough for navigation; refine later if needed).
type Decl struct {
	Kind       Kind
	Name       string // short name
	FQN        string // namespace\Name or Name
	Namespace  string
	Container  string // owning class FQN for methods
	File       string // absolute path or URI key
	Line       int    // 0-based
	Character  int    // 0-based
	EndLine    int
	EndChar    int
	Detail     string // optional signature hint
}

// UseImport is a file-level use statement.
type UseImport struct {
	Alias     string // empty → last segment of FQN
	FQN       string
	Line      int
	Character int
	EndLine   int
	EndChar   int
}

// VarHint records a heuristic type for a local variable (LSP-only, not runtime).
type VarHint struct {
	Name      string // without $
	TypeFQN   string
	Line      int
	Character int
}

// FileSymbols holds declarations extracted from one buffer.
type FileSymbols struct {
	File       string
	Version    int32
	Namespace  string
	Uses       []UseImport
	VarHints   []VarHint
	Decls      []Decl
	DiagTokens []LexDiag // lexical / light syntax issues from scan
	RefSites   []RefSite // type/function references for undefined checks
}

// RefSite marks a name reference location in a file.
type RefSite struct {
	IsType    bool
	Name      string
	Line      int
	Character int
	EndLine   int
	EndChar   int
}
