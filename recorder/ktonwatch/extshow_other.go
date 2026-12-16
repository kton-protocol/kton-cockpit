//go:build !linux

package ktonwatch

import "os/exec"

func setParentDeath(cmd *exec.Cmd) {}
