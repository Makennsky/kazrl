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

## Benchmarks

`Allow` over 1000 keys against Valkey 9.1 in Docker on an Apple M5, the median of three runs:

| Goroutines | Token bucket | Leaky bucket | Sliding window |
|-----------:|-------------:|-------------:|---------------:|
| 1 | 225 µs | 203 µs | 213 µs |
| 16 | 30 µs | 30 µs | 37 µs |
| 64 | 12.6 µs | 13.3 µs | 13.7 µs |

Time per call, so lower is better. One goroutine waits a round trip to Redis per call; 64 share the connections and get through 73,000 to 79,000 decisions a second.

```bash
KAZRL_REDIS_ADDR=localhost:6379 go test -run '^$' -bench Allow -cpu 1,16,64 -count 3
```

## Why rueidis

A limiter sends one small script per request, from many goroutines at once. rueidis pipelines concurrent commands over shared connections by default, where a connection pool sends one command per connection at a time.

The same four commands as the token bucket's script, on the same Valkey, the median of three runs:

| Goroutines | rueidis v1.0.74 | go-redis v9.24 |
|-----------:|----------------:|---------------:|
| 1 | 200 µs | 228 µs |
| 16 | 27 µs | 35 µs |
| 64 | 13.5 µs | 20 µs |

With 64 goroutines rueidis serves about 1.5 times as many scripts. The comparison lives in [frameworktest](../frameworktest/redisclients_test.go), so go-redis stays out of this module's dependencies:

```bash
cd frameworktest && KAZRL_REDIS_ADDR=localhost:6379 go test -run '^$' -bench RedisClients -cpu 1,16,64 -count 3
```

`rueidis.NewClient` also connects to a single node, a cluster or a sentinel with the same options, and `Lua.Exec` loads the script on first use.

An app on go-redis opens a second client, a rueidis one, to the same Redis.

## Testing

```bash
go test ./...                                        # miniredis
KAZRL_REDIS_ADDR=localhost:6379 go test ./...        # also against a real Redis
```
