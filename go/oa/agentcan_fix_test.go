package oa

import (
	"context"
	"testing"
)

// bug 19 (and 20): an agent whose document has no interventions list is v1: a business may send it to continue only
func TestAgentCanWithNoList(t *testing.T) {
	s := &Server{Agents: StaticAgents{"https://a/x": {}, "https://b/x": {Interventions: []string{}}, "https://c/x": {Interventions: []string{"quote"}}}}
	ctx := context.Background()
	can := func(agent, what string) bool { return s.AgentCan(ctx, &Call{Agent: agent}, what) }
	if !can("https://a/x", "continue") || can("https://a/x", "quote") {
		t.Fatal("no list: continue only")
	}
	if can("https://b/x", "continue") || !can("https://c/x", "quote") || can("https://c/x", "continue") {
		t.Fatal("a list is exactly what it says")
	}
}
