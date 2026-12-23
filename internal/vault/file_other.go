//go:build !windows

package vault

import "os"

func replaceFile(src, dst string) error { return os.Rename(src, dst) }
