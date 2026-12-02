// Package shopify is a Shopify Admin API client (REST + GraphQL) for Laravel
// for Go, built on the framework's HTTP client so httpclienttest fakes work.
//
//	Packages: []laravel.Package{shopify.New()},
//
//	products, err := shopify.From(r).Products().List(r, 50, nil)
package shopify

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/url"
	"slices"
	"strings"
	"time"

	laravel "go.laravel.com"
	"go.laravel.com/httpclient"
)

// Object is a JSON object as returned by Shopify.
type Object = map[string]any

// Config holds the package settings, read from SHOPIFY_* env vars.
type Config struct {
	// ShopDomain is "my-store", "my-store.myshopify.com" or the admin URL. SHOPIFY_SHOP_DOMAIN.
	ShopDomain string
	// AccessToken is sent as X-Shopify-Access-Token. SHOPIFY_ACCESS_TOKEN.
	AccessToken string
	// APIVersion is SHOPIFY_API_VERSION, default 2024-01.
	APIVersion string
	// BaseURL overrides the URL built from the domain (e.g. a mock server). SHOPIFY_BASE_URL.
	BaseURL string
	// Timeout is SHOPIFY_TIMEOUT (seconds), default 30.
	Timeout time.Duration
}

// ErrNotConfigured is returned when the shop domain or access token is missing.
var ErrNotConfigured = errors.New("shopify: not configured")

// APIError is a non-2xx answer, or GraphQL errors (sent with HTTP 200).
type APIError struct {
	Status  int
	Message string
}

func (e *APIError) Error() string {
	return fmt.Sprintf("shopify API error (%d): %s", e.Status, e.Message)
}

// Shopify is the package and the client.
type Shopify struct {
	configure []func(cfg *Config)
	config    Config
}

// New returns the package. Configure functions run after the env is read.
func New(configure ...func(cfg *Config)) *Shopify {
	return &Shopify{configure: configure}
}

// WithConfig returns a client for cfg, without the package's env reading.
func WithConfig(cfg Config) *Shopify {
	return &Shopify{config: cfg}
}

// Register reads SHOPIFY_* and installs the client.
func (s *Shopify) Register(app *laravel.Registrar) error {
	env := app.Env()
	cfg := Config{
		ShopDomain:  env.String("SHOPIFY_SHOP_DOMAIN", ""),
		AccessToken: env.String("SHOPIFY_ACCESS_TOKEN", ""),
		APIVersion:  env.String("SHOPIFY_API_VERSION", "2024-01"),
		BaseURL:     env.String("SHOPIFY_BASE_URL", ""),
		Timeout:     time.Duration(env.Int("SHOPIFY_TIMEOUT", 30)) * time.Second,
	}
	for _, configure := range s.configure {
		configure(&cfg)
	}
	s.config = cfg
	app.Services(s)
	return nil
}

// From returns the Shopify installed on ctx's application.
func From(ctx context.Context) *Shopify {
	return laravel.ServicesOf[*Shopify](ctx)
}

// ShopDomain returns the bare myshopify host, whatever form the domain was configured in.
func (s *Shopify) ShopDomain() (string, error) {
	domain := strings.TrimSpace(s.config.ShopDomain)
	if domain == "" {
		return "", fmt.Errorf("%w: shop domain is empty", ErrNotConfigured)
	}
	domain = strings.TrimPrefix(strings.TrimPrefix(domain, "https://"), "http://")
	host, _, _ := strings.Cut(domain, "/")
	if !strings.Contains(host, ".") {
		host += ".myshopify.com"
	}
	return host, nil
}

// BaseURL returns the API root, e.g. https://my-store.myshopify.com/admin/api/2024-01.
func (s *Shopify) BaseURL() (string, error) {
	if s.config.BaseURL != "" {
		return strings.TrimRight(s.config.BaseURL, "/"), nil
	}
	host, err := s.ShopDomain()
	if err != nil {
		return "", err
	}
	version := s.config.APIVersion
	if version == "" {
		version = "2024-01"
	}
	return "https://" + host + "/admin/api/" + version, nil
}

func (s *Shopify) client() (*httpclient.Client, error) {
	if s.config.AccessToken == "" {
		return nil, fmt.Errorf("%w: access token is empty", ErrNotConfigured)
	}
	base, err := s.BaseURL()
	if err != nil {
		return nil, err
	}
	client := httpclient.BaseURL(base).AcceptJSON().Header("X-Shopify-Access-Token", s.config.AccessToken)
	if s.config.Timeout > 0 {
		client = client.Timeout(s.config.Timeout)
	}
	return client, nil
}

// path makes every REST endpoint a .json resource.
func path(uri string) string {
	uri = "/" + strings.TrimLeft(uri, "/")
	if !strings.Contains(uri, ".json") {
		uri += ".json"
	}
	return uri
}

