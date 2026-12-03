package frameworktest

import (
	"testing"

	"github.com/makennsky/kazrl"
	"golang.org/x/time/rate"
)

const (
	cmpRate  = 1e9 // high enough that neither limiter ever denies
	cmpBurst = 1_000_000_000
)

type allower interface{ Allow() bool }

func compareCases() []struct {
	name string
	l    allower
} {
	return []struct {
		name string
		l    allower
	}{
		{"kazrl", kazrl.NewTokenBucket(cmpRate, cmpBurst)},
		{"xrate", rate.NewLimiter(rate.Limit(cmpRate), cmpBurst)},
	}
}

func BenchmarkCompareAllow(b *testing.B) {
	for _, c := range compareCases() {
		b.Run(c.name, func(b *testing.B) {
			for i := 0; i < b.N; i++ {
				c.l.Allow()
			}
		})
	}
}

func BenchmarkCompareAllowParallel(b *testing.B) {
	for _, c := range compareCases() {
		b.Run(c.name, func(b *testing.B) {
			b.RunParallel(func(pb *testing.PB) {
				for pb.Next() {
					c.l.Allow()
				}
			})
		})
	}
}
