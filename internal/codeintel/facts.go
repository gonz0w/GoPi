package codeintel

import (
	"strings"
	"unicode"

	treesitter "github.com/tree-sitter/go-tree-sitter"
)

const maxFactsPerFile = 4096
const maxFactNameBytes = 256

// Fact records syntax only. The graph decides whether a name identifies a definition.
type Fact struct {
	Predicate, Target, Caller string
	Line, CallerLine          int
	Indirect                  bool
}

// Only keep bounded names. Never copy argument lists, comments or expressions.
func factName(n *treesitter.Node, src []byte) string {
	if n == nil || n.HasError() || n.EndByte()-n.StartByte() > maxFactNameBytes {
		return ""
	}
	name := strings.Trim(n.Utf8Text(src), "\"'`<>")
	// URL userinfo and query credentials do not belong in graph labels.
	if strings.Contains(name, "//") || strings.Contains(name, "?") && strings.Contains(name, "/") {
		return ""
	}
	for _, r := range name {
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) && !strings.ContainsRune("._/@:$-!?+", r) {
			return ""
		}
	}
	return name
}

func appendSyntax(out []Fact, lang string, n *treesitter.Node, src []byte, caller string, callerLine int) []Fact {
	if len(out) >= maxFactsPerFile || len(caller) > maxFactNameBytes {
		return out
	}
	var target *treesitter.Node
	call := false
	switch n.Kind() {
	case "import_spec", "preproc_include":
		target = n.ChildByFieldName("path")
	case "use_declaration":
		target = n.ChildByFieldName("argument")
		if target != nil && target.Kind() == "use_as_clause" {
			target = target.ChildByFieldName("path")
		}
	case "import_from_statement":
		target = n.ChildByFieldName("module_name")
	case "import_statement":
		if lang == "python" {
			for i := uint(0); i < n.NamedChildCount() && len(out) < maxFactsPerFile; i++ {
				child := n.NamedChild(i)
				if child.Kind() == "aliased_import" {
					child = child.ChildByFieldName("name")
				}
				if child != nil && child.Kind() == "dotted_name" {
					if name := factName(child, src); name != "" {
						out = append(out, Fact{Predicate: "imports", Target: name, Line: int(child.StartPosition().Row) + 1})
					}
				}
			}
			return out
		}
		target = n.ChildByFieldName("source")
	case "call_expression", "call":
		call = true
		target = n.ChildByFieldName("function")
		if lang == "elixir" {
			target = n.ChildByFieldName("target")
			if target == nil || len(elixirDefinition(n, src)) > 0 {
				return out
			}
			if n.Parent() != nil && n.Parent().Kind() == "arguments" {
				parent := n.Parent().Parent()
				if parent != nil && parent.Kind() == "call" && len(elixirDefinition(parent, src)) > 0 {
					return out
				}
			}
			switch target.Utf8Text(src) {
			case "import", "require", "alias", "use":
				call = false
				target = nil
				for i := uint(0); i < n.NamedChildCount(); i++ {
					if args := n.NamedChild(i); args.Kind() == "arguments" {
						target = args.NamedChild(0)
						break
					}
				}
			}
		}
	default:
		return out
	}
	if target == nil || n.HasError() {
		return out
	}
	f := Fact{Predicate: "imports", Line: int(n.StartPosition().Row) + 1}
	if call {
		f.Predicate = "calls"
		f.Caller, f.CallerLine = caller, callerLine
		switch target.Kind() {
		case "identifier":
		case "selector_expression", "member_expression", "attribute", "field_expression", "dot", "scoped_identifier":
			f.Indirect = true
			if factName(target, src) == "" && target.NamedChildCount() > 0 {
				last := target.NamedChild(target.NamedChildCount() - 1)
				if !isIdentifier(lang, last.Kind()) {
					return out
				}
				target = last
			}
		default:
			return out
		}
	}
	f.Target = factName(target, src)
	if f.Target != "" {
		out = append(out, f)
	}
	return out
}
