package objectstore

import (
	"errors"
	"os"
)

// syncDirectory makes a completed rename or removal in one bucket durable. The
// bucket directory is opened through the store's os.Root, so the name cannot
// resolve outside the storage root. A failed Close after a successful fsync is
// still an error: the durability of the directory entry is then unknown.
func syncDirectory(root *os.Root, bucket string) error {
	d, err := root.Open(bucket)
	if err != nil {
		return err
	}
	syncErr := d.Sync()
	return errors.Join(syncErr, d.Close())
}
