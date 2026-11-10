package preview

import "context"

type ProcessLimiter interface {
	AcquireProcess() (func(), error)
}

type contextProcessLimiter interface {
	AcquireProcessContext(context.Context) (func(), error)
}

func AcquireProcess(ctx context.Context, limiter ProcessLimiter) (func(), error) {
	if l, ok := limiter.(contextProcessLimiter); ok {
		return l.AcquireProcessContext(ctx)
	}
	return limiter.AcquireProcess()
}
