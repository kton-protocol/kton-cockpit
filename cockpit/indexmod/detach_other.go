//go:build !unix

package indexmod

import "os/exec"

func detach(*exec.Cmd) {}
