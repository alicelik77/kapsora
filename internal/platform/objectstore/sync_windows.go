package objectstore

import "os"

// Windows does not support syncing directory handles through os.File.Sync.
func syncDirectory(*os.Root, string) error { return nil }
