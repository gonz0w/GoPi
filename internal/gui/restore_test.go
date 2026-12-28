package gui

import (
	"os"
	"testing"
)

func TestReviewRestoreConfirmation(t *testing.T) {
	a, card, file := reviewWriteFixture(t, "local\noriginal\n", "local\nchanged\n")
	a.openReview(card, 0, false)
	drainSessionWorkers(a)
	p := a.preview
	if p.review.plan == nil {
		t.Fatal("no restore plan")
	}
	a.confirmRestore(p)
	if b, err := os.ReadFile(file); err != nil || string(b) != "local\nchanged\n" {
		t.Fatal("unconfirmed restore")
	}
	p.review.confirming = true
	a.confirmRestore(p)
	drainSessionWorkers(a)
	if b, err := os.ReadFile(file); err != nil || string(b) != "local\noriginal\n" || a.busy || p.review.plan != nil || p.review.detail.patch != "" {
		t.Fatal("restore did not refresh", a.notice)
	}
}
