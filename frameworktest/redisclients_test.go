package frameworktest

import (
	"context"
	"os"
	"strconv"
	"testing"

	goredis "github.com/redis/go-redis/v9"
	"github.com/redis/rueidis"
)

// clientScript has the commands of redisrl's token bucket: TIME, HMGET, HSET
// and PEXPIRE on one key.
const clientScript = `
local t = redis.call('TIME')
local b = redis.call('HMGET', KEYS[1], 'tokens', 'ts')
redis.call('HSET', KEYS[1], 'tokens', '1', 'ts', t[1])
redis.call('PEXPIRE', KEYS[1], 1000)
return {1, 1, 0, 0, 0}`

// BenchmarkRedisClients runs the same script with rueidis, which redisrl
// uses, and go-redis against the Redis at KAZRL_REDIS_ADDR. -cpu sets the
// goroutines: go test -bench RedisClients -cpu 1,16,64.
func BenchmarkRedisClients(b *testing.B) {
	addr := os.Getenv("KAZRL_REDIS_ADDR")
	if addr == "" {
		b.Skip("KAZRL_REDIS_ADDR is not set")
	}
	ctx := context.Background()
	key := func(i int) string { return "kazrl-bench:client:" + strconv.Itoa(i%1000) }

	rc, err := rueidis.NewClient(rueidis.ClientOption{InitAddress: []string{addr}})
	if err != nil {
		b.Fatal(err)
	}
	defer rc.Close()
	gc := goredis.NewClient(&goredis.Options{Addr: addr})
	defer gc.Close()
	rs, gs := rueidis.NewLuaScript(clientScript), goredis.NewScript(clientScript)

	b.Run("rueidis", func(b *testing.B) {
		b.RunParallel(func(pb *testing.PB) {
			for i := 0; pb.Next(); i++ {
				if err := rs.Exec(ctx, rc, []string{key(i)}, nil).Error(); err != nil {
					b.Error(err)
				}
			}
		})
	})
	b.Run("go-redis", func(b *testing.B) {
		b.RunParallel(func(pb *testing.PB) {
			for i := 0; pb.Next(); i++ {
				if err := gs.Run(ctx, gc, []string{key(i)}).Err(); err != nil {
					b.Error(err)
				}
			}
		})
	})
}
