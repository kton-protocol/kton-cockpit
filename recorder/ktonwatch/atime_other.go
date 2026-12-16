//go:build !linux

package ktonwatch

import (
	"os"
	"time"
)

func atime(fi os.FileInfo) time.Time { return fi.ModTime() }
