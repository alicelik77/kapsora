package objectstore

import (
	"fmt"
	"math"
	"math/bits"

	"golang.org/x/sys/unix"
)

func availableBytes(path string) (int64, error) {
	var s unix.Statfs_t
	if err := unix.Statfs(path, &s); err != nil {
		return 0, err
	}
	if s.Bsize <= 0 {
		return 0, fmt.Errorf("objectstore: statfs reported block size %d", s.Bsize)
	}
	hi, free := bits.Mul64(s.Bavail, uint64(s.Bsize))
	// More free space than an int64 can count is reported as the largest count:
	// the caller only compares it with a budget.
	if hi != 0 || free > math.MaxInt64 {
		return math.MaxInt64, nil
	}
	return int64(free), nil
}