func (s *Shopify) send(ctx context.Context, method, uri string, query url.Values, body any) (Object, error) {
	client, err := s.client()
	if err != nil {
		return nil, err
	}
	if len(query) > 0 {
		client = client.Query(query)
	}
	if body != nil {
		client = client.JSON(body)
	}
	res, err := client.Send(ctx, method, path(uri))
	if err != nil {
		return nil, err
	}
	var decoded any
	_ = json.Unmarshal(res.Body, &decoded)
	if res.Failed() {
		return nil, &APIError{Status: res.Status, Message: errorMessage(decoded, res.Text())}
	}
	object, _ := decoded.(Object)
	if object == nil {
		object = Object{}
	}
	return object, nil
}

// Get sends a GET with query parameters.
func (s *Shopify) Get(ctx context.Context, uri string, query url.Values) (Object, error) {
	return s.send(ctx, "GET", uri, query, nil)
}

// Post sends a POST with a JSON body.
func (s *Shopify) Post(ctx context.Context, uri string, body any) (Object, error) {
	return s.send(ctx, "POST", uri, nil, body)
}

// Put sends a PUT with a JSON body.
func (s *Shopify) Put(ctx context.Context, uri string, body any) (Object, error) {
	return s.send(ctx, "PUT", uri, nil, body)
}

// Delete sends a DELETE.
func (s *Shopify) Delete(ctx context.Context, uri string) (Object, error) {
	return s.send(ctx, "DELETE", uri, nil, nil)
}

// GraphQL runs a GraphQL Admin API query and returns its data. Shopify answers
// failed GraphQL calls with HTTP 200 and an errors array, which becomes an *APIError.
func (s *Shopify) GraphQL(ctx context.Context, query string, variables Object) (Object, error) {
	payload := Object{"query": query}
	if len(variables) > 0 {
		payload["variables"] = variables
	}
	res, err := s.Post(ctx, "/graphql.json", payload)
	if err != nil {
		return nil, err
	}
	if list, _ := res["errors"].([]any); len(list) > 0 {
		var messages []string
		for _, item := range list {
			switch e := item.(type) {
			case map[string]any:
				if message, ok := e["message"].(string); ok {
					messages = append(messages, message)
				}
			case string:
				messages = append(messages, e)
			}
		}
		message := strings.Join(messages, ", ")
		if message == "" {
			message = "The Shopify GraphQL request returned errors."
		}
		return nil, &APIError{Status: 200, Message: message}
	}
	data, _ := res["data"].(Object)
	if data == nil {
		data = Object{}
	}
	return data, nil
}

func text(value any) string {
	if s, ok := value.(string); ok {
		return s
	}
	raw, _ := json.Marshal(value)
	return string(raw)
}

func errorMessage(body any, raw string) string {
	object, _ := body.(Object)
	errs, ok := object["errors"]
	if !ok {
		errs = object["error"]
	}
	switch e := errs.(type) {
	case string:
		if e != "" {
			return e
		}
	case map[string]any: // field validation: {"errors": {"title": ["can't be blank"]}}
		var parts []string
		for _, field := range slices.Sorted(maps.Keys(e)) {
			messages, isList := e[field].([]any)
			if !isList {
				messages = []any{e[field]}
			}
			for _, m := range messages {
				parts = append(parts, field+": "+text(m))
			}
		}
		return strings.Join(parts, ", ")
	case []any:
		parts := make([]string, len(e))
		for i, m := range e {
			parts[i] = text(m)
		}
		return strings.Join(parts, ", ")
	}
	if raw != "" {
		return raw
	}
	return "Shopify API request failed."
}

// merged returns base plus the extra keys base doesn't set.
func merged(base url.Values, extra url.Values) url.Values {
	for key, values := range extra {
		if _, set := base[key]; !set {
			base[key] = values
		}
	}
	return base
}

// withID returns attributes plus "id" unless it's already set.
func withID(id any, attributes Object) Object {
	body := Object{"id": fmt.Sprint(id)}
	for key, value := range attributes {
		body[key] = value
	}
	return body
}

// Shop is the store record, also the cheapest call to verify a token.
func (s *Shopify) Shop(ctx context.Context) (Object, error) {
	return s.Get(ctx, "/shop", nil)
}

// Products returns the product endpoints.
func (s *Shopify) Products() Products { return Products{s} }

// Orders returns the order endpoints.
func (s *Shopify) Orders() Orders { return Orders{s} }

// Customers returns the customer endpoints.
func (s *Shopify) Customers() Customers { return Customers{s} }

// Webhooks returns the webhook subscription endpoints.
func (s *Shopify) Webhooks() Webhooks { return Webhooks{s} }

// Products are the product endpoints. Filters and attributes pass straight through.
type Products struct{ s *Shopify }

