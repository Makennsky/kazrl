package redisrl_test

import (
	"log"
	"net/http"

	"github.com/makennsky/kazrl"
	"github.com/makennsky/kazrl/middleware"
	"github.com/makennsky/kazrl/redisrl"
	"github.com/redis/rueidis"
)

func ExampleNew() {
	client, err := rueidis.NewClient(rueidis.ClientOption{InitAddress: []string{"localhost:6379"}})
	if err != nil {
		log.Fatal(err)
	}
	defer client.Close()

	// 10 requests per second per client IP, across every instance.
	limiters := redisrl.New(redisrl.Config{
		Config: kazrl.Config{Algorithm: kazrl.TokenBucket, Rate: 10, Burst: 20},
		Client: client,
		Prefix: "ratelimit:api:",
	})

	api := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {})
	http.Handle("/api/", middleware.HTTPWithLimiters(limiters, middleware.KeyByIP)(api))
	log.Fatal(http.ListenAndServe(":8080", nil))
}
