package kazrl

import (
	"context"
	"testing"
)

func BenchmarkTokenBucketAllow(b *testing.B) {
	limiter := NewTokenBucket(1000000, 100) // High rate to avoid blocking
	b.ResetTimer()
	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			limiter.Allow()
		}
	})
}

func BenchmarkTokenBucketAllowN(b *testing.B) {
	limiter := NewTokenBucket(1000000, 1000)
	b.ResetTimer()
	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			limiter.AllowN(10)
		}
	})
}

func BenchmarkTokenBucketWait(b *testing.B) {
	limiter := NewTokenBucket(1000000, 100)
	ctx := context.Background()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		limiter.Wait(ctx)
	}
}

func BenchmarkTokenBucketReserve(b *testing.B) {
	limiter := NewTokenBucket(1000000, 100)
	b.ResetTimer()
	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			limiter.Reserve()
		}
	})
}

func BenchmarkLeakyBucketAllow(b *testing.B) {
	limiter := NewLeakyBucket(1000000, 100)
	b.ResetTimer()
	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			limiter.Allow()
		}
	})
}

func BenchmarkLeakyBucketAllowN(b *testing.B) {
	limiter := NewLeakyBucket(1000000, 1000)
	b.ResetTimer()
	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			limiter.AllowN(10)
		}
	})
}

func BenchmarkLeakyBucketWait(b *testing.B) {
	limiter := NewLeakyBucket(1000000, 100)
	ctx := context.Background()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		limiter.Wait(ctx)
	}
}

func BenchmarkLeakyBucketReserve(b *testing.B) {
	limiter := NewLeakyBucket(1000000, 100)
	b.ResetTimer()
	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			limiter.Reserve()
		}
	})
}

func BenchmarkSlidingWindowAllow(b *testing.B) {
	limiter := NewSlidingWindow(1000000, 100)
	b.ResetTimer()
	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			limiter.Allow()
		}
	})
}

func BenchmarkSlidingWindowAllowN(b *testing.B) {
	limiter := NewSlidingWindow(1000000, 1000)
	b.ResetTimer()
	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			limiter.AllowN(10)
		}
	})
}

func BenchmarkSlidingWindowWait(b *testing.B) {
	limiter := NewSlidingWindow(1000000, 100)
	ctx := context.Background()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		limiter.Wait(ctx)
	}
}

func BenchmarkSlidingWindowReserve(b *testing.B) {
	limiter := NewSlidingWindow(1000000, 100)
	b.ResetTimer()
	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			limiter.Reserve()
		}
	})
}

// Comparison benchmarks for different algorithms with same config
func BenchmarkCompareAllow(b *testing.B) {
	rate := 1000.0
	burst := 100

	b.Run("TokenBucket", func(b *testing.B) {
		limiter := NewTokenBucket(rate, burst)
		b.ResetTimer()
		b.RunParallel(func(pb *testing.PB) {
			for pb.Next() {
				limiter.Allow()
			}
		})
	})

	b.Run("LeakyBucket", func(b *testing.B) {
		limiter := NewLeakyBucket(rate, burst)
		b.ResetTimer()
		b.RunParallel(func(pb *testing.PB) {
			for pb.Next() {
				limiter.Allow()
			}
		})
	})

	b.Run("SlidingWindow", func(b *testing.B) {
		limiter := NewSlidingWindow(rate, burst)
		b.ResetTimer()
		b.RunParallel(func(pb *testing.PB) {
			for pb.Next() {
				limiter.Allow()
			}
		})
	})
}
