package frameworktest

import (
	"net/http"
	"testing"

	"github.com/Makennsky/kazrl/middleware"
	fiberv3 "github.com/gofiber/fiber/v3"
)

func TestFiberV3(t *testing.T) {
	serve := func(mw fiberv3.Handler) func(string) int {
		app := fiberv3.New()
		app.Use(mw)
		app.Get("/", func(c fiberv3.Ctx) error { return c.SendStatus(http.StatusOK) })
		return func(client string) int {
			resp, err := app.Test(request(client))
			if err != nil {
				t.Fatal(err)
			}
			return resp.StatusCode
		}
	}

	expect(t, "Fiber v3", serve(middleware.Fiber[fiberv3.Ctx, fiberv3.Handler](oneRequest())), sameClient, limitHit)
	expect(t, "Fiber v3 KeyByHeader", serve(middleware.FiberWithKeyFunc[fiberv3.Ctx, fiberv3.Handler](oneRequest, middleware.FiberKeyByHeader[fiberv3.Ctx]("X-Client"))), twoClients, perClient)
	expect(t, "Fiber v3 KeyByIP", serve(middleware.FiberWithKeyFunc[fiberv3.Ctx, fiberv3.Handler](oneRequest, middleware.FiberKeyByIP)), sameClient, limitHit)
}
