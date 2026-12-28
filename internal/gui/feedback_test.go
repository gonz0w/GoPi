package gui

import (
	"os"
	"strings"
	"testing"

	"forge/internal/policy"
	"gioui.org/io/key"
)

func TestReviewFeedback(t *testing.T) {
	middle := strings.Repeat("same\n", 8)
	a, c, file := reviewWriteFixture(t, "oldA\n"+middle+"oldB\n", "newA\n"+middle+"newB\n")
	a.openReview(c, 0, false)
	drainSessionWorkers(a)
	p := a.preview
	h := p.review.detail.hunks
	if len(h) != 2 {
		t.Fatal(p.review.detail)
	}
	first := h[0].reviewLines()[0].pos
	second := h[1].reviewLines()[4].pos
	if first.Side != "old" || first.Line != 1 || second.Side != "new" || second.Line != 10 {
		t.Fatal(first, second)
	}
	a.toggleFeedback(p, first)
	a.toggleFeedback(p, second)
	a.closePreview()
	if len(a.feedback.refs) != 2 {
		t.Fatal(a.feedback)
	}
	a.editor.SetText("Please correct both.")
	prompt, warning := feedbackPrompt(t.Context(), a.rt, a.agent, a.editor.Text(), a.feedback.refs)
	if warning != "" || !strings.Contains(prompt, "Please correct both.") || !strings.Contains(prompt, h[1].header) || !strings.Contains(prompt, "sample") || !strings.Contains(prompt, a.feedback.refs[0].Revision) || strings.Contains(prompt, "oldA") || strings.Contains(prompt, "newB") {
		t.Fatal(warning, prompt)
	}
	a.submitEditor()
	a.removeFeedback(0)
	drainSessionWorkers(a)
	if a.busy || a.editor.Text() == "" || len(a.sess.Messages) != 0 || len(a.feedback.refs) != 1 {
		t.Fatal("removed feedback sent")
	}
	a.submitEditor()
	a.editor.SetText("Edited comment")
	drainSessionWorkers(a)
	if a.busy || len(a.sess.Messages) != 0 {
		t.Fatal("edited draft sent")
	}
	a.editor.SetText("/ship")
	a.submitEditor()
	if a.editor.Text() != "/ship" || a.feedback == nil {
		t.Fatal("interpreted command")
	}
	a.editor.SetText("only the second")
	if err := os.WriteFile(file, []byte("external"), 0644); err != nil {
		t.Fatal(err)
	}
	a.submitEditor()
	drainSessionWorkers(a)
	if !strings.Contains(a.notice.Text, "changed") || a.feedback == nil || a.editor.Text() == "" {
		t.Fatal(a.notice)
	}
	if err := os.Remove(file); err != nil {
		t.Fatal(err)
	}
	a.submitEditor()
	drainSessionWorkers(a)
	if !strings.Contains(a.notice.Text, "missing") {
		t.Fatal(a.notice)
	}
	rules := a.rt.Cfg.Policies["review"]
	rules.Tools.Deny = []string{"files.read"}
	a.rt.Cfg.Policies["review"] = rules
	a.rt.Policies = policy.New(a.rt.Cfg.Policies, a.rt.Cfg.Runtime.Workspace)
	a.submitEditor()
	drainSessionWorkers(a)
	if !strings.Contains(a.notice.Text, "denied") || len(a.sess.Messages) != 0 {
		t.Fatal(a.notice)
	}
	a.onKey(key.Event{Name: key.NameEscape})
	if a.feedback != nil || a.editor.Text() != "only the second" {
		t.Fatal("lost comment")
	}
}

func TestReviewFeedbackLimitAndSend(t *testing.T) {
	a, c, _ := reviewWriteFixture(t, "", "a\nb\nc\nd\ne\n")
	a.openReview(c, 0, false)
	drainSessionWorkers(a)
	for _, line := range a.preview.review.detail.hunks[0].reviewLines() {
		a.toggleFeedback(a.preview, line.pos)
	}
	if len(a.feedback.refs) != 4 {
		t.Fatal(a.feedback)
	}
	a.closePreview()
	a.editor.SetText(strings.Repeat("x", 4097))
	a.submitEditor()
	if a.feedback.cancel != nil {
		t.Fatal("oversized comment")
	}
	a.editor.SetText("Check these")
	a.submitEditor()
	drainSessionWorkers(a)
	if a.feedback != nil || a.editor.Text() != "" || len(a.sess.Messages) != 1 || !strings.Contains(a.sess.Messages[0].Content, "Check these") {
		t.Fatal(a.notice, a.sess.Messages)
	}
}
