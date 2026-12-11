// Plain MCP with the official Go SDK (github.com/modelcontextprotocol/go-sdk), Streamable HTTP, the SDK's defaults:
// the general-purpose tool protocol with no commerce schema of its own, so its tools carry the shared store's
// operations under UCP's MCP tool names. This row is «MCP as most stores would use it today», not a commerce spec.
package main

import (
	"context"
	"net/http"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type mcpIDIn struct {
	ID string `json:"id"`
}
type mcpCreateIn struct {
	Items []struct {
		ID       string `json:"id"`
		Quantity int    `json:"quantity"`
	} `json:"items"`
	// optional (fairness fix, 2026-12-11): plain MCP has no commerce spec, so its best tool takes everything in one call
	Email   string `json:"email,omitempty"`
	Name    string `json:"name,omitempty"`
	Address string `json:"address,omitempty"`
}
type mcpUpdateIn struct {
	ID      string `json:"id"`
	Email   string `json:"email"`
	Name    string `json:"name"`
	Address string `json:"address"`
}
type mcpCompleteIn struct {
	ID    string `json:"id"`
	Token string `json:"token"`
}
type mcpCheckoutOut struct {
	Checkout *Checkout `json:"checkout"`
}
type mcpProductOut struct {
	Product *Product `json:"product"`
}
type mcpOrderOut struct {
	Order *Order `json:"order"`
}

func newMCP(st *Store) http.Handler {
	s := mcp.NewServer(&mcp.Implementation{Name: "bench-store", Version: "1.0.0"}, nil)
	mcp.AddTool(s, &mcp.Tool{Name: "get_product", Description: "One product by id."}, func(_ context.Context, _ *mcp.CallToolRequest, in mcpIDIn) (*mcp.CallToolResult, mcpProductOut, error) {
		p, ok := st.Get(in.ID)
		if !ok {
			return nil, mcpProductOut{}, nil
		}
		return nil, mcpProductOut{&p}, nil
	})
	mcp.AddTool(s, &mcp.Tool{Name: "create_checkout", Description: "A checkout with these items, and the buyer and address when given."}, func(_ context.Context, _ *mcp.CallToolRequest, in mcpCreateIn) (*mcp.CallToolResult, mcpCheckoutOut, error) {
		var w []Want
		for _, it := range in.Items {
			w = append(w, Want{it.ID, it.Quantity})
		}
		c, err := st.CreateCheckout(w)
		if err == nil && (in.Email != "" || in.Address != "") {
			c, err = st.UpdateCheckout(c.ID, in.Email, in.Name, in.Address)
		}
		return nil, mcpCheckoutOut{c}, err
	})
	mcp.AddTool(s, &mcp.Tool{Name: "update_checkout", Description: "Buyer and address."}, func(_ context.Context, _ *mcp.CallToolRequest, in mcpUpdateIn) (*mcp.CallToolResult, mcpCheckoutOut, error) {
		c, err := st.UpdateCheckout(in.ID, in.Email, in.Name, in.Address)
		return nil, mcpCheckoutOut{c}, err
	})
	mcp.AddTool(s, &mcp.Tool{Name: "complete_checkout", Description: "Pay with a test token."}, func(_ context.Context, _ *mcp.CallToolRequest, in mcpCompleteIn) (*mcp.CallToolResult, mcpCheckoutOut, error) {
		c, _, err := st.Complete(in.ID, in.Token)
		return nil, mcpCheckoutOut{c}, err
	})
	mcp.AddTool(s, &mcp.Tool{Name: "get_order", Description: "An order by id."}, func(_ context.Context, _ *mcp.CallToolRequest, in mcpIDIn) (*mcp.CallToolResult, mcpOrderOut, error) {
		o, _ := st.GetOrder(in.ID)
		return nil, mcpOrderOut{o}, nil
	})
	return mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return s }, nil)
}
