//go:build !linux && !darwin

package export

import (
	"context"
	"errors"
)

func acquireBatchArchiveLock(context.Context, string) (func(), error) {
	return nil, errors.Join(ErrOutputUnavailable, errors.New("batch archive publication requires a process-shared filesystem lock"))
}
