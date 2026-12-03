package redisrl

import (
	"os"
	"strconv"
	"testing"

	"github.com/makennsky/kazrl"
	"github.com/redis/rueidis"
)

// BenchmarkAllow measures one decision against the Redis at
// KAZRL_REDIS_ADDR, over 1000 keys like per-client limits. -cpu sets the
// goroutines: go test -bench Allow -cpu 1,16,64.
func BenchmarkAllow(b *testing.B) {
	addr := os.Getenv("KAZRL_REDIS_ADDR")
	if addr == "" {
		b.Skip("KAZRL_REDIS_ADDR is not set")
	}
	client, err := rueidis.NewClient(rueidis.ClientOption{InitAddress: []string{addr}})
	if err != nil {
		b.Fatal(err)
	}
	defer client.Close()

	for _, tt := range algorithms {
		b.Run(tt.name, func(b *testing.B) {
			// A limit nobody reaches, so every call admits and writes.
			limiters := New(Config{
				Config:  kazrl.Config{Algorithm: tt.algorithm, Rate: 1e9, Burst: 1e9},
				Client:  client,
				Prefix:  "kazrl-bench:" + tt.name + ":",
				OnError: func(err error) { b.Error(err) },
			})
			b.RunParallel(func(pb *testing.PB) {
				for i := 0; pb.Next(); i++ {
					limiters.Get(strconv.Itoa(i % 1000)).Allow()
				}
			})
		})
	}
}