func (p Products) List(ctx context.Context, limit int, filters url.Values) (Object, error) {
	return p.s.Get(ctx, "/products", merged(url.Values{"limit": {fmt.Sprint(limit)}}, filters))
}
func (p Products) Find(ctx context.Context, id any) (Object, error) {
	return p.s.Get(ctx, fmt.Sprintf("/products/%v", id), nil)
}
func (p Products) Count(ctx context.Context) (Object, error) {
	return p.s.Get(ctx, "/products/count", nil)
}
func (p Products) Create(ctx context.Context, attributes Object) (Object, error) {
	return p.s.Post(ctx, "/products", Object{"product": attributes})
}
func (p Products) Update(ctx context.Context, id any, attributes Object) (Object, error) {
	return p.s.Put(ctx, fmt.Sprintf("/products/%v", id), Object{"product": withID(id, attributes)})
}
func (p Products) Delete(ctx context.Context, id any) (Object, error) {
	return p.s.Delete(ctx, fmt.Sprintf("/products/%v", id))
}
func (p Products) Variants(ctx context.Context, id any, filters url.Values) (Object, error) {
	return p.s.Get(ctx, fmt.Sprintf("/products/%v/variants", id), filters)
}

// Orders are the order endpoints. Pass status "any" to List for every order
// (Shopify's default is "open").
type Orders struct{ s *Shopify }

func (o Orders) List(ctx context.Context, limit int, status string, filters url.Values) (Object, error) {
	return o.s.Get(ctx, "/orders", merged(url.Values{"limit": {fmt.Sprint(limit)}, "status": {status}}, filters))
}
func (o Orders) Find(ctx context.Context, id any) (Object, error) {
	return o.s.Get(ctx, fmt.Sprintf("/orders/%v", id), nil)
}
func (o Orders) Count(ctx context.Context, filters url.Values) (Object, error) {
	return o.s.Get(ctx, "/orders/count", merged(url.Values{"status": {"any"}}, filters))
}
func (o Orders) Close(ctx context.Context, id any) (Object, error) {
	return o.s.Post(ctx, fmt.Sprintf("/orders/%v/close", id), Object{})
}
func (o Orders) Open(ctx context.Context, id any) (Object, error) {
	return o.s.Post(ctx, fmt.Sprintf("/orders/%v/open", id), Object{})
}
func (o Orders) Cancel(ctx context.Context, id any, attributes Object) (Object, error) {
	if attributes == nil {
		attributes = Object{}
	}
	return o.s.Post(ctx, fmt.Sprintf("/orders/%v/cancel", id), attributes)
}
func (o Orders) Fulfillments(ctx context.Context, id any) (Object, error) {
	return o.s.Get(ctx, fmt.Sprintf("/orders/%v/fulfillments", id), nil)
}

// Customers are the customer endpoints.
type Customers struct{ s *Shopify }

func (c Customers) List(ctx context.Context, limit int, filters url.Values) (Object, error) {
	return c.s.Get(ctx, "/customers", merged(url.Values{"limit": {fmt.Sprint(limit)}}, filters))
}
func (c Customers) Find(ctx context.Context, id any) (Object, error) {
	return c.s.Get(ctx, fmt.Sprintf("/customers/%v", id), nil)
}
func (c Customers) Search(ctx context.Context, query string, limit int) (Object, error) {
	return c.s.Get(ctx, "/customers/search", url.Values{"query": {query}, "limit": {fmt.Sprint(limit)}})
}
func (c Customers) Count(ctx context.Context) (Object, error) {
	return c.s.Get(ctx, "/customers/count", nil)
}
func (c Customers) Create(ctx context.Context, attributes Object) (Object, error) {
	return c.s.Post(ctx, "/customers", Object{"customer": attributes})
}
func (c Customers) Update(ctx context.Context, id any, attributes Object) (Object, error) {
	return c.s.Put(ctx, fmt.Sprintf("/customers/%v", id), Object{"customer": withID(id, attributes)})
}
func (c Customers) Delete(ctx context.Context, id any) (Object, error) {
	return c.s.Delete(ctx, fmt.Sprintf("/customers/%v", id))
}
func (c Customers) Orders(ctx context.Context, id any) (Object, error) {
	return c.s.Get(ctx, fmt.Sprintf("/customers/%v/orders", id), nil)
}

// Webhooks are the webhook subscription endpoints.
type Webhooks struct{ s *Shopify }

func (w Webhooks) List(ctx context.Context, filters url.Values) (Object, error) {
	return w.s.Get(ctx, "/webhooks", filters)
}
func (w Webhooks) Find(ctx context.Context, id any) (Object, error) {
	return w.s.Get(ctx, fmt.Sprintf("/webhooks/%v", id), nil)
}
func (w Webhooks) Create(ctx context.Context, topic, address string, attributes Object) (Object, error) {
	webhook := Object{"topic": topic, "address": address, "format": "json"}
	for key, value := range attributes {
		if _, set := webhook[key]; !set {
			webhook[key] = value
		}
	}
	return w.s.Post(ctx, "/webhooks", Object{"webhook": webhook})
}
func (w Webhooks) Delete(ctx context.Context, id any) (Object, error) {
	return w.s.Delete(ctx, fmt.Sprintf("/webhooks/%v", id))
}
