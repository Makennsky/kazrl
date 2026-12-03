package redisrl

import (
	"context"
	"os"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/makennsky/kazrl"
	"github.com/redis/rueidis"
)

// TestConcurrentPods runs one key from several pods at once: each pod has
// its own client and Limiters, and many goroutines call Allow, AllowN and
// Reserve. Nothing refills at this rate during the test, so exactly the
// burst passes in total: more is over-admission, less a lost slot.
func TestConcurrentPods(t *testing.T) {
	const burst, pods, goroutines, calls = 100, 4, 16, 50

	servers := map[string]struct {
		addr         string
		disableCache bool // miniredis has no CLIENT TRACKING
	}{"miniredis": {miniredis.RunT(t).Addr(), true}}
	if addr := os.Getenv("KAZRL_REDIS_ADDR"); addr != "" {
		servers["redis"] = struct {
			addr         string
			disableCache bool
		}{addr, false}
	}

	for server, s := range servers {
		for _, tt := range algorithms {
			t.Run(server+"/"+tt.name, func(t *testing.T) {
				prefix := "kazrl-test:" + strconv.FormatInt(time.Now().UnixNano(), 10) + ":"
				var admitted atomic.Int64
				var wg sync.WaitGroup

				for p := 0; p < pods; p++ {
					client, err := rueidis.NewClient(rueidis.ClientOption{InitAddress: []string{s.addr}, DisableCache: s.disableCache})
					if err != nil {
						t.Fatal(err)
					}
					defer client.Close()
					if p == 0 {
						// The key outlives the test by a day at this rate.
						defer client.Do(context.Background(), client.B().Del().Key(prefix+"a").Build())
					}
					limiters := New(Config{
						Config:  kazrl.Config{Algorithm: tt.algorithm, Rate: 0.001, Burst: burst},
						Client:  client,
						Prefix:  prefix,
						Timeout: 10 * time.Second, // on a slow runner a timeout would fail open and admit more
						OnError: func(err error) { t.Errorf("Redis error: %v", err) },
					})

					for g := 0; g < goroutines; g++ {
						wg.Add(1)
						go func() {
							defer wg.Done()
							for i := 0; i < calls; i++ {
								limiter := limiters.Get("a")
								switch i % 3 {
								case 0:
									if limiter.AllowN(2) {
										admitted.Add(2)
									}
								case 1:
									if limiter.Allow() {
										admitted.Add(1)
									}
								case 2:
									if limiter.Reserve() == 0 {
										admitted.Add(1)
									}
								}
							}
						}()
					}
				}
				wg.Wait()

				if got := admitted.Load(); got != burst {
					t.Errorf("expected exactly %d admitted across %d pods, got %d", burst, pods, got)
				}
			})
		}
	}
}
