package main

import (
	"context"
	"fmt"
	"strings"
)

// Órdenes de la TUI para el ordenador de la IA (1.10.0).
func (c *Core) computerCommand(cmd, rest string) string {
	ws := c.Workspace()
	f := strings.Fields(rest)
	do := func(in computerIn) string {
		msg, err := c.ComputerAction(in)
		if err != nil {
			return err.Error()
		}
		return msg
	}
	switch cmd {
	case "/deshacer", "/undo":
		return do(computerIn{What: "undo"})
	case "/instantaneas", "/instantáneas", "/snapshots":
		if len(f) == 2 && (f[0] == "volver" || f[0] == "restore") {
			return do(computerIn{What: "restore", ID: f[1]})
		}
		if len(f) >= 1 && (f[0] == "guardar" || f[0] == "save") {
			return do(computerIn{What: "snapshot", Text: strings.TrimSpace(strings.TrimPrefix(rest, f[0]))})
		}
		out, _ := c.snapshotsTool(context.Background(), ws, map[string]any{"action": "list"})
		return truncLines(out, 8) + "\n/instantaneas volver ID · /instantaneas guardar · /deshacer"
	case "/procesos", "/processes":
		if len(f) == 2 && (f[0] == "parar" || f[0] == "stop") {
			out, _ := stopProcess(f[1])
			return out
		}
		out, _ := processOutput("")
		return strings.TrimSpace(out) + "\n/procesos parar ID"
	case "/memoria", "/memory":
		if rest != "" {
			if _, ok := c.rememberTool(ws, rest, false, false); ok {
				return "Guardado en la memoria del proyecto"
			}
		}
		m := projectMemoryAt(ws)
		if m == "" {
			return "La memoria de este proyecto está vacía. /memoria TEXTO añade una nota."
		}
		return truncLines(m, 10)
	case "/historial", "/history":
		out, _ := projectHistoryTool(ws, map[string]any{"query": rest, "limit": 8})
		return out
	case "/aislamiento", "/sandbox":
		switch strings.ToLower(rest) {
		case "auto", "automatico", "automático":
			return do(computerIn{What: "sandbox", Mode: sbAuto})
		case "si", "sí", "on", "siempre":
			return do(computerIn{What: "sandbox", Mode: sbOn})
		case "no", "off", "nunca":
			return do(computerIn{What: "sandbox", Mode: sbOff})
		case "preparar", "prepare":
			msg, err := PrepareSandbox(context.Background(), ws)
			if err != nil {
				return err.Error()
			}
			return msg
		}
		st := SandboxState()
		s := "Aislamiento: "
		if st.Active {
			s += "activo · " + st.Name
		} else {
			s += "sin aislar"
		}
		if st.Note != "" {
			s += " · " + st.Note
		}
		for _, o := range st.Options {
			s += fmt.Sprintf("\n- %s: %s", o.Name, o.Detail)
		}
		return s + "\n/aislamiento auto|si|no|preparar"
	case "/entornos", "/runtimes":
		return strings.TrimSpace(runtimesInfo())
	}
	return chatHelp
}
