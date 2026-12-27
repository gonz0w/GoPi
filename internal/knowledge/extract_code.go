package knowledge

import (
	"path/filepath"
	"strconv"
)

func extractCode(g *graph, files []IndexedFile, symbols []CodeSymbol) {
	for _, f := range files {
		if f.Path == "" {
			continue
		}
		g.addNode("file", f.Path, f.Path)
		pkg := filepath.Dir(f.Path)
		if pkg == "" {
			pkg = "."
		}
		g.addNode("package", pkg, pkg)
		g.addTriple("file", f.Path, "in_package", "package", pkg)
	}
	for _, sym := range symbols {
		if sym.File == "" || sym.Name == "" {
			continue
		}
		sid := sym.File + "#" + sym.Name + "@" + strconv.Itoa(sym.Line)
		g.addNode("symbol", sid, sym.Name)
		g.addTriple("file", sym.File, "contains", "symbol", sid)
	}
}
