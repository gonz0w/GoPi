package knowledge

import (
	"path/filepath"
	"strconv"
)

type CodeFact struct {
	Predicate, Target, Caller string
	Line, CallerLine          int
	Indirect                  bool
}

func symbolID(path, name string, line int) string {
	return path + "#" + name + "@" + strconv.Itoa(line)
}

func extractCode(g *graph, files []IndexedFile, symbols []CodeSymbol) {
	for _, f := range files {
		if f.Path == "" {
			continue
		}
		g.addNode("file", f.Path, f.Path)
		pkg := filepath.Dir(f.Path)
		g.addNode("package", pkg, pkg)
		g.addTriple("file", f.Path, "in_package", "package", pkg, citation{Source: f.Path, Confidence: Extracted})
	}
	type key struct{ file, name string }
	defs := map[key][]string{}
	for _, sym := range symbols {
		if sym.File == "" || sym.Name == "" {
			continue
		}
		sid := symbolID(sym.File, sym.Name, sym.Line)
		g.addNode("symbol", sid, sym.Name)
		g.addTriple("file", sym.File, "contains", "symbol", sid, citation{Source: sym.File, Line: sym.Line, Confidence: Extracted})
		k := key{sym.File, sym.Name}
		defs[k] = append(defs[k], sid)
	}
	for _, file := range files {
		for _, fact := range file.Facts {
			if file.Path == "" || fact.Line < 1 || fact.Target == "" {
				continue
			}
			sourceType, source := "file", file.Path
			targetType, target := "module", file.Language+":"+fact.Target
			ev := citation{Source: file.Path, Line: fact.Line, Confidence: Extracted}
			switch fact.Predicate {
			case "imports":
			case "calls":
				if fact.Caller != "" {
					sourceType, source = "symbol", symbolID(file.Path, fact.Caller, fact.CallerLine)
				}
				// A single same-file name is a hint, never proof of runtime binding.
				matches := defs[key{file.Path, fact.Target}]
				targetType = "reference"
				switch {
				case fact.Indirect || len(matches) > 1:
					ev.Confidence = Ambiguous
				case len(matches) == 1:
					targetType, target = "symbol", matches[0]
					ev.Confidence = Inferred
				}
			default:
				continue
			}
			g.addNode(targetType, target, fact.Target)
			g.addTriple(sourceType, source, fact.Predicate, targetType, target, ev)
		}
	}
}
