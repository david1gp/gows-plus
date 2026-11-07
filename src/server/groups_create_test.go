package server

import (
	"testing"

	waBinary "go.mau.fi/whatsmeow/binary"
)

func childTags(node waBinary.Node) []string {
	content, ok := node.Content.([]waBinary.Node)
	if !ok {
		return nil
	}
	tags := make([]string, 0, len(content))
	for _, child := range content {
		tags = append(tags, child.Tag)
	}
	return tags
}

func childByTag(node waBinary.Node, tag string) (waBinary.Node, bool) {
	content, ok := node.Content.([]waBinary.Node)
	if !ok {
		return waBinary.Node{}, false
	}
	for _, child := range content {
		if child.Tag == tag {
			return child, true
		}
	}
	return waBinary.Node{}, false
}

func TestBuildCommunityCreateNodeMinimal(t *testing.T) {
	node := buildCommunityCreateNode("probe")
	if node.Tag != "create" {
		t.Fatalf("expected wrapper tag %q, got %q", "create", node.Tag)
	}
	if got := node.Attrs["subject"]; got != "probe" {
		t.Errorf("expected subject attr %q, got %v", "probe", got)
	}
	wantTags := []string{"parent", "create_general_chat"}
	if got := childTags(node); len(got) != len(wantTags) {
		t.Fatalf("expected %d children %v, got %v", len(wantTags), wantTags, got)
	} else {
		for i, want := range wantTags {
			if got[i] != want {
				t.Fatalf("expected child order %v, got %v", wantTags, got)
			}
		}
	}
	parent, ok := childByTag(node, "parent")
	if !ok {
		t.Fatal("expected parent child")
	}
	if got := parent.Attrs["default_membership_approval_mode"]; got != "request_required" {
		t.Errorf("expected default_membership_approval_mode %q, got %v", "request_required", got)
	}
	if _, ok := childByTag(node, "description"); ok {
		t.Error("minimal stanza must not include description")
	}
	if _, ok := childByTag(node, "allow_non_admin_sub_group_creation"); ok {
		t.Error("minimal stanza must not include allow_non_admin_sub_group_creation")
	}
}

func TestBuildCommunityCreateNodeSeedsNoParticipants(t *testing.T) {
	node := buildCommunityCreateNode("probe")
	for _, banned := range []string{"participant", "member_add_mode", "ephemeral", "membership_approval_mode"} {
		if _, ok := childByTag(node, banned); ok {
			t.Errorf("official path must not seed %q in-stanza", banned)
		}
	}
}
