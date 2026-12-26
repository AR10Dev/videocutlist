//go:build !linux && !darwin && !windows

package export

func availableBytes(string) (uint64, error) { return 0, errAtomicNoReplaceUnsupported }
