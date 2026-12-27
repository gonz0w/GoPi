package pack

import (
	"fmt"
	"path/filepath"
	"testing"
)

func TestListCRUDAndReorder(t *testing.T) {
	path := filepath.Join(t.TempDir(), "backlog.yaml")
	doc, err := LoadList(path)
	if err != nil {
		t.Fatal(err)
	}
	v := View{IDPrefix: "bl", Source: Source{IDField: "id", Sort: "priority"}, Defaults: map[string]any{"status": "open"}}
	a := doc.Add(v, map[string]string{"title": "first"})
	b := doc.Add(v, map[string]string{"title": "second"})
	if len(doc.Items) != 2 {
		t.Fatal(len(doc.Items))
	}
	if !doc.Reorder("id", fmtID(b), "priority", -1) {
		t.Fatal("reorder")
	}
	sorted := doc.Sorted("priority")
	if fmt.Sprint(sorted[0]["title"]) != "second" {
		t.Fatalf("%v", sorted[0])
	}
	if !doc.Set("id", fmtID(a), "status", "done") {
		t.Fatal("set")
	}
	if !doc.Append("id", fmtID(b), "item_ids", "bl-1") {
		t.Fatal("append")
	}
	if !doc.Remove("id", fmtID(a)) || len(doc.Items) != 1 {
		t.Fatal("remove")
	}
	if err := doc.Save(path); err != nil {
		t.Fatal(err)
	}
	again, err := LoadList(path)
	if err != nil || len(again.Items) != 1 {
		t.Fatalf("%v %d", err, len(again.Items))
	}
}

func fmtID(it Item) string { return fmt.Sprint(it["id"]) }
