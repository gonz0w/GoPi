package codeintel

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"

	treesitter "github.com/tree-sitter/go-tree-sitter"
	cgrammar "github.com/tree-sitter/tree-sitter-c/bindings/go"
	elixir "github.com/tree-sitter/tree-sitter-elixir/bindings/go"
	gogrammar "github.com/tree-sitter/tree-sitter-go/bindings/go"
	javascript "github.com/tree-sitter/tree-sitter-javascript/bindings/go"
	python "github.com/tree-sitter/tree-sitter-python/bindings/go"
	rust "github.com/tree-sitter/tree-sitter-rust/bindings/go"
	typescript "github.com/tree-sitter/tree-sitter-typescript/bindings/go"
)

type Reference struct {
	Name string
	Line int
}

type parsedFile struct {
	Symbols    []Symbol
	References []Reference
	Facts      []Fact
	spans      []declarationSpan
}

type definition struct {
	name *treesitter.Node
	kind string
}

var definitionRules = map[string]map[string][2]string{
	"go": {
		"function_declaration": {"func", "name"}, "method_declaration": {"method", "name"},
		"type_spec": {"type", "name"}, "var_spec": {"var", "name"}, "const_spec": {"const", "name"},
	},
	"typescript": {
		"function_declaration": {"func", "name"}, "generator_function_declaration": {"func", "name"},
		"function_signature": {"func", "name"}, "method_definition": {"method", "name"},
		"method_signature": {"method", "name"}, "abstract_method_signature": {"method", "name"},
		"class_declaration": {"class", "name"}, "abstract_class_declaration": {"class", "name"},
		"interface_declaration": {"interface", "name"}, "type_alias_declaration": {"type", "name"},
		"enum_declaration": {"enum", "name"}, "module": {"module", "name"}, "variable_declarator": {"var", "name"},
	},
	"javascript": {
		"function_declaration": {"func", "name"}, "generator_function_declaration": {"func", "name"},
		"method_definition": {"method", "name"}, "class_declaration": {"class", "name"},
		"variable_declarator": {"var", "name"},
	},
	"rust": {
		"function_item": {"func", "name"}, "struct_item": {"struct", "name"}, "enum_item": {"enum", "name"},
		"union_item": {"union", "name"}, "trait_item": {"trait", "name"}, "type_item": {"type", "name"},
		"const_item": {"const", "name"}, "static_item": {"static", "name"}, "mod_item": {"module", "name"},
		"macro_definition": {"macro", "name"},
	},
	"python": {
		"function_definition": {"func", "name"}, "class_definition": {"class", "name"},
	},
	"c": {
		"function_definition": {"func", "name"}, "type_definition": {"type", "name"},
		"struct_specifier": {"struct", "name"}, "union_specifier": {"union", "name"}, "enum_specifier": {"enum", "name"},
	},
}

func parseTreeSitter(ctx context.Context, language, path string, source []byte) (parsedFile, error) {
	grammar := grammarFor(language, path)
	if grammar == nil {
		return parsedFile{}, fmt.Errorf("no tree-sitter grammar for %s", language)
	}
	parser := treesitter.NewParser()
	defer parser.Close()
	if err := parser.SetLanguage(grammar); err != nil {
		return parsedFile{}, err
	}
	// ParseCtx starts a cancellation goroutine that can outlive parser.Close.
	tree := parser.ParseWithOptions(func(offset int, _ treesitter.Point) []byte {
		if ctx.Err() != nil || offset >= len(source) {
			return nil
		}
		return source[offset:min(offset+32*1024, len(source))]
	}, nil, nil)
	if tree == nil {
		if err := ctx.Err(); err != nil {
			return parsedFile{}, err
		}
		return parsedFile{}, fmt.Errorf("tree-sitter returned no tree")
	}
	defer tree.Close()

	out := parsedFile{}
	definitions := map[[2]uint]bool{}
	seenSymbols := map[[2]uint]bool{}
	var walk func(*treesitter.Node, string, int)
	walk = func(node *treesitter.Node, caller string, callerLine int) {
		if node == nil || ctx.Err() != nil {
			return
		}
		for _, def := range definitionsFor(language, node, source) {
			if def.name == nil {
				continue
			}
			key := [2]uint{def.name.StartByte(), def.name.EndByte()}
			definitions[key] = true
			if seenSymbols[key] {
				continue
			}
			name := strings.TrimSpace(def.name.Utf8Text(source))
			if name == "" {
				continue
			}
			seenSymbols[key] = true
			if def.kind == "func" || def.kind == "method" {
				caller = name
				callerLine = int(def.name.StartPosition().Row) + 1
			}
			out.spans = append(out.spans, spanOf(node))
			out.Symbols = append(out.Symbols, Symbol{
				Name: name, Kind: def.kind, File: path, Line: int(def.name.StartPosition().Row) + 1,
			})
		}
		if isIdentifier(language, node.Kind()) {
			key := [2]uint{node.StartByte(), node.EndByte()}
			if !definitions[key] {
				name := strings.TrimSpace(node.Utf8Text(source))
				if name != "" {
					out.References = append(out.References, Reference{Name: name, Line: int(node.StartPosition().Row) + 1})
				}
			}
		}
		out.Facts = appendSyntax(out.Facts, language, node, source, caller, callerLine)
		for i := uint(0); i < node.NamedChildCount(); i++ {
			walk(node.NamedChild(i), caller, callerLine)
		}
	}
	walk(tree.RootNode(), "", 0)
	if err := ctx.Err(); err != nil {
		return parsedFile{}, err
	}
	return out, nil
}

