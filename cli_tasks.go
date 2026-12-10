package main

import (
	"context"
	"fmt"
	"os"
	"time"
)

// `infinito tareas`: deja las tareas programadas funcionando sin interfaz
// (en un servidor, con Termux:Boot, como servicio…). `infinito tarea ID`
// ejecuta una ya, para probarla o para lanzarla desde el cron del sistema.

func printTasks() {
	l := LoadTasks()
	if len(l) == 0 {
		fmt.Println("No hay tareas programadas. Pídeselas a la IA en el chat («cada mañana a las 8, resúmeme…»).")
		return
	}
	out, _ := (&Core{}).manageTasksTool(map[string]any{"action": "list"})
	fmt.Print(out)
}

func bootFreeLLMAPI(cfg *Config, apps *AppManager) error {
	if !apps.Installed("freellmapi") {
		if !hasPack() {
			return fmt.Errorf("FreeLLMAPI no está instalado y este binario no lleva el paquete")
		}
		fmt.Println("Instalando FreeLLMAPI…")
		if err := installPack(&progress{}, nil); err != nil {
			return err
		}
	}
	if err := apps.Start("freellmapi"); err != nil {
		return err
	}
	// Espera a que responda (la primera vez tarda un poco).
	for i := 0; i < 90; i++ {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		_, err := listModels(ctx, v1(cfg.FreeLLMAPI.URL), cfg.FreeLLMAPI.APIKey)
		cancel()
		if err == nil {
			return nil
		}
		time.Sleep(time.Second)
	}
	return fmt.Errorf("FreeLLMAPI no responde")
}

func runTasks(cfg *Config, args []string) {
	if len(args) > 0 && (args[0] == "lista" || args[0] == "list" || args[0] == "ls") {
		printTasks()
		return
	}
	apps := NewAppManager(cfg)
	core := NewCore(cfg, apps)
	if err := bootFreeLLMAPI(cfg, apps); err != nil {
		fmt.Fprintln(os.Stderr, "Aviso:", err, "(las tareas fallarán hasta que FreeLLMAPI funcione)")
	}
	core.StartScheduler()
	fmt.Printf("Infinito %s: tareas programadas en marcha (%d). Ctrl+C para parar.\n", version, len(LoadTasks()))
	fmt.Println("Historial de cada tarea:", tasksLogDir())
	done := make(chan struct{})
	onExit(apps, func() { close(done) })
	<-done
}

func runOneTask(cfg *Config, args []string) {
	if len(args) == 0 {
		printTasks()
		fmt.Println("\nUso: infinito tarea ID")
		os.Exit(2)
	}
	t := findTask(args[0])
	if t == nil {
		fmt.Fprintln(os.Stderr, "No hay ninguna tarea", args[0])
		os.Exit(1)
	}
	apps := NewAppManager(cfg)
	core := NewCore(cfg, apps)
	_, already := freeStatus(apps.freePort())
	if err := bootFreeLLMAPI(cfg, apps); err != nil {
		fmt.Fprintln(os.Stderr, "Error:", err)
		os.Exit(1)
	}
	fmt.Printf("Ejecutando «%s»…\n", t.Name)
	out, ok := core.RunTask(context.Background(), t, "la lanzaron desde la línea de órdenes")
	fmt.Println(out)
	StopProcesses()
	if !already {
		apps.StopAll() // no paramos el FreeLLMAPI de otro Infinito abierto
	}
	if !ok {
		os.Exit(1)
	}
}
