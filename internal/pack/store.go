package pack

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"forge/internal/ferr"
	"forge/internal/id"
	"gopkg.in/yaml.v3"
)

type Item map[string]any

type ListDoc struct {
	Items []Item `yaml:"items"`
}

func ResolvePath(workspace, path string) string {
	if path == "" {
		path = ".forge/list.yaml"
	}
	if filepath.IsAbs(path) {
		return path
	}
	return filepath.Join(workspace, path)
}

func LoadList(path string) (*ListDoc, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return &ListDoc{}, nil
		}
		return nil, err
	}
	var d ListDoc
	if err := yaml.Unmarshal(raw, &d); err != nil {
		return nil, ferr.Config("list", err.Error())
	}
	if d.Items == nil {
		d.Items = []Item{}
	}
	return &d, nil
}

func (d *ListDoc) Save(path string) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	raw, err := yaml.Marshal(d)
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".forge-list-*")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	defer os.Remove(tmpPath)
	if err := tmp.Chmod(0o644); err != nil {
		_ = tmp.Close()
		return err
	}
	if _, err := tmp.Write(raw); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpPath, path); err != nil {
		return err
	}
	if dirHandle, err := os.Open(dir); err == nil {
		_ = dirHandle.Sync()
		_ = dirHandle.Close()
	}
	return nil
}

func (d *ListDoc) Sorted(field string) []Item {
	out := append([]Item{}, d.Items...)
	if field == "" {
		field = "priority"
	}
	sort.SliceStable(out, func(i, j int) bool {
		return asFloat(out[i][field]) < asFloat(out[j][field])
	})
	return out
}

func (d *ListDoc) Get(idField, id string) (Item, int, bool) {
	for i, it := range d.Items {
		if fmt.Sprint(it[idField]) == id {
			return it, i, true
		}
	}
	return nil, -1, false
}

func (d *ListDoc) Add(v View, fields map[string]string) Item {
	it := Item{}
	for k, val := range v.Defaults {
		it[k] = val
	}
	for k, val := range fields {
		if val != "" {
			it[k] = val
		}
	}
	idField := v.Source.IDField
	if idField == "" {
		idField = "id"
	}
	if fmt.Sprint(it[idField]) == "" || it[idField] == nil {
		prefix := v.IDPrefix
		if prefix == "" {
			prefix = "bl"
		}
		it[idField] = prefix + "-" + id.New()[:4]
	}
	if it["created"] == nil {
		it["created"] = time.Now().UTC().Format(time.RFC3339)
	}
	if v.Source.Sort != "" && it[v.Source.Sort] == nil {
		it[v.Source.Sort] = float64(len(d.Items) + 1)
	}
	d.Items = append(d.Items, it)
	d.resequence(v.Source.Sort)
	return it
}

func (d *ListDoc) Remove(idField, id string) bool {
	_, i, ok := d.Get(idField, id)
	if !ok {
		return false
	}
	d.Items = append(d.Items[:i], d.Items[i+1:]...)
	return true
}

func (d *ListDoc) Set(idField, id, field string, value any) bool {
	it, i, ok := d.Get(idField, id)
	if !ok {
		return false
	}
	it[field] = value
	d.Items[i] = it
	return true
}

func (d *ListDoc) Append(idField, id, field, value string) bool {
	it, i, ok := d.Get(idField, id)
	if !ok {
		return false
	}
	var list []any
	switch t := it[field].(type) {
	case []any:
		list = append([]any{}, t...)
	case []string:
		for _, s := range t {
			list = append(list, s)
		}
	case string:
		if t != "" {
			list = append(list, t)
		}
	}
	for _, x := range list {
		if fmt.Sprint(x) == value {
			d.Items[i] = it
			return true
		}
	}
	it[field] = append(list, value)
	d.Items[i] = it
	return true
}

func (d *ListDoc) Reorder(idField, id, field string, delta int) bool {
	if field == "" {
		field = "priority"
	}
	sorted := d.Sorted(field)
	idx := -1
	for i, it := range sorted {
		if fmt.Sprint(it[idField]) == id {
			idx = i
			break
		}
	}
	if idx < 0 {
		return false
	}
	j := idx + delta
	if j < 0 || j >= len(sorted) {
		return true
	}
	sorted[idx], sorted[j] = sorted[j], sorted[idx]
	for i, it := range sorted {
		it[field] = float64(i + 1)
		if _, pos, ok := d.Get(idField, fmt.Sprint(it[idField])); ok {
			d.Items[pos] = it
		}
	}
	return true
}

func (d *ListDoc) resequence(field string) {
	if field == "" {
		return
	}
	sorted := d.Sorted(field)
	idField := "id"
	for i, it := range sorted {
		it[field] = float64(i + 1)
		if id, ok := it[idField]; ok {
			if _, pos, found := d.Get(idField, fmt.Sprint(id)); found {
				d.Items[pos] = it
			}
		}
	}
}

func FormatTitle(tmpl string, it Item) string {
	if tmpl == "" {
		tmpl = "{{title}}"
	}
	out := tmpl
	for k, v := range it {
		out = strings.ReplaceAll(out, "{{"+k+"}}", fmt.Sprint(v))
	}
	return out
}

func asFloat(v any) float64 {
	switch t := v.(type) {
	case int:
		return float64(t)
	case int64:
		return float64(t)
	case float64:
		return t
	case string:
		n, _ := strconv.ParseFloat(t, 64)
		return n
	default:
		return 0
	}
}

func (v View) ActionByKey(key string) (Action, bool) {
	for _, a := range v.Actions {
		if strings.EqualFold(strings.TrimSpace(a.Key), strings.TrimSpace(key)) {
			return a, true
		}
	}
	return Action{}, false
}
