package codeintel

import (
	"context"
	"encoding/json"
	"sort"
)

// FileMeta is indexed file identity without source text.
type FileMeta struct {
	Path     string
	Language string
	Hash     string
}

// Files returns path, language, and hash for each indexed file.
// It does not return file bodies.
func (c *Catalog) Files(ctx context.Context) ([]FileMeta, error) {
	if c == nil || c.index == nil {
		return []FileMeta{}, nil
	}
	if err := c.index.ensureFresh(ctx, c, c.runner); err != nil {
		return nil, err
	}
	known, err := c.index.knownFiles(ctx)
	if err != nil {
		return nil, err
	}
	paths := make([]string, 0, len(known))
	for path := range known {
		paths = append(paths, path)
	}
	sort.Strings(paths)
	out := make([]FileMeta, 0, len(paths))
	for _, path := range paths {
		file := known[path]
		out = append(out, FileMeta{Path: path, Language: file.language, Hash: file.hash})
	}
	return out, nil
}

// Symbols returns definition rows (name, kind, file, line).
// It does not query identifier-mention tables.
func (c *Catalog) Symbols(ctx context.Context) ([]Symbol, error) {
	if c == nil || c.index == nil {
		return []Symbol{}, nil
	}
	if err := c.index.ensureFresh(ctx, c, c.runner); err != nil {
		return nil, err
	}
	return c.index.allSymbols(ctx)
}

// SymbolsFor returns definition rows for one workspace-relative path.
func (c *Catalog) SymbolsFor(ctx context.Context, path string) ([]Symbol, error) {
	if c == nil || c.index == nil {
		return []Symbol{}, nil
	}
	if err := c.index.ensureFresh(ctx, c, c.runner); err != nil {
		return nil, err
	}
	_, rel, excluded, err := c.index.normalizePath(path)
	if err != nil {
		return nil, err
	}
	if excluded {
		return []Symbol{}, nil
	}
	rows, err := c.index.db.QueryContext(ctx, "SELECT name,kind,path,line FROM symbols WHERE path=? ORDER BY ordinal", rel)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Symbol
	for rows.Next() {
		var symbol Symbol
		if err := rows.Scan(&symbol.Name, &symbol.Kind, &symbol.File, &symbol.Line); err != nil {
			return nil, err
		}
		out = append(out, symbol)
	}
	if out == nil {
		out = []Symbol{}
	}
	return out, rows.Err()
}

type GraphFile struct {
	FileMeta
	Facts []Fact
}

// GraphFiles returns syntax facts for the supplied relative paths, or all files
// when no paths are specified. File bodies remain in the index.
func (c *Catalog) GraphFiles(ctx context.Context, paths ...string) ([]GraphFile, error) {
	if c == nil || c.index == nil {
		return []GraphFile{}, nil
	}
	if err := c.index.ensureFresh(ctx, c, c.runner); err != nil {
		return nil, err
	}
	query := "SELECT path,language,hash,facts FROM files"
	var args []any
	if len(paths) > 0 {
		data, err := json.Marshal(paths)
		if err != nil {
			return nil, err
		}
		query += " WHERE path IN (SELECT value FROM json_each(?))"
		args = append(args, string(data))
	}
	rows, err := c.index.db.QueryContext(ctx, query+" ORDER BY path", args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []GraphFile{}
	for rows.Next() {
		var f GraphFile
		var data string
		if err := rows.Scan(&f.Path, &f.Language, &f.Hash, &data); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(data), &f.Facts); err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	return out, rows.Err()
}
