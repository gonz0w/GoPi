package codeintel

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"forge/internal/execution"
	_ "modernc.org/sqlite"
)

const indexSchemaVersion = 3
const defaultIndexMaxFileBytes = 2 << 20
const defaultExternalSweepInterval = 5 * time.Second

type IndexOptions struct {
	Path                  string
	MaxFileBytes          int
	ExternalSweepInterval time.Duration
}

type Index struct {
	db                    *sql.DB
	path                  string
	workspace             string
	maxFileBytes          int
	mu                    sync.Mutex
	closed                bool
	dirty                 map[string]uint64
	dirtyGeneration       uint64
	lastFullSweep         time.Time
	externalSweepInterval time.Duration
	now                   func() time.Time
	generation            string
}

type indexedFile struct {
	language string
	size     int64
	mtimeNS  int64
	hash     string
}

func DefaultIndexPath(workspace string) (string, error) {
	root, err := canonicalWorkspace(workspace)
	if err != nil {
		return "", err
	}
	cache, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256([]byte(root))
	return filepath.Join(cache, "forge", "codeintel", hex.EncodeToString(sum[:16])+".db"), nil
}

func (c *Catalog) OpenIndex(ctx context.Context, options IndexOptions) error {
	if c == nil || c.workspace == "" {
		return fmt.Errorf("code index requires a workspace")
	}
	workspace, err := canonicalWorkspace(c.workspace)
	if err != nil {
		return err
	}
	path := options.Path
	if path == "" {
		path, err = DefaultIndexPath(workspace)
		if err != nil {
			return err
		}
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return err
	}
	db.SetMaxOpenConns(1)
	idx := &Index{
		db: db, path: path, workspace: workspace, maxFileBytes: options.MaxFileBytes,
		dirty: map[string]uint64{}, externalSweepInterval: options.ExternalSweepInterval, now: time.Now,
	}
	if idx.maxFileBytes <= 0 {
		idx.maxFileBytes = defaultIndexMaxFileBytes
	}
	if idx.externalSweepInterval <= 0 {
		idx.externalSweepInterval = defaultExternalSweepInterval
	}
	if err := idx.migrate(ctx); err != nil {
		_ = db.Close()
		return err
	}
	_ = os.Chmod(path, 0o600)
	if c.index != nil {
		_ = c.index.Close()
	}
	c.workspace = workspace
	c.index = idx
	return nil
}

func (c *Catalog) Close() error {
	if c == nil || c.index == nil {
		return nil
	}
	err := c.index.Close()
	c.index = nil
	return err
}

func (c *Catalog) Indexed() bool {
	return c != nil && c.index != nil
}

func (i *Index) Close() error {
	i.mu.Lock()
	defer i.mu.Unlock()
	if i.closed {
		return nil
	}
	i.closed = true
	return i.db.Close()
}

func (i *Index) migrate(ctx context.Context) error {
	var version int
	if err := i.db.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); err != nil {
		return err
	}
	if version < 0 || version > indexSchemaVersion {
		return fmt.Errorf("unsupported code index schema version %d", version)
	}
	statements := []string{
		"PRAGMA journal_mode=WAL",
		"PRAGMA busy_timeout=5000",
		`CREATE TABLE IF NOT EXISTS files (
			path TEXT PRIMARY KEY,
			language TEXT NOT NULL,
			size INTEGER NOT NULL,
			mtime_ns INTEGER NOT NULL,
			hash TEXT NOT NULL,
			content TEXT NOT NULL,
			indexed_at INTEGER NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS symbols (
			path TEXT NOT NULL,
			ordinal INTEGER NOT NULL,
			name TEXT NOT NULL,
			kind TEXT NOT NULL,
			line INTEGER NOT NULL,
			PRIMARY KEY(path, ordinal)
		)`,
		"CREATE INDEX IF NOT EXISTS symbols_name ON symbols(name, path, ordinal)",
		`CREATE TABLE IF NOT EXISTS refs (
			path TEXT NOT NULL,
			ordinal INTEGER NOT NULL,
			name TEXT NOT NULL,
			line INTEGER NOT NULL,
			PRIMARY KEY(path, ordinal)
		)`,
		"CREATE INDEX IF NOT EXISTS refs_name ON refs(name, path)",
		"CREATE VIRTUAL TABLE IF NOT EXISTS content_fts USING fts5(path UNINDEXED, content)",
	}
	for _, statement := range statements {
		if _, err := i.db.ExecContext(ctx, statement); err != nil {
			return err
		}
	}
	if version < 3 {
		// Invalidate both cache checks so the first sweep backfills unchanged files.
		tx, err := i.db.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		defer tx.Rollback()
		if version < 2 {
			if _, err := tx.ExecContext(ctx, "ALTER TABLE files ADD COLUMN facts TEXT NOT NULL DEFAULT '[]'"); err != nil {
				return err
			}
		}
		for _, stmt := range []string{
			"UPDATE files SET size=-1, hash='',facts='[]'",
			"PRAGMA user_version=3",
		} {
			if _, err := tx.ExecContext(ctx, stmt); err != nil {
				return err
			}
		}
		return tx.Commit()
	}
	return nil
}

