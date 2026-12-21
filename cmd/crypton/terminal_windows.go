package main

import (
	"os/exec"
	"strconv"
)

func configureTerminal(cmd *exec.Cmd) {
	cmd.Cancel = func() error {
		stop := exec.Command("taskkill.exe", "/PID", strconv.Itoa(cmd.Process.Pid), "/T", "/F")
		hideCmdWindow(stop)
		if err := stop.Run(); err != nil {
			return cmd.Process.Kill()
		}
		return nil
	}
}
