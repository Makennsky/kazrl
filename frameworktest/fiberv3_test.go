package frameworktest

import (
	"net/http"
	"testing"

	fiberv3 "github.com/gofiber/fiber/v3"
	"github.com/makennsky/kazrl/middleware"
)

func TestFiberV3(t *testing.T) {
	serve := func(mw fiberv3.Handler) func(string) *http.Response {
		app := fiberv3.New()
		app.Use(mw)
		app.Get("/", func(c fiberv3.Ctx) error { return c.SendStatus(http.StatusOK) })
		return func(client string) *http.Response {
			resp, err := app.Test(request(client))
			if err != nil {
				t.Fatal(err)
			}
			return resp
		}
	}

	expect(t, "Fiber v3", serve(middleware.Fiber[fiberv3.Ctx, fiberv3.Handler](oneRequest())), sameClient, limitHit)
	expect(t, "Fiber v3 KeyByHeader", serve(middleware.FiberWithKeyFunc[fiberv3.Ctx, fiberv3.Handler](oneRequest, middleware.FiberKeyByHeader[fiberv3.Ctx]("X-Client"))), twoClients, perClient)
	expect(t, "Fiber v3 KeyByIP", serve(middleware.FiberWithKeyFunc[fiberv3.Ctx, fiberv3.Handler](oneRequest, middleware.FiberKeyByIP)), sameClient, limitHit)
	expect(t, "Fiber v3 WithLimiters", serve(middleware.FiberWithLimiters[fiberv3.Ctx, fiberv3.Handler](middleware.NewLimiterMap(oneRequest), middleware.FiberKeyByIP)), sameClient, limitHit)
}
