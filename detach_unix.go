//go:build !windows

package main

import (
	"os"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
	"time"
)

func detach(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
}

func procGroup(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
}

func killTree(cmd *exec.Cmd) {
	pid := cmd.Process.Pid
	_ = syscall.Kill(-pid, syscall.SIGTERM)
	go func() {
		time.Sleep(4 * time.Second)
		_ = syscall.Kill(-pid, syscall.SIGKILL)
	}()
}

// killPID cierra el grupo de procesos de pid y espera a que termine (como
// mucho unos 4 s, luego SIGKILL). Espera de verdad: si Infinito sale justo
// después, un FreeLLMAPI a medio cerrar seguiría ocupando el puerto y el
// siguiente arranque fallaría con EADDRINUSE.
func killPID(pid int) {
	if pid <= 0 {
		return
	}
	_ = syscall.Kill(-pid, syscall.SIGTERM)
	_ = syscall.Kill(pid, syscall.SIGTERM)
	for i := 0; i < 40; i++ {
		time.Sleep(100 * time.Millisecond)
		if !pidAlive(pid) {
			return
		}
	}
	_ = syscall.Kill(-pid, syscall.SIGKILL)
	_ = syscall.Kill(pid, syscall.SIGKILL)
	for i := 0; i < 10 && pidAlive(pid); i++ {
		time.Sleep(100 * time.Millisecond)
	}
}

func pidAlive(pid int) bool {
	if syscall.Kill(pid, 0) != nil {
		return false
	}
	// Un hijo ya muerto pero sin recoger (zombi) no ocupa el puerto.
	if b, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat"); err == nil {
		if i := strings.LastIndexByte(string(b), ')'); i > 0 && i+2 < len(b) && b[i+2] == 'Z' {
			return false
		}
	}
	return true
}

// pidIsNode: el proceso existe y es Node (para no matar otro programa que
// haya heredado el número de un FreeLLMAPI antiguo).
func pidIsNode(pid int) bool {
	if pid <= 0 || !pidAlive(pid) {
		return false
	}
	b, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/cmdline")
	if err != nil {
		// Sin /proc (macOS): solo nos fiamos de que siga vivo.
		return true
	}
	first := strings.SplitN(string(b), "\x00", 2)[0]
	return strings.Contains(first, "node")
}

func hideConsole(cmd *exec.Cmd) {}

// interrupt pide a un programa que termine como con Ctrl+C (las grabadoras
// cierran bien el WAV con SIGINT).
func interrupt(cmd *exec.Cmd) {
	if cmd.Process != nil {
		_ = cmd.Process.Signal(syscall.SIGINT)
	}
}
