package codevium

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// Verification is an operator request for the installed local verifier.
type Verification struct {
	Client, State, Work, Source, Project, Revision, Receipt, Members string
}

type Acceptance struct {
	Project         string   `json:"project"`
	Revision        string   `json:"revision"`
	Receipt         string   `json:"receipt"`
	Composition     string   `json:"composition"`
	Evidence        string   `json:"evidence"`
	Tree            string   `json:"tree"`
	Artifact        string   `json:"artifact"`
	ArtifactSHA256  string   `json:"artifact_sha256"`
	Members         []string `json:"members"`
	Required        []string `json:"required"`
	SourceVerified  bool     `json:"source_verified"`
	MembersVerified bool     `json:"members_verified"`
}

func (v Verification) Verify(ctx context.Context) (Acceptance, error) {
	var empty Acceptance
	invalid := errors.New("Codevium acceptance unverified")
	for _, path := range []string{v.Client, v.State, v.Work, v.Source} {
		if real, err := filepath.EvalSymlinks(path); err != nil || !filepath.IsAbs(path) || real != path {
			return empty, invalid
		}
	}
	raw, err := readWork(v.Work)
	var w workRecord
	if err != nil || json.Unmarshal(raw, &w) != nil || !w.supported() || w.Project != v.Project || !id.MatchString(v.Project) || !revision.MatchString(v.Revision) || !id.MatchString(v.Receipt) {
		return empty, invalid
	}
	expected := strings.Split(v.Members, ",")
	if len(expected) > 2 || w.Schema == singleGoWork && len(expected) != 1 {
		return empty, invalid
	}
	slices.Sort(expected)
	for i, m := range expected {
		if !revision.MatchString(m) || i > 0 && m == expected[0] {
			return empty, invalid
		}
	}
	dir, err := os.MkdirTemp("", "forge-verify-")
	if err != nil {
		return empty, invalid
	}
	defer os.RemoveAll(dir)
	pin := filepath.Join(dir, "work.json")
	if os.WriteFile(pin, raw, 0600) != nil {
		return empty, invalid
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	args := []string{"local", "verify-acceptance", "--state", v.State, "--work", pin, "--revision", v.Revision, "--receipt", v.Receipt, "--source", v.Source, "--expect-members", v.Members}
	var a Acceptance
	if executeClient(ctx, v.Client, v.State, "verify-acceptance", &a, args) != nil {
		return empty, invalid
	}
	if w.Schema == singleGoWork && !slices.Equal(a.Required, []string{"TestCodeviumContract"}) {
		return empty, invalid
	}
	current, err := readWork(v.Work)
	if err != nil || !bytes.Equal(raw, current) || ctx.Err() != nil || (a.Project != "" && a.Project != v.Project) || a.Revision != v.Revision || a.Receipt != v.Receipt || !a.SourceVerified || !a.MembersVerified || len(a.Required) == 0 || len(a.Required) > 16 {
		return empty, invalid
	}
	for _, hash := range []string{a.Composition, a.Evidence, a.Tree, a.Artifact, a.ArtifactSHA256} {
		if !revision.MatchString(hash) {
			return empty, invalid
		}
	}
	for i, check := range a.Required {
		if slices.Contains(a.Required[:i], check) || check == "." || check == ".." || len(check) > 64 || !pathPattern.MatchString(check) || strings.Contains(check, "/") {
			return empty, invalid
		}
	}
	if !slices.Equal(expected, slices.Sorted(slices.Values(a.Members))) {
		return empty, invalid
	}
	a.Project = v.Project
	return a, nil
}
