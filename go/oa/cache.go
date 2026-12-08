package oa

import (
	"sync"
	"time"
)

// ResultCache keeps read results by the policy the business sent, with the agent's safety rules (spec §7.3):
// only read tools are kept, money and actions are never answered from it, private items are keyed by the person,
// ttl is capped at 7 days and until-changed is re-checked at least every 24 hours.
type ResultCache struct {
	mu     sync.Mutex
	m      map[string]cached
	byItem map[string]map[string]struct{}
	// Max is the most items kept; the oldest go first. Default 100,000.
	Max int
}

type cached struct {
	env   *Envelope
	until time.Time
	item  string
	at    time.Time
}

// CacheKey builds a cache key. person is "" for public items and the person's stable id for private ones.
func CacheKey(site, tool, args, person string) string {
	return site + "\x00" + tool + "\x00" + args + "\x00" + person
}

// Keep stores a result when its tool only reads and its policy allows it. item is the feed id it belongs to
// (for example "product:123"), so a change of that item drops it.
func (c *ResultCache) Keep(key string, meta ToolMeta, item string, e *Envelope, now time.Time) bool {
	if !meta.Read || e == nil || e.Status != StatusDone || e.Cache == nil {
		return false
	}
	d := e.Cache.Clamp()
	if d <= 0 {
		return false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.m == nil {
		c.m = map[string]cached{}
	}
	max := c.Max
	if max <= 0 {
		max = 100_000
	}
	if len(c.m) >= max {
		// drop the expired, then about one in a hundred at random (map order): O(1) per insert on average
		drop := max/100 + 1
		for k, v := range c.m {
			if now.After(v.until) || drop > 0 {
				c.drop(k)
				drop--
			}
			if drop <= 0 && len(c.m) < max {
				break
			}
		}
	}
	c.drop(key)
	c.m[key] = cached{env: e, until: now.Add(d), item: item, at: now}
	if item != "" {
		if c.byItem == nil {
			c.byItem = map[string]map[string]struct{}{}
		}
		if c.byItem[item] == nil {
			c.byItem[item] = map[string]struct{}{}
		}
		c.byItem[item][key] = struct{}{}
	}
	return true
}

// Get gives a kept result that is still in its time.
func (c *ResultCache) Get(key string, now time.Time) (*Envelope, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	v, ok := c.m[key]
	if !ok || now.After(v.until) {
		c.drop(key)
		return nil, false
	}
	return v.env, true
}

// Changed drops every result of an item the change feed named.
func (c *ResultCache) Changed(item string) int {
	c.mu.Lock()
	defer c.mu.Unlock()
	keys := c.byItem[item]
	n := len(keys)
	for k := range keys {
		c.drop(k)
	}
	return n
}

func (c *ResultCache) drop(key string) {
	v, ok := c.m[key]
	if !ok {
		return
	}
	delete(c.m, key)
	if set := c.byItem[v.item]; set != nil {
		delete(set, key)
		if len(set) == 0 {
			delete(c.byItem, v.item)
		}
	}
}
