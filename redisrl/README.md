# kazrl/redisrl

[![Go Reference](https://pkg.go.dev/badge/github.com/makennsky/kazrl/redisrl.svg)](https://pkg.go.dev/github.com/makennsky/kazrl/redisrl)

Keeps [kazrl](../README.md) rate limits in Redis, so every instance of a service shares one limit: per-IP or per-key limits hold behind a load balancer. The core module stays free of dependencies; this one adds [rueidis](https://github.com/redis/rueidis).

```bash
go get github.com/makennsky/kazrl/redisrl
```

## Usage

```go
client, err := rueidis.NewClient(rueidis.ClientOption{InitAddress: []string{"localhost:6379"}})
if err != nil {
    log.Fatal(err)
}
defer client.Close()

limiters := redisrl.New(redisrl.Config{
    Config: kazrl.Config{Algorithm: kazrl.TokenBucket, Rate: 10, Burst: 20},
    Client: client,
    Prefix: "ratelimit:api:",
})

http.Handle("/api/", middleware.HTTPWithLimiters(limiters, middleware.KeyByIP)(api))
```

`GinWithLimiters`, `EchoWithLimiters` and `FiberWithLimiters` take the same `limiters`. `limiters.Get(key)` returns a `kazrl.RateLimiter` for use outside HTTP, and `limiters.Get("")` serves one global limit.

## How it works

- Every algorithm of the core runs as one Lua script on one key, so a decision is one round trip and Redis Cluster never sees keys in different slots.
- The scripts read the Redis clock, so instances with drifting clocks agree.
- The script returns the limiter's status with its decision, so the `X-RateLimit-*` and `Retry-After` headers cost no second round trip.
- A key expires when its limiter is back in its initial state.

## When Redis fails

Requests pass, and `OnError` gets the error. `FailClosed: true` denies them instead. `Timeout` bounds each call that takes no context, 100ms by default; `Wait` and `WaitN` use the caller's context.

## Why rueidis

A limiter sends one small script per request, from many goroutines at once. rueidis pipelines concurrent commands over shared connections by default, where a connection pool sends one command per connection at a time.

The same four-command script against Valkey 9.1 in Docker on an Apple M5:

| Goroutines | rueidis v1.0.74 | go-redis v9.24 |
|-----------:|--------:|------------:|
| 1 | 202 µs | 193 µs |
| 16 | 27 µs | 32 µs |
| 64 | 10 µs | 20 µs |

Time per script, so lower is better; with many requests in flight rueidis serves about twice as many. `rueidis.NewClient` also connects to a single node, a cluster or a sentinel with the same options, and `Lua.Exec` loads the script on first use.

An app on go-redis opens a second client, a rueidis one, to the same Redis.

## Testing

```bash
go test ./...                                        # miniredis
KAZRL_REDIS_ADDR=localhost:6379 go test ./...        # also against a real Redis
```
