package objectstore

import (
	"unsafe"

	"golang.org/x/sys/windows"
)

func availableBytes(path string) (int64, error) {
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return 0, err
	}
	var free uint64
	err = windows.GetDiskFreeSpaceEx(p, &free, nil, nil)
	_ = unsafe.Sizeof(free)
	return int64(free), err
}
