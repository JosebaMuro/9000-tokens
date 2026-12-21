package main

import (
	"context"
	"fmt"
	"os"
	"strings"
	"time"
)

const iaLocalHelp = "/ia: estado · /ia probar [pregunta] (terminal) · /ia chat local|freellmapi · /ia imagen local|freellmapi · /ia descargar ID · /ia cancelar ID · /ia borrar ID · /ia modelo ID (chat) · /ia servidor URL [modelo] · /ia servidor quitar"

// iaLocalCommand: lo mismo para la TUI (/ia …) y la terminal (infinito ia …).
func iaLocalCommand(c *Core, rest string) string {
	f := strings.Fields(rest)
	if len(f) == 0 {
		return c.IALocalInfo().String() + "\n" + iaLocalHelp
	}
	sub, args := strings.ToLower(f[0]), f[1:]
	arg := func() string {
		if len(args) == 0 {
			return ""
		}
		return args[0]
	}
	var err error
	switch sub {
	case "chat", "imagen", "imagenes", "imágenes", "image":
		v := arg()
		if v == "" {
			return iaLocalHelp
		}
		s := IALocalSettings{}
		if sub == "chat" {
			s.Chat = &v
		} else {
			s.Imagen = &v
		}
		err = c.SetIALocal(s)
	case "descargar", "download", "bajar":
		if err = DownloadLocalModel(arg()); err == nil {
			return "Descargando " + arg() + " en segundo plano (/ia para ver cómo va)"
		}
	case "cancelar", "cancel":
		CancelLocalDownload(arg())
	case "borrar", "delete":
		err = DeleteLocalModel(arg())
	case "modelo", "model":
		v := arg()
		err = c.SetIALocal(IALocalSettings{ChatModel: &v})
	case "servidor", "server", "url":
		u, mdl := arg(), ""
		if strings.EqualFold(u, "quitar") || strings.EqualFold(u, "no") {
			u = ""
		}
		if len(args) > 1 {
			mdl = args[1]
		}
		err = c.SetIALocal(IALocalSettings{URL: &u, URLModel: &mdl})
	default:
		return iaLocalHelp
	}
	if err != nil {
		return err.Error()
	}
	return c.IALocalInfo().String()
}

// runIALocal: «infinito ia …» en la terminal. «descargar» espera a que acabe
// y «probar» hace una pregunta al modelo de chat local.
func runIALocal(cfg *Config, args []string) {
	c := NewCore(cfg, nil)
	if len(args) > 0 && (args[0] == "probar" || args[0] == "test") {
		q := "Responde en una frase: ¿de qué color es el cielo en un día despejado?"
		if len(args) > 1 {
			q = strings.Join(args[1:], " ")
		}
		local := "local"
		cfg.mu.Lock()
		old := cfg.IAChat
		cfg.IAChat = local
		cfg.mu.Unlock()
		defer func() { cfg.mu.Lock(); cfg.IAChat = old; cfg.mu.Unlock() }()
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
		defer cancel()
		defer stopLocalAI()
		be, err := c.backend(ctx, "chat", func(s string) { fmt.Println(s) })
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		t0 := time.Now()
		var sb strings.Builder
		for ev := range chatStream(ctx, be.Base, be.Key, be.Model, "", []chatMsg{{Role: "user", Content: q}}) {
			if ev.Err != nil {
				fmt.Fprintln(os.Stderr, ev.Err)
				os.Exit(1)
			}
			sb.WriteString(ev.Delta)
		}
		fmt.Printf("%s (%s, %.1f s): %s\n", be.Via, q, time.Since(t0).Seconds(), strings.TrimSpace(sb.String()))
		return
	}
	out := iaLocalCommand(c, strings.Join(args, " "))
	if len(args) > 1 && (args[0] == "descargar" || args[0] == "download") {
		id := args[1]
		for {
			d := downloads.get(id)
			if d == nil || !d.running {
				break
			}
			m := findLocalModel(id)
			fmt.Printf("\rDescargando %s: %d %%   ", id, pct(d.done, m.totalSize()))
			time.Sleep(time.Second)
		}
		fmt.Println()
		if d := downloads.get(id); d != nil && d.err != "" {
			fmt.Fprintln(os.Stderr, "No se pudo descargar:", d.err)
			os.Exit(1)
		}
		out = c.IALocalInfo().String()
	}
	fmt.Println(strings.ReplaceAll(out, "/ia", "infinito ia"))
}