func grammarFor(language, path string) *treesitter.Language {
	switch language {
	case "go":
		return treesitter.NewLanguage(gogrammar.Language())
	case "typescript":
		if strings.EqualFold(filepath.Ext(path), ".tsx") {
			return treesitter.NewLanguage(typescript.LanguageTSX())
		}
		return treesitter.NewLanguage(typescript.LanguageTypescript())
	case "javascript":
		return treesitter.NewLanguage(javascript.Language())
	case "rust":
		return treesitter.NewLanguage(rust.Language())
	case "elixir":
		return treesitter.NewLanguage(elixir.Language())
	case "c":
		return treesitter.NewLanguage(cgrammar.Language())
	case "python":
		return treesitter.NewLanguage(python.Language())
	default:
		return nil
	}
}

func definitionsFor(language string, node *treesitter.Node, source []byte) []definition {
	typeName := node.Kind()
	if language == "elixir" && typeName == "call" {
		return elixirDefinition(node, source)
	}

	kind, field := definitionRule(language, typeName)
	if kind == "" {
		return nil
	}
	var names []treesitter.Node
	for i := uint(0); i < node.NamedChildCount(); i++ {
		if node.FieldNameForNamedChild(uint32(i)) == field {
			if name := node.NamedChild(i); name != nil {
				names = append(names, *name)
			}
		}
	}
	if len(names) == 0 && language == "c" && (typeName == "function_definition" || typeName == "type_definition") {
		if declarator := node.ChildByFieldName("declarator"); declarator != nil {
			if name := firstIdentifier(language, declarator); name != nil {
				names = append(names, *name)
			}
		}
	}
	out := make([]definition, 0, len(names))
	for i := range names {
		name := &names[i]
		if !isIdentifier(language, name.Kind()) {
			name = firstIdentifier(language, name)
		}
		if name != nil {
			out = append(out, definition{name: name, kind: kind})
		}
	}
	return out
}

func definitionRule(language, node string) (kind, field string) {
	if rule, ok := definitionRules[language][node]; ok {
		return rule[0], rule[1]
	}
	return "", ""
}

func elixirDefinition(node *treesitter.Node, source []byte) []definition {
	target := node.ChildByFieldName("target")
	if target == nil || target.Kind() != "identifier" {
		return nil
	}
	keyword := target.Utf8Text(source)
	kind := ""
	switch keyword {
	case "defmodule", "defprotocol", "defimpl":
		kind = "module"
	case "def", "defp", "defdelegate", "defguard", "defguardp", "defmacro", "defmacrop", "defn", "defnp":
		kind = "func"
	default:
		return nil
	}
	arguments := node.ChildByFieldName("arguments")
	if arguments == nil {
		for i := uint(0); i < node.NamedChildCount(); i++ {
			child := node.NamedChild(i)
			if child != nil && child.Kind() == "arguments" {
				arguments = child
				break
			}
		}
	}
	if arguments == nil {
		return nil
	}
	for i := uint(0); i < arguments.NamedChildCount(); i++ {
		candidate := arguments.NamedChild(i)
		if candidate == nil {
			continue
		}
		if kind == "module" && candidate.Kind() == "alias" {
			return []definition{{name: candidate, kind: kind}}
		}
		if candidate.Kind() == "identifier" {
			return []definition{{name: candidate, kind: kind}}
		}
		if candidate.Kind() == "call" {
			if name := candidate.ChildByFieldName("target"); name != nil {
				return []definition{{name: name, kind: kind}}
			}
		}
		if name := firstIdentifier("elixir", candidate); name != nil {
			return []definition{{name: name, kind: kind}}
		}
	}
	return nil
}

func firstIdentifier(language string, node *treesitter.Node) *treesitter.Node {
	if node == nil {
		return nil
	}
	if isIdentifier(language, node.Kind()) {
		return node
	}
	for i := uint(0); i < node.NamedChildCount(); i++ {
		if found := firstIdentifier(language, node.NamedChild(i)); found != nil {
			return found
		}
	}
	return nil
}

func isIdentifier(language, kind string) bool {
	switch kind {
	case "identifier", "type_identifier", "field_identifier", "property_identifier", "shorthand_property_identifier_pattern", "alias", "constant":
		return true
	default:
		return false
	}
}