// Refresh verifies file contents even when size and modification time match.
func (c *Catalog) Refresh(ctx context.Context) error {
	if c == nil || c.index == nil {
		return nil
	}
	return c.index.reconcile(ctx, c, c.runner)
}

// MarkDirty invalidates one managed path. The next indexed read refreshes it
// without requiring a full workspace walk.
func (c *Catalog) MarkDirty(path string) error {
	if c == nil || c.index == nil {
		return nil
	}
	return c.index.markDirty(path)
}

func (c *Catalog) RefreshPath(ctx context.Context, path string) error {
	if c == nil || c.index == nil {
		return nil
	}
	if !filepath.IsAbs(path) {
		path = filepath.Join(c.workspace, path)
	}
	return c.index.refreshPath(ctx, c, c.runner, path)
}

func (i *Index) reconcile(ctx context.Context, catalog *Catalog, runner execution.Runner) error {
	i.mu.Lock()
	defer i.mu.Unlock()
	return i.reconcileLocked(ctx, catalog, runner, true)
}

func (i *Index) reconcileLocked(ctx context.Context, catalog *Catalog, runner execution.Runner, verifyContent bool) error {
	if i.closed {
		return errors.New("code index is closed")
	}
	through := i.dirtyGeneration
	known, err := i.knownFiles(ctx)
	if err != nil {
		return err
	}
	seen := map[string]bool{}
	walkErr := filepath.WalkDir(i.workspace, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if entry.IsDir() {
			if path != i.workspace && excludedIndexDir(entry.Name()) {
				return filepath.SkipDir
			}
			return nil
		}
		language, _, ok := catalog.LangFor(path)
		if !ok {
			return nil
		}
		rel, err := filepath.Rel(i.workspace, path)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		seen[rel] = true
		info, err := entry.Info()
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() || info.Size() > int64(i.maxFileBytes) {
			return i.deleteFile(ctx, rel)
		}
		var matchingMetadataHash string
		cached, ok := known[rel]
		if ok && cached.language == language && cached.size == info.Size() && cached.mtimeNS == info.ModTime().UnixNano() {
			// A timed sweep must process dirty paths before clearing the queue.
			if !verifyContent && i.dirty[rel] == 0 {
				return nil
			}
			matchingMetadataHash = cached.hash
		}
		return i.updateFile(ctx, catalog, runner, path, rel, language, info, matchingMetadataHash)
	})
	if walkErr != nil {
		return walkErr
	}
	for path := range known {
		if !seen[path] {
			if err := i.deleteFile(ctx, path); err != nil {
				return err
			}
		}
	}
	i.lastFullSweep = i.now()
	for path, generation := range i.dirty {
		if generation <= through {
			delete(i.dirty, path)
		}
	}
	return nil
}

func (i *Index) refreshPath(ctx context.Context, catalog *Catalog, runner execution.Runner, path string) error {
	i.mu.Lock()
	defer i.mu.Unlock()
	return i.refreshPathLocked(ctx, catalog, runner, path)
}

func (i *Index) refreshPathLocked(ctx context.Context, catalog *Catalog, runner execution.Runner, path string) error {
	if i.closed {
		return errors.New("code index is closed")
	}
	abs, rel, excluded, err := i.normalizePath(path)
	if err != nil {
		return err
	}
	if excluded {
		return i.deleteFile(ctx, rel)
	}
	language, _, ok := catalog.LangFor(abs)
	if !ok {
		return i.deleteFile(ctx, rel)
	}
	info, err := os.Stat(abs)
	if errors.Is(err, os.ErrNotExist) {
		return i.deleteFile(ctx, rel)
	}
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() || info.Size() > int64(i.maxFileBytes) {
		return i.deleteFile(ctx, rel)
	}
	return i.updateFile(ctx, catalog, runner, abs, rel, language, info, "")
}

