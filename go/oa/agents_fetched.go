package oa

import (
	"context"
	"errors"
	"slices"
)

// FetchedAgents (bug 108) is the agents a business trusts by their discovery URL, their keys read from each agent's
// own signed document and pinned on first contact, then re-read hourly by Client: a key the agent rotates is followed
// (its old key vouches for the new, §3.3), and a key it drops stops counting within the hour. StaticAgents pins a key
// in config for ever; this one does not.
type FetchedAgents struct {
	Allowed []string // the agents' discovery URLs this business accepts; nothing else is ever fetched
	Client  *Client  // fetches, pins and refreshes the documents (its Pins keep the first key seen)
}

// Agent finds an allowed agent by its own current document.
func (f FetchedAgents) Agent(ctx context.Context, url string) (AgentInfo, error) {
	if !slices.Contains(f.Allowed, url) || f.Client == nil {
		return AgentInfo{}, errors.New("open action: unknown agent")
	}
	site, err := f.Client.Discover(ctx, url)
	if err != nil {
		return AgentInfo{}, err
	}
	key, err := site.Doc.SignKey()
	if err != nil {
		return AgentInfo{}, err
	}
	return AgentInfo{Sign: key, PQ: site.Doc.PQ, Hybrid: key.Hybrid(), Notices: site.Doc.Notices, Interventions: site.Doc.Interventions}, nil
}
