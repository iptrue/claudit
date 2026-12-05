package ui

import "testing"

func TestModelTitleUsesOnlyExplicitName(t *testing.T) {
	m, _ := modelTitleNew(t)
	m.Chat = []ChatEntry{{Kind: UserEntry, Text: "ABC-123 fix the deployment for this customer"}}
	if got := modelTitle(m); got != "claudit · MTS" {
		t.Fatalf("prompt became a title: %q", got)
	}
	m.named = "Deployment"
	if got := modelTitle(m); got != "Deployment · MTS" {
		t.Fatalf("saved name: %q", got)
	}
}
