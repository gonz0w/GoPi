package runtime

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"strings"
	"unicode/utf8"

	"forge/internal/event"
	"forge/internal/model"
	"forge/internal/tool"
)

const excerptScopeKey = "context_scope_v1"
const excerptLimit = 4096

var unavailableExcerpt = errors.New("context unavailable or denied. Check session, agent and project")

// Only new, consistently scoped sessions can supply answers. Never infer the
// workspace of an older conversation from the currently open directory.
func (rt *Runtime) excerptScope(viewer string) string {
	if rt.Policies == nil || rt.Cfg == nil {
		return ""
	}
	ag, err := rt.Agents.Get(viewer)
	if err != nil {
		return ""
	}
	p, ok := rt.Policies.Get(ag.Policy)
	root, err := filepath.EvalSymlinks(rt.Cfg.Runtime.Workspace)
	ws := workspaceID(root)
	if err != nil || !ok || ws == "" || rt.Policies.Workspace() != rt.Cfg.Runtime.Workspace {
		return ""
	}
	raw, err := json.Marshal([]any{ws, ag.Name, ag.Policy, p, ag.Tools})
	if err != nil {
		return ""
	}
	return tool.Written("", raw).Digest
}

type excerpt struct {
	destination, scope, source, body string
	answer, first, last              int
}

func (rt *Runtime) checkExcerpt(ctx context.Context, viewer, destination string) (string, error) {
	_, mdl, err := rt.resolveAgentModel(viewer)
	if err != nil || localContextModel(mdl) == nil {
		return "", errors.New("context requires an authorized numeric loopback model")
	}
	scope := rt.excerptScope(viewer)
	s, err := rt.Sessions.Get(ctx, destination)
	if err != nil || ctx.Err() != nil || scope == "" || s.ID != destination || s.ParentSessionID != "" || s.Agent != viewer || s.Metadata[excerptScopeKey] != scope {
		return "", unavailableExcerpt
	}
	return scope, nil
}

func (rt *Runtime) answerText(ctx context.Context, x *excerpt, viewer string) (string, error) {
	if x.answer < 1 || len(x.source) != 8 || strings.Trim(x.source, "0123456789abcdef") != "" {
		return "", unavailableExcerpt
	}
	s, err := rt.Sessions.Get(ctx, x.source)
	if err != nil || ctx.Err() != nil || s.ID != x.source || s.Agent != viewer || s.ParentSessionID != "" || s.Metadata[excerptScopeKey] != x.scope {
		return "", unavailableExcerpt
	}
	n := 0
	for _, m := range s.Messages {
		if m.Role != "assistant" || len(m.ToolCalls) > 0 || m.Content == "" {
			continue
		}
		n++
		if n == x.answer {
			return m.Content, nil
		}
	}
	return "", unavailableExcerpt
}

func (rt *Runtime) excerptData(ctx context.Context, viewer string, ref Attachment) (string, string, error) {
	x := ref.excerpt
	scope, err := rt.checkExcerpt(ctx, viewer, x.destination)
	if err != nil {
		return "", "", err
	}
	if scope != x.scope || ref.Path != ref.Label || ref.Line != x.first {
		return "", "", unavailableExcerpt
	}
	if ref.Kind == "diagnostic" && x.source == "" && ref.Path == "Diagnostic paste" {
		return x.body, tool.Written("", []byte(x.body)).Digest, nil
	}
	if ref.Kind != "quote" || ref.Path != x.origin() {
		return "", "", unavailableExcerpt
	}
	raw, err := rt.answerText(ctx, x, viewer)
	if err != nil {
		return "", "", err
	}
	body, _, err := x.passage(raw)
	return body, tool.Written("", []byte(raw)).Digest, err
}

func (x *excerpt) origin() string {
	return fmt.Sprintf("Session %s · answer %d · lines %d-%d", x.source, x.answer, x.first, x.last)
}

func (x *excerpt) passage(raw string) (string, int, error) {
	if len(raw) > 1<<20 || !utf8.ValidString(raw) {
		return "", 0, errors.New("answer exceeds 1 MiB or is not text")
	}
	lines := strings.Split(event.SanitizeDiagnostic(raw), "\n")
	if x.first < 1 || x.last < x.first || x.last > len(lines) {
		return "", 0, fmt.Errorf("choose lines within 1-%d", len(lines))
	}
	return strings.Join(lines[x.first-1:x.last], "\n"), len(lines) - (x.last - x.first + 1), nil
}

