![Laravel Go Shopify](banners/laravel-go-shopify.png)

# Laravel Go Shopify

[![Release](https://img.shields.io/github/v/release/jeffersongoncalves/laravel-go-shopify?style=flat-square)](https://github.com/jeffersongoncalves/laravel-go-shopify/releases)
[![Tests](https://img.shields.io/github/actions/workflow/status/jeffersongoncalves/laravel-go-shopify/tests.yml?branch=main&label=tests&style=flat-square)](https://github.com/jeffersongoncalves/laravel-go-shopify/actions/workflows/tests.yml)
[![License](https://img.shields.io/github/license/jeffersongoncalves/laravel-go-shopify?style=flat-square)](LICENSE.md)

Shopify Admin API client (REST + GraphQL) for [Laravel for Go](https://laravel.com/go), built on the framework's HTTP client, so `httpclienttest` fakes work in your tests.

Go port of [jeffersongoncalves/laravel-shopify](https://github.com/jeffersongoncalves/laravel-shopify).

> Laravel for Go is in beta (0.x). This package follows it and may break with it until 1.0.

## Installation

```bash
go get github.com/jeffersongoncalves/laravel-go-shopify
```

```go
import shopify "github.com/jeffersongoncalves/laravel-go-shopify"

laravel.Options{
	Packages: []laravel.Package{shopify.New()},
}
```

## Configuration

| Env | Default | Meaning |
|---|---|---|
| `SHOPIFY_SHOP_DOMAIN` | — | `my-store`, `my-store.myshopify.com` or the admin URL, all normalised |
| `SHOPIFY_ACCESS_TOKEN` | — | Sent as `X-Shopify-Access-Token` |
| `SHOPIFY_API_VERSION` | `2024-01` | Pin the version you tested against |
| `SHOPIFY_BASE_URL` | — | Overrides the built URL (e.g. a mock server) |
| `SHOPIFY_TIMEOUT` | `30` | Seconds |

## Usage

Every call takes the request (or any context carrying the app) and returns the JSON object Shopify sent (`shopify.Object`, a `map[string]any`):

```go
func sync(r *web.Request) *web.Response {
	s := shopify.From(r)

	s.Shop(r)
	s.Products().List(r, 50, url.Values{"vendor": {"Acme"}})
	s.Products().Create(r, shopify.Object{"title": "Mug"})
	s.Orders().List(r, 50, "any", nil)
	s.Customers().Search(r, "email:ada@example.com", 10)
	s.Webhooks().Create(r, "orders/create", "https://example.com/hooks", nil)

	// GraphQL: returns data; an errors array (sent with HTTP 200) becomes an error.
	data, err := s.GraphQL(r, "{ shop { name } }", nil)

	// Anything else: raw verbs (the .json suffix is added for you).
	s.Get(r, "/inventory_levels", url.Values{"location_ids": {"1"}})
	// ...
}
```

Errors: `shopify.ErrNotConfigured` (missing domain/token, check with `errors.Is`), `*shopify.APIError{Status, Message}` (non-2xx; field validation errors are flattened to `title: can't be blank`), or the HTTP client's own errors (transport failure). The PHP package returned `null` instead.

Testing your code:

```go
httpclienttest.New(client).Respond("*.myshopify.com/*", httpclienttest.JSON(map[string]any{"shop": map[string]any{"name": "Acme"}}))
```

## Testing

```bash
go test ./...
```

## License

The MIT License (MIT). See [LICENSE](LICENSE.md).
