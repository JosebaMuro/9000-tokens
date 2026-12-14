package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"sync"
	"time"
)

// API de la tarjeta «Ordenador de la IA» (1.10.0): aislamiento, entornos,
// procesos en segundo plano, instantáneas, memoria e historial del proyecto.

type computerIn struct {
	What      string `json:"what"`
	ID        string `json:"id"`
	Text      string `json:"text"`
	Mode      string `json:"mode"`
	Kind      string `json:"kind"`
	Ask       *bool  `json:"ask"`
	Network   *bool  `json:"network"`
	Snapshots *bool  `json:"snapshots"`
}

var prepareState struct {
	sync.Mutex
	msg string
	err string
}

func (c *Core) computerState() map[string]any {
	ws := c.Workspace()
	snaps := ListSnapshots(ws)
	if len(snaps) > 20 {
		snaps = snaps[:20]
	}
	if snaps == nil {
		snaps = []SnapshotInfo{}
	}
	hist := ReadHistory(ws, 40)
	if hist == nil {
		hist = []HistoryEntry{}
	}
	// Lo más reciente primero.
	for i, j := 0, len(hist)-1; i < j; i, j = i+1, j-1 {
		hist[i], hist[j] = hist[j], hist[i]
	}
	c.cfg.mu.RLock()
	snapOn := !c.cfg.SnapshotsOff
	c.cfg.mu.RUnlock()
	prepareState.Lock()
	pmsg, perr := prepareState.msg, prepareState.err
	prepareState.Unlock()
	return map[string]any{
		"project": c.Project().Name, "workspace": ws,
		"sandbox": SandboxState(), "prepare_msg": pmsg, "prepare_err": perr,
		"runtimes": Runtimes(), "processes": Processes(),
		"snapshots": snaps, "snapshots_on": snapOn,
		"memory": projectMemoryAt(ws), "history": hist,
	}
}

func (g *GUIServer) computerAPI(w http.ResponseWriter, r *http.Request) {
	c := g.core
	if r.Method != http.MethodPost {
		writeJSON(w, c.computerState())
		return
	}
	var in computerIn
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&in); err != nil {
		writeErr(w, err)
		return
	}
	res, err := c.ComputerAction(in)
	if err != nil {
		writeErr(w, err)
		return
	}
	st := c.computerState()
	st["message"] = res
	writeJSON(w, st)
}

// ComputerAction aplica una acción de la tarjeta (también la usa la TUI).
func (c *Core) ComputerAction(in computerIn) (string, error) {
	ws := c.Workspace()
	switch in.What {
	case "sandbox":
		c.cfg.mu.Lock()
		switch in.Mode {
		case sbAuto, sbOn, sbOff:
			c.cfg.Sandbox = in.Mode
		default:
			c.cfg.mu.Unlock()
			return "", errors.New("modo de aislamiento desconocido")
		}
		c.cfg.SandboxKind = in.Kind
		if in.Ask != nil {
			c.cfg.SandboxAsk = *in.Ask
		}
		if in.Network != nil {
			c.cfg.SandboxNoNet = !*in.Network
		}
		c.cfg.mu.Unlock()
		forgetSandboxProbe()
		return "Aislamiento guardado", c.cfg.Save()
	case "prepare":
		prepareState.Lock()
		prepareState.msg, prepareState.err = "Preparando…", ""
		prepareState.Unlock()
		go func() {
			msg, err := PrepareSandbox(context.Background(), ws)
			prepareState.Lock()
			defer prepareState.Unlock()
			if err != nil {
				prepareState.msg, prepareState.err = "", err.Error()
			} else {
				prepareState.msg, prepareState.err = msg, ""
			}
		}()
		time.Sleep(300 * time.Millisecond)
		return "Preparando el aislamiento (puede tardar unos minutos)", nil
	case "stop_proc":
		out, ok := stopProcess(in.ID)
		if !ok {
			return "", errors.New(out)
		}
		return out, nil
	case "undo":
		if c.Busy() != "" {
			return "", errors.New("espera a que la IA termine (o páralo) antes de deshacer")
		}
		return c.UndoLastTurn()
	case "restore":
		if c.Busy() != "" {
			return "", errors.New("espera a que la IA termine (o páralo) antes de restaurar")
		}
		return RestoreSnapshot(ws, in.ID)
	case "snapshot":
		s, created, err := TakeSnapshot(ws, firstNonEmpty(in.Text, "guardada a mano"), "", false)
		if err != nil {
			return "", err
		}
		if !created {
			return "No hay cambios desde la última instantánea", nil
		}
		return "Instantánea guardada (" + s.ID + ")", nil
	case "snapshots_on":
		if in.Snapshots == nil {
			return "", errors.New("falta snapshots")
		}
		c.cfg.mu.Lock()
		c.cfg.SnapshotsOff = !*in.Snapshots
		c.cfg.mu.Unlock()
		return "Guardado", c.cfg.Save()
	case "memory":
		if err := SetProjectMemory(ws, in.Text); err != nil {
			return "", err
		}
		return "Memoria del proyecto guardada", nil
	case "clear_history":
		historyMu.Lock()
		defer historyMu.Unlock()
		if err := os.Remove(historyPath(ws)); err != nil && !os.IsNotExist(err) {
			return "", err
		}
		return "Historial borrado", nil
	}
	return "", errors.New("acción desconocida")
}
