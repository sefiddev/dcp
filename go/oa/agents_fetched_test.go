package oa

import (
	"context"
	"testing"
)

// bug 108: only allowed agents, and nothing fetched for the others
func TestFetchedAgentsAllowList(t *testing.T) {
	f := FetchedAgents{Allowed: []string{"https://agent.example/.well-known/open-action.json"}}
	if _, err := f.Agent(context.Background(), "https://evil.example/.well-known/open-action.json"); err == nil {
		t.Fatal("an agent not allowed")
	}
}
