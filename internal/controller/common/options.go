package common

import (
	"os"
	"strconv"
	"time"

	"github.com/disaster37/operator-sdk-extra/v3/pkg/controller"
	k8scontroller "sigs.k8s.io/controller-runtime/pkg/controller"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"
)

// Environment variables used to tune the controllers at runtime, without a
// rebuild. Defaults reproduce the previous hard-coded behavior exactly.
const (
	// EnvMaxConcurrentReconciles tunes MaxConcurrentReconciles per controller.
	// controller-runtime serializes reconciles per object key, so raising it never
	// reconciles the same CR concurrently.
	EnvMaxConcurrentReconciles = "MAX_CONCURRENT_RECONCILES"
	// EnvRateLimiterBaseDelay tunes the per-item exponential backoff base delay.
	EnvRateLimiterBaseDelay = "RATE_LIMITER_BASE_DELAY"
	// EnvRateLimiterMaxDelay tunes the per-item exponential backoff max delay.
	EnvRateLimiterMaxDelay = "RATE_LIMITER_MAX_DELAY"
	// EnvRateLimiterQPS tunes the overall token bucket refill rate.
	EnvRateLimiterQPS = "RATE_LIMITER_QPS"
	// EnvRateLimiterBurst tunes the overall token bucket burst.
	EnvRateLimiterBurst = "RATE_LIMITER_BURST"
)

// ControllerOptions returns the controller-runtime options shared by every
// controller of this operator. All knobs are env-tunable; defaults reproduce the
// previous behavior exactly:
//   - MAX_CONCURRENT_RECONCILES (default 1 - the old hard-coded global default)
//   - RATE_LIMITER_BASE_DELAY   (default controller.DefaultRateLimiterBaseDelay = 1s)
//   - RATE_LIMITER_MAX_DELAY    (default controller.DefaultRateLimiterMaxDelay = 1000s)
//   - RATE_LIMITER_QPS          (default controller.DefaultRateLimiterQPS = 10)
//   - RATE_LIMITER_BURST        (default controller.DefaultRateLimiterBurst = 100)
//
// The controllerName is accepted to keep call sites uniform and to leave room for
// per-controller tuning later; the rate limiter is already per-controller because
// it is installed through WithOptions.
func ControllerOptions(controllerName string) k8scontroller.Options {
	return k8scontroller.Options{
		MaxConcurrentReconciles: GetEnvInt(EnvMaxConcurrentReconciles, 1),
		RateLimiter: controller.NewControllerRateLimiter[reconcile.Request](
			GetEnvDuration(EnvRateLimiterBaseDelay, controller.DefaultRateLimiterBaseDelay),
			GetEnvDuration(EnvRateLimiterMaxDelay, controller.DefaultRateLimiterMaxDelay),
			GetEnvFloat(EnvRateLimiterQPS, controller.DefaultRateLimiterQPS),
			GetEnvInt(EnvRateLimiterBurst, controller.DefaultRateLimiterBurst),
		),
	}
}

// GetEnvInt returns the integer value of the environment variable key, or def
// when it is unset or not a valid integer.
func GetEnvInt(key string, def int) int {
	if v, err := strconv.Atoi(os.Getenv(key)); err == nil {
		return v
	}

	return def
}

// GetEnvFloat returns the float value of the environment variable key, or def
// when it is unset or not a valid float.
func GetEnvFloat(key string, def float64) float64 {
	if v, err := strconv.ParseFloat(os.Getenv(key), 64); err == nil {
		return v
	}

	return def
}

// GetEnvDuration returns the duration value of the environment variable key (in
// Go duration syntax, e.g. 1s), or def when it is unset or not a valid duration.
func GetEnvDuration(key string, def time.Duration) time.Duration {
	if v, err := time.ParseDuration(os.Getenv(key)); err == nil {
		return v
	}

	return def
}