func (i *Index) markDirty(path string) error {
	i.mu.Lock()
	defer i.mu.Unlock()
	if i.closed {
		return errors.New("code index is closed")
	}
	_, rel, _, err := i.normalizePath(path)
	if err != nil {
		return err
	}
	i.dirtyGeneration++
	i.dirty[rel] = i.dirtyGeneration
	return nil
}

func (i *Index) ensureFresh(ctx context.Context, catalog *Catalog, runner execution.Runner) error {
	i.mu.Lock()
	defer i.mu.Unlock()
	if i.closed {
		return errors.New("code index is closed")
	}
	if i.lastFullSweep.IsZero() || i.now().Sub(i.lastFullSweep) >= i.externalSweepInterval {
		return i.reconcileLocked(ctx, catalog, runner, false)
	}
	paths := make([]string, 0, len(i.dirty))
	for path := range i.dirty {
		paths = append(paths, path)
	}
	sort.Strings(paths)
	for _, rel := range paths {
		generation := i.dirty[rel]
		if err := i.refreshPathLocked(ctx, catalog, runner, filepath.Join(i.workspace, filepath.FromSlash(rel))); err != nil {
			return err
		}
		if i.dirty[rel] == generation {
			delete(i.dirty, rel)
		}
	}
	return nil
}

func (i *Index) normalizePath(path string) (absolute, relative string, excluded bool, err error) {
	if !filepath.IsAbs(path) {
		path = filepath.Join(i.workspace, path)
	}
	absolute, err = filepath.Abs(path)
	if err != nil {
		return "", "", false, err
	}
	if resolved, resolveErr := filepath.EvalSymlinks(absolute); resolveErr == nil {
		absolute = resolved
	} else if parent, parentErr := filepath.EvalSymlinks(filepath.Dir(absolute)); parentErr == nil {
		absolute = filepath.Join(parent, filepath.Base(absolute))
	}
	relative, err = filepath.Rel(i.workspace, absolute)
	if err != nil || relative == ".." || strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
		return "", "", false, fmt.Errorf("path is outside indexed workspace: %s", path)
	}
	for _, component := range strings.Split(filepath.ToSlash(relative), "/") {
		if excludedIndexDir(component) {
			excluded = true
			break
		}
	}
	return absolute, filepath.ToSlash(relative), excluded, nil
}

func (i *Index) knownFiles(ctx context.Context) (map[string]indexedFile, error) {
	rows, err := i.db.QueryContext(ctx, "SELECT path,language,size,mtime_ns,hash FROM files")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]indexedFile{}
	for rows.Next() {
		var path string
		var file indexedFile
		if err := rows.Scan(&path, &file.language, &file.size, &file.mtimeNS, &file.hash); err != nil {
			return nil, err
		}
		out[path] = file
	}
	return out, rows.Err()
}

