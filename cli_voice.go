package main

import (
	"bufio"
	"context"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
)

// infinito voz …: la voz local desde la línea de órdenes (también la usan
// las pruebas de los binarios completos).
const vozUsage = `Uso:
  infinito voz                      estado de la voz local
  infinito voz decir TEXTO [-o F]   lo dice en voz alta (o lo guarda en F.wav)
  infinito voz escuchar ARCHIVO     pasa a texto un audio o vídeo
  infinito voz grabar [SEGUNDOS]    graba del micrófono y lo pasa a texto
                                    (sin segundos: hasta que pulses Intro)
  infinito voz motor local|freellmapi
  infinito voz idioma es|en|…|auto`

func runVoice(cfg *Config, args []string) {
	ensureRuntimeInstalled()
	core := NewCore(cfg, NewAppManager(cfg))
	fail := func(err error) {
		fmt.Fprintln(os.Stderr, "Error:", err)
		os.Exit(1)
	}
	sub := ""
	if len(args) > 0 {
		sub = strings.ToLower(args[0])
	}
	ctx := context.Background()
	switch sub {
	case "", "estado", "status":
		fmt.Println(strings.ReplaceAll(core.VoiceInfo().String(), " · ", "\n"))
	case "decir", "hablar", "say":
		var out string
		var words []string
		for i := 1; i < len(args); i++ {
			if (args[i] == "-o" || args[i] == "--salida") && i+1 < len(args) {
				out = args[i+1]
				i++
				continue
			}
			words = append(words, args[i])
		}
		text := strings.Join(words, " ")
		if text == "" {
			fail(fmt.Errorf("falta el texto"))
		}
		if out != "" {
			data, engine, err := localSpeak(ctx, cleanSpeech(text))
			if err != nil {
				fail(err)
			}
			if err := os.WriteFile(out, data, 0o644); err != nil {
				fail(err)
			}
			fmt.Printf("Guardado %s (%d bytes, %s)\n", out, len(data), engine)
			return
		}
		pb, err := core.SpeakAloud(ctx, text)
		if err != nil {
			fail(err)
		}
		<-pb.Done()
	case "escuchar", "transcribir", "listen":
		if len(args) < 2 {
			fail(fmt.Errorf("falta el archivo de audio"))
		}
		text, via, err := core.TranscribeFile(ctx, args[1], "")
		if err != nil {
			fail(err)
		}
		fmt.Println(text)
		fmt.Fprintln(os.Stderr, "(con "+via+")")
	case "grabar", "record", "dictar":
		rec, err := StartRecording()
		if err != nil {
			fail(err)
		}
		if len(args) > 1 {
			s, _ := strconv.Atoi(args[1])
			if s <= 0 {
				s = 5
			}
			fmt.Fprintf(os.Stderr, "Grabando %d s con %s…\n", s, rec.Via)
			time.Sleep(time.Duration(s) * time.Second)
		} else {
			fmt.Fprintf(os.Stderr, "Grabando con %s… pulsa Intro para terminar.\n", rec.Via)
			bufio.NewReader(os.Stdin).ReadString('\n')
		}
		p, err := rec.Stop()
		if err != nil {
			fail(err)
		}
		defer os.Remove(p)
		text, via, err := core.TranscribeFile(ctx, p, "")
		if err != nil {
			fail(err)
		}
		fmt.Println(text)
		fmt.Fprintln(os.Stderr, "(con "+via+")")
	case "motor", "engine":
		if len(args) < 2 {
			fmt.Println(core.VoiceMotor())
			return
		}
		if err := core.SetVoiceOptions(args[1], ""); err != nil {
			fail(err)
		}
		fmt.Println("Motor de voz:", core.VoiceMotor())
	case "idioma", "language":
		if len(args) < 2 {
			fmt.Println(core.voiceLang())
			return
		}
		if err := core.SetVoiceOptions("", args[1]); err != nil {
			fail(err)
		}
		fmt.Println("Idioma para escuchar:", core.voiceLang())
	default:
		fmt.Println(vozUsage)
		os.Exit(2)
	}
}

// ensureRuntimeInstalled instala la parte «runtime» del paquete (Node,
// Python, ffmpeg, voz…) si falta o si el binario trae una más nueva.
func ensureRuntimeInstalled() {
	if !hasPack() {
		return
	}
	if _, err := installedInfo(); err == nil && !packOutdated() {
		return
	}
	fmt.Fprintln(os.Stderr, "Instalando el paquete incluido (una sola vez)…")
	if err := installPack(&progress{}, nil); err != nil {
		fmt.Fprintln(os.Stderr, "Aviso:", err)
	}
}
