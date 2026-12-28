package bridge

import (
	"context"
	"net/http"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type mcpSearchIn struct {
	Query string `json:"query" jsonschema:"what the buyer is looking for, in their words"`
	Limit int    `json:"limit,omitempty" jsonschema:"at most this many products (1 to 50, default 10)"`
}

type mcpIDIn struct {
	ID string `json:"id" jsonschema:"the product or checkout id"`
}

type mcpCheckoutIn struct {
	ID    string `json:"id,omitempty" jsonschema:"the checkout to change (update_checkout only)"`
	Items []Want `json:"items,omitempty" jsonschema:"the lines: productId and quantity; they replace the cart"`
	Email string `json:"email,omitempty" jsonschema:"the buyer's email (or phone)"`
	Phone string `json:"phone,omitempty" jsonschema:"the buyer's phone (or email)"`
	Name  string `json:"name,omitempty"`
	// the shipping address
	Address  string `json:"address,omitempty" jsonschema:"street and number"`
	City     string `json:"city,omitempty"`
	Region   string `json:"region,omitempty" jsonschema:"province or state"`
	Postcode string `json:"postcode,omitempty"`
	Country  string `json:"country,omitempty"`
}

func (in mcpCheckoutIn) input() Input {
	out := Input{Items: in.Items}
	if in.Email != "" || in.Phone != "" || in.Name != "" {
		out.Buyer = &Buyer{Email: in.Email, Phone: in.Phone, Name: in.Name}
	}
	if in.Address != "" {
		out.Address = &Address{Line: in.Address, City: in.City, Region: in.Region, Postcode: in.Postcode, Country: in.Country}
	}
	return out
}

type mcpProducts struct {
	Products []Product `json:"products"`
}

type mcpProduct struct {
	Product *Product `json:"product"`
}

// mcpCheckout is a checkout as an MCP agent reads it: continueUrl is where the buyer finishes.
type mcpCheckout struct {
	ID          string `json:"id"`
	Status      string `json:"status"`
	Lines       []Line `json:"lines"`
	Total       int64  `json:"total"`
	Currency    string `json:"currency"`
	ContinueURL string `json:"continueUrl,omitempty"`
	Next        string `json:"next"`
	Order       string `json:"order,omitempty"`
}

func (b *Bridge) mcpOut(c *Checkout) mcpCheckout {
	out := mcpCheckout{ID: c.ID, Status: c.Status, Lines: c.Lines, Total: c.Total, Currency: c.Currency, Order: c.Order}
	switch c.Status {
	case "incomplete":
		out.ContinueURL = c.Continue
		out.Next = "Give the buyer's email or phone and the shipping address with update_checkout."
		if c.Continue != "" {
			out.Next = "Give the buyer continueUrl to finish on the store's own page, or first give their email and address with update_checkout."
		}
	case "requires_escalation":
		out.ContinueURL = b.whereToFinish(c)
		out.Next = "Give the buyer continueUrl: they type the code the store sends and pay on the store's own page."
		if b.Source != nil || c.Continue != "" {
			out.Next = "Give the buyer continueUrl: they finish and pay on the store's own page."
		}
	case "complete_in_progress":
		out.ContinueURL = b.whereToFinish(c)
		out.Next = "The buyer is paying on the store's page; get_checkout says when it is paid."
	case "completed":
		out.Next = "Paid."
	case "canceled":
		out.Next = "Canceled."
	}
	return out
}

func (b *Bridge) mcpServer() *mcp.Server {
	s := mcp.NewServer(&mcp.Implementation{Name: "dcp-bridge", Version: "1.0.0"}, nil)
	mcp.AddTool(s, &mcp.Tool{Name: "search_products", Description: "Search the store's products."},
		func(ctx context.Context, _ *mcp.CallToolRequest, in mcpSearchIn) (*mcp.CallToolResult, mcpProducts, error) {
			ps, err := b.Search(ctx, in.Query, in.Limit)
			if ps == nil {
				ps = []Product{}
			}
			return nil, mcpProducts{ps}, err
		})
	mcp.AddTool(s, &mcp.Tool{Name: "get_product", Description: "One product, with its price, stock and variants."},
		func(ctx context.Context, _ *mcp.CallToolRequest, in mcpIDIn) (*mcp.CallToolResult, mcpProduct, error) {
			p, err := b.Product(ctx, in.ID)
			return nil, mcpProduct{p}, err
		})
	mcp.AddTool(s, &mcp.Tool{Name: "create_checkout", Description: "A checkout with these lines, and the buyer and the shipping address when given (one call)."},
		func(ctx context.Context, _ *mcp.CallToolRequest, in mcpCheckoutIn) (*mcp.CallToolResult, mcpCheckout, error) {
			c, err := b.Create(ctx, in.input())
			if err != nil {
				return nil, mcpCheckout{}, err
			}
			return nil, b.mcpOut(c), nil
		})
	mcp.AddTool(s, &mcp.Tool{Name: "update_checkout", Description: "Change a checkout's lines, buyer or address."},
		func(ctx context.Context, _ *mcp.CallToolRequest, in mcpCheckoutIn) (*mcp.CallToolResult, mcpCheckout, error) {
			c, err := b.Update(ctx, in.ID, in.input())
			if err != nil {
				return nil, mcpCheckout{}, err
			}
			return nil, b.mcpOut(c), nil
		})
	mcp.AddTool(s, &mcp.Tool{Name: "get_checkout", Description: "A checkout as it stands; after the buyer paid, «completed»."},
		func(ctx context.Context, _ *mcp.CallToolRequest, in mcpIDIn) (*mcp.CallToolResult, mcpCheckout, error) {
			c, err := b.Get(ctx, in.ID)
			if err != nil {
				return nil, mcpCheckout{}, err
			}
			return nil, b.mcpOut(c), nil
		})
	return s
}

func (b *Bridge) mcpHandler() http.Handler {
	s := b.mcpServer()
	// stateless: every request stands alone, so any instance can answer and nothing is kept per agent
	return mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return s }, &mcp.StreamableHTTPOptions{Stateless: true, JSONResponse: true})
}
