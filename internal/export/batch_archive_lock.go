//go:build linux || darwin || windows

package export

import (
	"context"
	"errors"
	"os"
	"time"
)

func acquireBatchArchiveLock(ctx context.Context, path string) (func(), error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	lock, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, errors.Join(ErrOutputUnavailable, err)
	}
	for {
		if err := ctx.Err(); err != nil {
			_ = lock.Close()
			return nil, err
		}
		acquired, err := tryArchiveLock(lock)
		if acquired {
			return func() { _ = lock.Close() }, nil
		}
		if err != nil {
			_ = lock.Close()
			return nil, errors.Join(ErrOutputUnavailable, err)
		}
		timer := time.NewTimer(10 * time.Millisecond)
		select {
		case <-ctx.Done():
			timer.Stop()
			_ = lock.Close()
			return nil, ctx.Err()
		case <-timer.C:
		}
	}
}
