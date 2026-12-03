// Package frameworktest builds the kazrl middleware into real Gin, Echo and
// Fiber apps. It is a module of its own, so kazrl itself stays free of
// dependencies.
package frameworktest

import (
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/gofiber/fiber/v2"
	"github.com/labstack/echo/v4"
	"github.com/makennsky/kazrl"
	"github.com/makennsky/kazrl/middleware"
)

// One request per client, then 429 for the next second.
func oneRequest() kazrl.RateLimiter { return kazrl.NewTokenBucket(1, 1) }

// request builds a request from client, as its peer address and in X-Client.
func request(client string) *http.Request {
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.RemoteAddr = client + ":1234"
	req.Header.Set("X-Client", client)
	return req
}

// expect sends one request per client and compares the status codes. Every
// response must carry the limit, and a denied one Retry-After.
func expect(t *testing.T, name string, serve func(client string) *http.Response, clients []string, want []int) {
	t.Helper()
	got := make([]int, len(clients))
	for i, client := range clients {
		resp := serve(client)
		got[i] = resp.StatusCode
		if limit := resp.Header.Get("X-RateLimit-Limit"); limit != "1" {
			t.Errorf("%s: expected X-RateLimit-Limit 1, got %q", name, limit)
		}
		if retry := resp.Header.Get("Retry-After"); (resp.StatusCode == http.StatusTooManyRequests) != (retry == "1") {
			t.Errorf("%s: status %d came with Retry-After %q", name, resp.StatusCode, retry)
		}
	}
	if !slices.Equal(got, want) {
		t.Errorf("%s: expected %v, got %v", name, want, got)
	}
}

var (
	sameClient = []string{"1.1.1.1", "1.1.1.1"}
	twoClients = []string{"1.1.1.1", "2.2.2.2", "1.1.1.1"}
	limitHit   = []int{http.StatusOK, http.StatusTooManyRequests}
	perClient  = []int{http.StatusOK, http.StatusOK, http.StatusTooManyRequests}
)

func TestGin(t *testing.T) {
	gin.SetMode(gin.TestMode)
	serve := func(mw gin.HandlerFunc) func(string) *http.Response {
		r := gin.New()
		r.Use(mw)
		r.GET("/", func(c *gin.Context) { c.Status(http.StatusOK) })
		return func(client string) *http.Response {
			rec := httptest.NewRecorder()
			r.ServeHTTP(rec, request(client))
			return rec.Result()
		}
	}

	expect(t, "Gin", serve(middleware.Gin[*gin.Context](oneRequest())), sameClient, limitHit)
	expect(t, "GinKeyByIP", serve(middleware.GinWithKeyFunc(oneRequest, middleware.GinKeyByIP[*gin.Context])), twoClients, perClient)
	expect(t, "GinKeyByHeader", serve(middleware.GinWithKeyFunc(oneRequest, middleware.GinKeyByHeader[*gin.Context]("X-Client"))), twoClients, perClient)
	expect(t, "GinWithLimiters", serve(middleware.GinWithLimiters(middleware.NewLimiterMap(oneRequest), middleware.GinKeyByIP[*gin.Context])), twoClients, perClient)
}

func TestEcho(t *testing.T) {
	serve := func(mw echo.MiddlewareFunc) func(string) *http.Response {
		e := echo.New()
		e.Use(mw)
		e.GET("/", func(c echo.Context) error { return c.NoContent(http.StatusOK) })
		return func(client string) *http.Response {
			rec := httptest.NewRecorder()
			e.ServeHTTP(rec, request(client))
			return rec.Result()
		}
	}

	expect(t, "Echo", serve(middleware.Echo[echo.Context, echo.HandlerFunc](oneRequest())), sameClient, limitHit)
	expect(t, "EchoKeyByIP", serve(middleware.EchoWithKeyFunc[echo.Context, echo.HandlerFunc](oneRequest, middleware.EchoKeyByIP)), twoClients, perClient)
	expect(t, "EchoKeyByPath", serve(middleware.EchoWithKeyFunc[echo.Context, echo.HandlerFunc](oneRequest, middleware.EchoKeyByPath)), sameClient, limitHit)
	expect(t, "EchoWithLimiters", serve(middleware.EchoWithLimiters[echo.Context, echo.HandlerFunc](middleware.NewLimiterMap(oneRequest), middleware.EchoKeyByIP)), twoClients, perClient)
}

func TestFiber(t *testing.T) {
	serve := func(mw fiber.Handler) func(string) *http.Response {
		app := fiber.New()
		app.Use(mw)
		app.Get("/", func(c *fiber.Ctx) error { return c.SendStatus(http.StatusOK) })
		return func(client string) *http.Response {
			resp, err := app.Test(request(client))
			if err != nil {
				t.Fatal(err)
			}
			return resp
		}
	}

	// app.Test gives every request the same peer address, so only the header
	// tells the clients apart.
	expect(t, "Fiber", serve(middleware.Fiber[*fiber.Ctx, fiber.Handler](oneRequest())), sameClient, limitHit)
	expect(t, "FiberKeyByHeader", serve(middleware.FiberWithKeyFunc[*fiber.Ctx, fiber.Handler](oneRequest, middleware.FiberKeyByHeader[*fiber.Ctx]("X-Client"))), twoClients, perClient)
	expect(t, "FiberKeyByIP", serve(middleware.FiberWithKeyFunc[*fiber.Ctx, fiber.Handler](oneRequest, middleware.FiberKeyByIP)), sameClient, limitHit)
	expect(t, "FiberKeyByPath", serve(middleware.FiberWithKeyFunc[*fiber.Ctx, fiber.Handler](oneRequest, middleware.FiberKeyByPath)), sameClient, limitHit)
	expect(t, "FiberWithLimiters", serve(middleware.FiberWithLimiters[*fiber.Ctx, fiber.Handler](middleware.NewLimiterMap(oneRequest), middleware.FiberKeyByIP)), sameClient, limitHit)
}
