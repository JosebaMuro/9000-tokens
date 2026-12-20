//go:build windows

package main

import (
	"os/exec"
	"strconv"
	"strings"
	"syscall"
)

func detach(cmd *exec.Cmd) {
	const createNewProcessGroup = 0x00000200
	const detachedProcess = 0x00000008
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: createNewProcessGroup | detachedProcess}
}

func procGroup(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: 0x00000200 | 0x08000000} // nuevo grupo, sin ventana
}

func killTree(cmd *exec.Cmd) {
	_ = exec.Command("taskkill", "/T", "/F", "/PID", strconv.Itoa(cmd.Process.Pid)).Run()
}

// killPID cierra el proceso y sus hijos (taskkill espera a que terminen).
func killPID(pid int) {
	if pid <= 0 {
		return
	}
	c := exec.Command("taskkill", "/T", "/F", "/PID", strconv.Itoa(pid))
	c.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	_ = c.Run()
}

// pidIsNode: el proceso existe y es node.exe.
func pidIsNode(pid int) bool {
	if pid <= 0 {
		return false
	}
	c := exec.Command("tasklist", "/NH", "/FI", "PID eq "+strconv.Itoa(pid))
	c.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	out, err := c.Output()
	return err == nil && strings.Contains(strings.ToLower(string(out)), "node.exe")
}

// hideConsole: los programas de voz (PowerShell, whisper…) sin ventana negra.
func hideConsole(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
}

// interrupt pide a un programa que termine (en Windows no hay SIGINT para
// procesos sin consola: se cierra).
func interrupt(cmd *exec.Cmd) {
	if cmd.Process != nil {
		_ = cmd.Process.Kill()
	}
}