func (i *Index) updateFile(ctx context.Context, catalog *Catalog, runner execution.Runner, absolute, relative, language string, info fs.FileInfo, matchingMetadataHash string) error {
	content, err := os.ReadFile(absolute)
	if err != nil {
		return err
	}
	if bytes.IndexByte(content, 0) >= 0 {
		return i.deleteFile(ctx, relative)
	}
	sum := sha256.Sum256(content)
	hash := hex.EncodeToString(sum[:])
	if hash == matchingMetadataHash {
		return nil
	}
	var oldHash, oldLang string
	err = i.db.QueryRowContext(ctx, "SELECT hash,language FROM files WHERE path=?", relative).Scan(&oldHash, &oldLang)
	if err == nil && oldHash == hash && oldLang == language {
		_, err = i.db.ExecContext(ctx, "UPDATE files SET language=?,size=?,mtime_ns=? WHERE path=?", language, info.Size(), info.ModTime().UnixNano(), relative)
		return err
	}
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	parsed, err := catalog.extractFile(ctx, runner, language, absolute, content)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if _, strict := runner.(interface{ strictExecution() }); strict {
			return err
		}
		// Unsupported or unavailable fallback parsers should not prevent other
		// languages from being indexed. The file remains available to FTS.
		parsed = parsedFile{}
	}
	tx, err := i.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, statement := range []string{"DELETE FROM symbols WHERE path=?", "DELETE FROM refs WHERE path=?", "DELETE FROM content_fts WHERE path=?"} {
		if _, err := tx.ExecContext(ctx, statement, relative); err != nil {
			return err
		}
	}
	facts, err := json.Marshal(parsed.Facts)
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO files(path,language,size,mtime_ns,hash,content,indexed_at,facts)
		VALUES(?,?,?,?,?,?,?,?) ON CONFLICT(path) DO UPDATE SET language=excluded.language,size=excluded.size,
		mtime_ns=excluded.mtime_ns,hash=excluded.hash,content=excluded.content,indexed_at=excluded.indexed_at,facts=excluded.facts`,
		relative, language, info.Size(), info.ModTime().UnixNano(), hash, string(content), time.Now().UnixNano(), string(facts)); err != nil {
		return err
	}
	for ordinal, symbol := range parsed.Symbols {
		if _, err := tx.ExecContext(ctx, "INSERT INTO symbols(path,ordinal,name,kind,line) VALUES(?,?,?,?,?)", relative, ordinal, symbol.Name, symbol.Kind, symbol.Line); err != nil {
			return err
		}
	}
	for ordinal, ref := range parsed.References {
		if _, err := tx.ExecContext(ctx, "INSERT INTO refs(path,ordinal,name,line) VALUES(?,?,?,?)", relative, ordinal, ref.Name, ref.Line); err != nil {
			return err
		}
	}
	if _, err := tx.ExecContext(ctx, "INSERT INTO content_fts(path,content) VALUES(?,?)", relative, string(content)); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	i.generation = ""
	return nil
}

func (i *Index) deleteFile(ctx context.Context, path string) error {
	var existed int
	if err := i.db.QueryRowContext(ctx, "SELECT count(*) FROM files WHERE path=?", path).Scan(&existed); err != nil {
		return err
	}
	tx, err := i.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, statement := range []string{"DELETE FROM symbols WHERE path=?", "DELETE FROM refs WHERE path=?", "DELETE FROM content_fts WHERE path=?", "DELETE FROM files WHERE path=?"} {
		if _, err := tx.ExecContext(ctx, statement, path); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	if existed > 0 {
		i.generation = ""
	}
	return nil
}

func (c *Catalog) Generation(ctx context.Context) string {
	if c == nil || c.index == nil {
		return ""
	}
	if err := c.index.ensureFresh(ctx, c, c.runner); err != nil {
		return ""
	}
	i := c.index
	i.mu.Lock()
	defer i.mu.Unlock()
	if i.generation != "" {
		return i.generation
	}
	hash := sha256.New()
	fmt.Fprintf(hash, "schema:%d\n", indexSchemaVersion)
	rows, err := i.db.QueryContext(ctx, "SELECT path,hash FROM files ORDER BY path")
	if err != nil {
		return ""
	}
	defer rows.Close()
	for rows.Next() {
		var path, contentHash string
		if rows.Scan(&path, &contentHash) != nil {
			return ""
		}
		hash.Write([]byte(path))
		hash.Write([]byte{0})
		hash.Write([]byte(contentHash))
		hash.Write([]byte{'\n'})
	}
	if rows.Err() != nil {
		return ""
	}
	i.generation = "sha256:" + hex.EncodeToString(hash.Sum(nil))
	return i.generation
}

func (i *Index) symbolsForPath(ctx context.Context, path, displayPath string) ([]Symbol, error) {
	rows, err := i.db.QueryContext(ctx, "SELECT name,kind,line FROM symbols WHERE path=? ORDER BY ordinal", path)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Symbol
	for rows.Next() {
		var symbol Symbol
		if err := rows.Scan(&symbol.Name, &symbol.Kind, &symbol.Line); err != nil {
			return nil, err
		}
		symbol.File = displayPath
		out = append(out, symbol)
	}
	return out, rows.Err()
}

func (i *Index) allSymbols(ctx context.Context) ([]Symbol, error) {
	rows, err := i.db.QueryContext(ctx, "SELECT name,kind,path,line FROM symbols ORDER BY path,ordinal")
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
	return out, rows.Err()
}

func (i *Index) findSymbol(ctx context.Context, name string) ([]Symbol, error) {
	rows, err := i.db.QueryContext(ctx, "SELECT name,kind,path,line FROM symbols WHERE name=? ORDER BY path,ordinal", name)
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
	return out, rows.Err()
}

func canonicalWorkspace(path string) (string, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	if resolved, err := filepath.EvalSymlinks(abs); err == nil {
		abs = resolved
	}
	return filepath.Clean(abs), nil
}

func excludedIndexDir(name string) bool {
	switch name {
	case ".git", ".forge", "node_modules", "vendor", "dist", "build", "target", "__pycache__", ".venv", "venv":
		return true
	default:
		return false
	}
}
