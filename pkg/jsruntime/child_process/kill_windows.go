package child_process

import "os/exec"

func isolate(*exec.Cmd) {}

// killTree ends only the child itself: Windows has no process groups to signal.
func killTree(cmd *exec.Cmd) error { return cmd.Process.Kill() }
