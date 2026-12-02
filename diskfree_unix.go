//go:build !windows

package main

import "syscall"

// diskFree devuelve los bytes libres del disco donde está dir (0 si no se sabe).
func diskFree(dir string) int64 {
	var st syscall.Statfs_t
	if syscall.Statfs(dir, &st) != nil {
		return 0
	}
	return int64(st.Bavail) * int64(st.Bsize)
}
