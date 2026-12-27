package setup

import (
	"debug/buildinfo"
	"errors"
	"fmt"
	"go/version"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"

	"forge/internal/codeintel"
)

var safeName = regexp.MustCompile("^[a-zA-Z0-9_][a-zA-Z0-9_.+-]*$")

type lookup func(string, string) Item

// Inspect metadata only. Never run a binary to ask for a version.
func inspect(ws, bin string) Item {
	it := Item{Bin: bin, State: "missing", Reason: "absent from PATH"}
	p, err := exec.LookPath(bin)
	if errors.Is(err, exec.ErrNotFound) {
		return it
	}
	it.State, it.Reason = "untrusted", "unsafe PATH entry or workspace executable"
	if err != nil || !filepath.IsAbs(p) {
		return it
	}
	if strings.ContainsAny(p, "\r\n\t\x1b:") {
		return it
	}
	it.Source = p
	real, err := filepath.EvalSymlinks(p)
	if err != nil || strings.ContainsAny(real, "\r\n\t\x1b:") || !external(ws, p) || !external(ws, real) {
		return it
	}
	it.Source = real
	info, err := os.Stat(real)
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0002 != 0 {
		return it
	}
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok || st.Uid != 0 && st.Uid != uint32(os.Geteuid()) {
		return it
	}
	it.State, it.Reason = "available", "external PATH entry"
	if bin == "go" || bin == "gofmt" {
		meta, err := buildinfo.ReadFile(real)
		if err != nil || meta.Path != "cmd/"+bin || !version.IsValid(meta.GoVersion) {
			it.State, it.Reason = "untrusted", "Go tool identity unavailable"
			return it
		}
		it.Version = meta.GoVersion
		if version.Compare(it.Version, "go1.26.12") < 0 {
			it.State, it.Reason = "incompatible", "Forge requires Go 1.26.12 or newer"
		}
	}
	return it
}

func external(ws, p string) bool {
	root, err := os.Stat(ws)
	if err != nil || !filepath.IsAbs(p) {
		return false
	}
	for dir := filepath.Dir(p); ; dir = filepath.Dir(dir) {
		info, err := os.Stat(dir)
		if err != nil || os.SameFile(root, info) {
			return false
		}
		if dir == filepath.Dir(dir) {
			return true
		}
	}
}

func (c *Catalog) Inventory(ws string, intel *codeintel.Catalog) []Item {
	return c.inventory(ws, intel, inspect)
}

func (c *Catalog) inventory(ws string, intel *codeintel.Catalog, probe lookup) []Item {
	text := gatherText(ws)
	cache := map[string]Item{}
	find := func(dir, bin string) Item {
		if it, ok := cache[bin]; ok {
			return it
		}
		it := probe(dir, bin)
		cache[bin] = it
		return it
	}
	managers := c.liveManagers(ws, find)
	var out []Item
	for _, r := range c.Recipes {
		if !matchRecipe(ws, text, r.Detect) {
			continue
		}
		for _, t := range r.Tools {
			if !safeName.MatchString(t.Bin) {
				continue
			}
			it := find(ws, t.Bin)
			it.Stack, it.Bin = r.ID, t.Bin
			if r.bundled {
				it.Why = t.Why
				if it.State == "available" && r.ID == "go" && t.Install["go"] != "" {
					checkVersion(&it, t.Install["go"])
				}
				if it.State == "missing" {
					planInstall(&it, r, t, managers, ws, find)
				}
			} else {
				it.Reason = "local recipe is discovery only"
			}
			it.Have = it.State == "available"
			if it.Have && intel != nil && r.ID == "go" {
				_, lang, ok := intel.LangFor("example.go")
				if ok && len(lang.Diagnose) > 0 && lang.Diagnose[0] == it.Bin {
					it.Enabled = "diagnose"
				}
				if ok && len(lang.Format) > 0 && lang.Format[0] == it.Bin {
					it.Enabled = "format"
				}
			}
			out = append(out, it)
		}
	}
	return out
}

func planInstall(it *Item, r Recipe, t Tool, managers []string, ws string, find lookup) {
	eligible := make([]string, 0, len(managers))
	for _, m := range managers {
		args := strings.Fields(t.Install[m])
		// A recipe cannot prefix the manager with a shell or an elevation command.
		if m != "go" || len(args) != 3 || args[0] != m || args[1] != "install" {
			continue
		}
		_, pin, ok := strings.Cut(args[2], "@v")
		if !ok || !version.IsValid("go"+pin) {
			continue
		}
		if os.Getenv("GOPROXY") == "off" {
			it.Reason = "Go downloads disabled"
			continue
		}
		if !trustedManager(find(ws, m).Source) {
			it.Reason = "manager outside supported system locations"
			continue
		}
		eligible = append(eligible, m)
	}
	manager, cmd := pickInstall(t.Install, eligible)
	if manager == "" {
		return
	}
	args := strings.Fields(cmd)
	args[0] = find(ws, manager).Source
	it.argv = args
	it.Command = strings.Join(args, " ")
	it.Manager = manager
	it.Reason = "highest ranked supported manager on PATH"
	it.Intel = r.Intel
}

// Installation may use only an external manager from a system tool tree.
func trustedManager(path string) bool {
	for _, root := range []string{"/usr/", "/opt/", "/bin/", "/nix/store/", "/home/linuxbrew/.linuxbrew/"} {
		if strings.HasPrefix(path, root) {
			return true
		}
	}
	return false
}

func checkVersion(it *Item, cmd string) {
	pkg, want, ok := strings.Cut(strings.TrimPrefix(cmd, "go install "), "@")
	meta, err := buildinfo.ReadFile(it.Source)
	if !ok || err != nil || meta.Path != pkg || meta.Main.Replace != nil {
		it.State, it.Reason = "untrusted", "Go package identity unavailable"
		return
	}
	if !version.IsValid("go" + strings.TrimPrefix(meta.Main.Version, "v")) {
		it.State, it.Reason = "untrusted", "cannot confirm approved version "+want
		return
	}
	comparePin(it, meta.Main.Version, want)
}

func comparePin(it *Item, got, want string) {
	it.Version = got
	if it.Version != want {
		it.State, it.Reason = "incompatible", "approved version "+want
	}
}

func (it Item) Description() string {
	fields := []string{it.Why, it.Source, it.Version, it.Reason}
	if it.Enabled != "" {
		fields = append(fields, "enabled "+it.Enabled)
	} else {
		fields = append(fields, "no enabled command")
	}
	if it.Command != "" {
		fields = append(fields, it.Command)
	} else if !it.Have {
		fields = append(fields, "install unavailable")
	}
	return strings.Join(strings.Fields(strings.Join(fields, " ")), " ")
}

func (it Item) String() string {
	return fmt.Sprintf("detected %s  %s  %s  %s", it.Stack, it.Bin, it.State, it.Description())
}
