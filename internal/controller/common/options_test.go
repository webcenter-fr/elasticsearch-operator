package common

import (
	"testing"
	"time"

	"github.com/disaster37/operator-sdk-extra/v3/pkg/controller"
	"github.com/stretchr/testify/assert"
)

func TestGetEnvHelpers(t *testing.T) {
	t.Run("int", func(t *testing.T) {
		t.Setenv("TEST_ENV_INT", "")
		assert.Equal(t, 3, GetEnvInt("TEST_ENV_INT", 3))

		t.Setenv("TEST_ENV_INT", "7")
		assert.Equal(t, 7, GetEnvInt("TEST_ENV_INT", 3))

		t.Setenv("TEST_ENV_INT", "not-an-int")
		assert.Equal(t, 3, GetEnvInt("TEST_ENV_INT", 3))
	})

	t.Run("float", func(t *testing.T) {
		t.Setenv("TEST_ENV_FLOAT", "")
		assert.Equal(t, 2.5, GetEnvFloat("TEST_ENV_FLOAT", 2.5))

		t.Setenv("TEST_ENV_FLOAT", "12.5")
		assert.Equal(t, 12.5, GetEnvFloat("TEST_ENV_FLOAT", 2.5))

		t.Setenv("TEST_ENV_FLOAT", "not-a-float")
		assert.Equal(t, 2.5, GetEnvFloat("TEST_ENV_FLOAT", 2.5))
	})

	t.Run("duration", func(t *testing.T) {
		t.Setenv("TEST_ENV_DURATION", "")
		assert.Equal(t, 2*time.Second, GetEnvDuration("TEST_ENV_DURATION", 2*time.Second))

		t.Setenv("TEST_ENV_DURATION", "15s")
		assert.Equal(t, 15*time.Second, GetEnvDuration("TEST_ENV_DURATION", 2*time.Second))

		t.Setenv("TEST_ENV_DURATION", "not-a-duration")
		assert.Equal(t, 2*time.Second, GetEnvDuration("TEST_ENV_DURATION", 2*time.Second))
	})
}

func TestControllerOptions(t *testing.T) {
	envVars := []string{
		EnvMaxConcurrentReconciles,
		EnvRateLimiterBaseDelay,
		EnvRateLimiterMaxDelay,
		EnvRateLimiterQPS,
		EnvRateLimiterBurst,
	}

	t.Run("defaults", func(t *testing.T) {
		for _, v := range envVars {
			t.Setenv(v, "")
		}

		opts := ControllerOptions("elasticsearch")

		assert.Equal(t, 1, opts.MaxConcurrentReconciles)
		assert.NotNil(t, opts.RateLimiter)
	})

	t.Run("env overrides", func(t *testing.T) {
		t.Setenv(EnvMaxConcurrentReconciles, "4")
		t.Setenv(EnvRateLimiterBaseDelay, "2s")
		t.Setenv(EnvRateLimiterMaxDelay, "60s")
		t.Setenv(EnvRateLimiterQPS, "20")
		t.Setenv(EnvRateLimiterBurst, "50")

		opts := ControllerOptions("elasticsearch")

		assert.Equal(t, 4, opts.MaxConcurrentReconciles)
		assert.NotNil(t, opts.RateLimiter)
	})

	t.Run("default rate limiter constants", func(t *testing.T) {
		assert.Equal(t, time.Second, controller.DefaultRateLimiterBaseDelay)
		assert.Equal(t, 1000*time.Second, controller.DefaultRateLimiterMaxDelay)
		assert.Equal(t, 10.0, controller.DefaultRateLimiterQPS)
		assert.Equal(t, 100, controller.DefaultRateLimiterBurst)
	})
}