// PreviewQuote counts visible answers from one. A zero range selects the full answer.
func (rt *Runtime) PreviewQuote(ctx context.Context, viewer, destination, source string, answer, first, last int) (Attachment, string, error) {
	scope, err := rt.checkExcerpt(ctx, viewer, destination)
	if err != nil {
		return Attachment{}, "", err
	}
	x := &excerpt{destination: destination, scope: scope, source: source, answer: answer, first: first, last: last}
	raw, err := rt.answerText(ctx, x, viewer)
	if err != nil {
		return Attachment{}, "", err
	}
	if first == 0 && last == 0 {
		x.first, x.last = 1, strings.Count(event.SanitizeDiagnostic(raw), "\n")+1
	}
	body, omitted, err := x.passage(raw)
	if err != nil {
		return Attachment{}, "", err
	}
	return rt.preview(ctx, viewer, x, "quote", x.origin(), raw, body, fmt.Sprintf("%d lines omitted", omitted))
}

var diagnosticLocation = regexp.MustCompile(`(?:^|[[:space:](])([^[:space:]():]+:[0-9]+(?::[0-9]+)?)`)
var diagnosticFailure = regexp.MustCompile(`(?i)\b(?:fail(?:ed|ure|ures)?|errors?|fatal|panic)\b`)

func diagnosticExcerpt(clean string) (string, string) {
	counts := map[string]int{}
	var order []string
	total := 0
	for line := range strings.SplitSeq(clean, "\n") {
		line = strings.TrimSpace(line)
		loc := diagnosticLocation.FindStringSubmatch(line)
		if loc == nil && !diagnosticFailure.MatchString(line) {
			continue
		}
		if loc != nil && !strings.HasPrefix(line, loc[1]) {
			line = loc[1] + " · " + line
		}
		total++
		if counts[line] == 0 {
			order = append(order, line)
		}
		counts[line]++
	}
	var out strings.Builder
	shown, grouped := 0, 0
	for _, line := range order {
		row := fmt.Sprintf("%dx %s\n", counts[line], line)
		if len(row)+out.Len() > excerptLimit {
			continue
		}
		out.WriteString(row)
		shown++
		grouped += counts[line] - 1
	}
	return strings.TrimSuffix(out.String(), "\n"), fmt.Sprintf("%d failure or location lines · %d repeats grouped · %d matches omitted", total, grouped, total-shown-grouped)
}

func (rt *Runtime) PreviewDiagnostic(ctx context.Context, viewer, destination, raw string) (Attachment, string, error) {
	scope, err := rt.checkExcerpt(ctx, viewer, destination)
	if err != nil {
		return Attachment{}, "", err
	}
	if len(raw) > 1<<20 || !utf8.ValidString(raw) {
		return Attachment{}, "", errors.New("paste must be text up to 1 MiB")
	}
	body, summary := diagnosticExcerpt(event.SanitizeDiagnostic(raw))
	if body == "" {
		return Attachment{}, "", errors.New("no failure or location lines fit the 4 KiB excerpt")
	}
	x := &excerpt{destination: destination, scope: scope, body: body}
	return rt.preview(ctx, viewer, x, "diagnostic", "Diagnostic paste", raw, body, summary)
}

func (rt *Runtime) preview(ctx context.Context, viewer string, x *excerpt, kind, label, raw, body, summary string) (Attachment, string, error) {
	if strings.TrimSpace(body) == "" || len(body) > excerptLimit {
		return Attachment{}, "", errors.New("select a nonempty passage up to 4 KiB")
	}
	revision := tool.Written("", []byte(raw)).Digest
	ref := Attachment{Kind: kind, Label: label, Path: label, Line: x.first, Bytes: len(body), workspace: workspaceID(rt.Cfg.Runtime.Workspace), revision: revision, excerpt: x}
	if kind == "diagnostic" {
		ref.revision = tool.Written("", []byte(body)).Digest
	}
	if _, err := rt.WithAttachments(ctx, viewer, "", []Attachment{ref}); err != nil {
		return Attachment{}, "", err
	}
	tokens := func(s string) int { return model.EstimateTokens([]model.Message{{Content: s}}) }
	preview := fmt.Sprintf("%s · revision %.12s\n%d B (~%d tokens) → %d B (~%d tokens)\n%s\n\n%s", label, revision, len(raw), tokens(raw), len(body), tokens(body), summary, body)
	return ref, preview, nil
}
