package shopify_test

import (
	"errors"
	"net/url"
	"strings"
	"testing"

	laravel "go.laravel.com"
	"go.laravel.com/httpclienttest"
	"go.laravel.com/laraveltest"

	shopify "github.com/jeffersongoncalves/laravel-go-shopify"
)

func cfg(domain string) shopify.Config {
	return shopify.Config{ShopDomain: domain, AccessToken: "shpat_test"}
}

func newApp(t *testing.T, with ...laraveltest.Option) *laraveltest.Client {
	t.Helper()
	return laraveltest.New(t, laravel.Options{Packages: []laravel.Package{shopify.New()}}, with...)
}

func TestNormalisesTheShopDomain(t *testing.T) {
	for _, domain := range []string{"my-store", "my-store.myshopify.com", "https://my-store.myshopify.com/admin"} {
		if got, _ := shopify.WithConfig(cfg(domain)).BaseURL(); got != "https://my-store.myshopify.com/admin/api/2024-01" {
			t.Errorf("BaseURL(%q) = %q", domain, got)
		}
	}
	custom := cfg("x")
	custom.BaseURL = "http://mock.test/api/"
	if got, _ := shopify.WithConfig(custom).BaseURL(); got != "http://mock.test/api" {
		t.Errorf("custom BaseURL = %q", got)
	}
	if _, err := shopify.WithConfig(shopify.Config{}).BaseURL(); !errors.Is(err, shopify.ErrNotConfigured) {
		t.Errorf("err = %v, want ErrNotConfigured", err)
	}
}

func TestSendsRESTCallsWithTheTokenAndJSONSuffix(t *testing.T) {
	client := newApp(t)
	fake := httpclienttest.New(client).
		Respond("my-store.myshopify.com/*", httpclienttest.JSON(map[string]any{"products": []any{map[string]any{"id": 1}}}))

	products, err := shopify.WithConfig(cfg("my-store")).Products().
		List(client.Context(), 10, url.Values{"vendor": {"Acme"}, "limit": {"999"}})
	if err != nil {
		t.Fatal(err)
	}
	if first := products["products"].([]any)[0].(map[string]any); first["id"] != float64(1) {
		t.Errorf("products = %v", products)
	}

	fake.AssertSent(func(req *httpclienttest.Request) bool {
		return strings.HasPrefix(req.URL, "https://my-store.myshopify.com/admin/api/2024-01/products.json?") &&
			strings.Contains(req.URL, "limit=10") && strings.Contains(req.URL, "vendor=Acme") &&
			req.HasHeader("X-Shopify-Access-Token", "shpat_test")
	})
}

func TestMapsValidationAndGraphQLErrors(t *testing.T) {
	client := newApp(t)
	httpclienttest.New(client).
		Respond("*/products.json", httpclienttest.JSON(map[string]any{"errors": map[string]any{"title": []any{"can't be blank"}}}).WithStatus(422)).
		Respond("*/graphql.json", httpclienttest.JSON(map[string]any{"errors": []any{map[string]any{"message": "Field 'x' doesn't exist"}}}))
	s := shopify.WithConfig(cfg("my-store"))

	var apiErr *shopify.APIError
	_, err := s.Products().Create(client.Context(), shopify.Object{})
	if !errors.As(err, &apiErr) || apiErr.Status != 422 || apiErr.Message != "title: can't be blank" {
		t.Errorf("err = %v", err)
	}
	_, err = s.GraphQL(client.Context(), "{ x }", nil)
	if !errors.As(err, &apiErr) || apiErr.Message != "Field 'x' doesn't exist" {
		t.Errorf("GraphQL err = %v", err)
	}
}

func TestPackageReadsTheEnvironment(t *testing.T) {
	client := newApp(t, laraveltest.Env(map[string]string{"SHOPIFY_SHOP_DOMAIN": "acme", "SHOPIFY_API_VERSION": "2025-01"}))
	if got, _ := shopify.From(client.Context()).BaseURL(); got != "https://acme.myshopify.com/admin/api/2025-01" {
		t.Errorf("BaseURL = %q", got)
	}
}
