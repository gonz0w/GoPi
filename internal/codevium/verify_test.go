package codevium

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func TestVerifyAcceptance(t *testing.T) {
	physical := func(path string) string {
		real, err := filepath.EvalSymlinks(path)
		if err != nil {
			t.Fatal(err)
		}
		return real
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	state := physical(t.TempDir())
	write := func(name string, data any) string {
		path := filepath.Join(state, name)
		b, err := json.Marshal(data)
		if err != nil || os.WriteFile(path, b, 0600) != nil {
			t.Fatal("fixture")
		}
		return path
	}
	project := strings.Repeat("a", 32)
	receipt := strings.Repeat("b", 32)
	hash := strings.Repeat("c", 64)
	member := strings.Repeat("d", 64)
	legacy := workRecord{Project: project, Schema: "codevium.local-work/v1"}
	work := write("work", legacy)
	args := []string{"verify", "--client", physical(exe), "--state", state, "--source", physical(t.TempDir()), "--work", work, "--project", project, "--receipt", receipt, "--revision", hash, "--expect-members", member}
	for _, mode := range []string{"success", "project", "receipt", "source", "members", "wrong revision", "unknown evidence", "unexpected proposal", "unsafe check", "single", "wrong contract", "extra task", "extra member"} {
		t.Run(mode, func(t *testing.T) {
			response := Acceptance{Receipt: receipt, Revision: hash, Tree: hash, Composition: hash, Evidence: hash, Artifact: hash, ArtifactSHA256: hash, Members: []string{member}, Required: []string{"result"}, SourceVerified: true, MembersVerified: true}
			switch mode {
			case "project":
				response.Project = receipt
			case "receipt":
				response.Receipt = project
			case "source":
				response.SourceVerified = false
			case "members":
				response.MembersVerified = false
			case "wrong revision":
				response.Revision = member
			case "unknown evidence":
				response.Evidence = ""
			case "unexpected proposal":
				response.Members = []string{hash}
			case "unsafe check":
				response.Required = []string{"private\ntext"}
			}
			record := legacy
			call := append([]string(nil), args...)
			switch mode {
			case "single", "wrong contract", "extra task", "extra member":
				record = workRecord{Project: project, Schema: singleGoWork, Objective: project, A: receipt, Baseline: hash, Tree: hash}
				if mode != "wrong contract" {
					response.Required = []string{"TestCodeviumContract"}
				}
				if mode == "extra task" {
					record.B = project
				}
				if mode == "extra member" {
					call[len(call)-1] += "," + hash
					response.Members = append(response.Members, hash)
				}
			}
			write("work", record)
			write("verified", response)
			var out, diag bytes.Buffer
			timed := mode == "single" || mode == "wrong contract"
			if timed {
				call = append(call, "--timings")
			}
			err := run(t.Context(), call, &out, &diag)
			if timed {
				const prefix = "Worker timings (microseconds)\nQueue wait  unknown\nIndependent verification  "
				value, ok := strings.CutPrefix(diag.String(), prefix)
				value = strings.TrimSuffix(value, "\n")
				_, parseErr := strconv.ParseUint(value, 10, 64)
				if !ok || (mode == "single" && parseErr != nil) || (mode == "wrong contract" && value != "unknown") {
					t.Fatal("wrong verification timing or unsafe diagnostics")
				}
			} else if diag.Len() != 0 {
				t.Fatal("unsolicited timing")
			}
			if mode == "success" || mode == "single" {
				var a Acceptance
				if err != nil || json.Unmarshal(out.Bytes(), &a) != nil || a.Project != project || a.Composition != hash || a.Evidence != hash || strings.Contains(out.String(), state) {
					t.Fatalf("verification: %v", err)
				}
			} else if err == nil || out.Len() != 0 {
				t.Fatal("unverified acceptance")
			}
		})
	}
}
