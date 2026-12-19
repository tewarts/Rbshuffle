package main

import (
	"os/exec"
	"syscall"
)

// hidden keeps helper commands from flashing a console window.
func hidden(c *exec.Cmd) *exec.Cmd {
	c.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	return c
}
