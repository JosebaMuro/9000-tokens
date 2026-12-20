package main

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

// Registro de las herramientas de automatización de la 1.6.0.

func init() {
	agentTools = append(agentTools, autoTools...)
}

var strList = func(desc string) map[string]any {
	return map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": desc}
}

var autoTools = []toolSpec{
	{Name: "plan",
		Desc: "Lista de pasos para trabajos largos: créala al empezar (action=set con items), marca cada paso al acabarlo (action=update, index, status=hecho) y añade lo que surja (action=add). Se guarda en el proyecto y la ves en tus instrucciones mientras quede algo pendiente.",
		Params: map[string]any{
			"action": str("set, add, update, show o clear."),
			"items":  strList("Pasos del plan (action=set)."),
			"text":   str("Texto del paso (add, o para cambiarlo en update)."),
			"index":  num("Número del paso (empieza en 1) para update."),
			"status": str("pendiente, en curso, hecho o descartado (update)."),
		}, Req: []string{"action"}},
	{Name: "delegate_task",
		Desc: "Encarga una parte del trabajo a un subagente: otro agente con tus mismas herramientas y su propio contexto limpio, que trabaja solo y te devuelve un resumen. Útil para investigar algo largo, revisar muchos archivos o hacer partes independientes. Con tasks (varias) trabajan en paralelo si el usuario eligió «sin preguntar».",
		Params: map[string]any{
			"task":      str("Lo que tiene que hacer, explicado entero (el subagente no ve esta conversación)."),
			"tasks":     strList("Varias tareas independientes, una por subagente (máximo 6)."),
			"context":   str("Datos que necesita: rutas, decisiones, formato del resultado…"),
			"max_steps": num("Tope de pasos de cada subagente (por defecto 80)."),
		}},
	{Name: "schedule_task", Risky: true,
		Desc: "Programa trabajo para que lo hagas tú solo más tarde o repetidamente, sin que el usuario esté: cada día a una hora (cron), cada cierto tiempo (every), una sola vez (at) o cuando cambien archivos (watch). En cada ejecución recibes prompt como mensaje y trabajas con tus herramientas en la carpeta del proyecto; el resultado se guarda y se avisa con notify. Funciona mientras Infinito esté abierto (GUI, TUI o `infinito tareas`).",
		Params: map[string]any{
			"name":        str("Nombre corto de la tarea."),
			"prompt":      str("Instrucciones completas de lo que hay que hacer en cada ejecución (no verás esta conversación)."),
			"cron":        str("Programación cron de 5 campos: minuto hora día mes día-semana, por ejemplo «0 8 * * 1-5» (laborables a las 8:00), «*/30 * * * *», «@daily»."),
			"every":       str("Intervalo: 30m, 2h, 1d…"),
			"at":          str("Una sola vez: «2026-12-24 18:00», «18:00» o «+45m»."),
			"watch":       str("Carpeta o archivo del proyecto que vigilar: se ejecuta cuando algo cambia (recibe la lista de cambios)."),
			"auto":        boolean("true (por defecto): puede ejecutar comandos y hacer cambios sin preguntar. false: solo acciones que no piden permiso."),
			"notify":      boolean("Avisar con el resultado (por defecto true)."),
			"project":     str("Id del proyecto donde trabaja (por defecto el abierto)."),
			"max_minutes": num("Tiempo máximo de cada ejecución (por defecto 30)."),
		}, Req: []string{"name", "prompt"}},
	{Name: "manage_tasks",
		Desc: "Gestiona las tareas programadas: list (todas), show/history (detalles y resultados), run (lanzarla ya), pause, resume, edit (cambiar prompt, cron o every) o delete.",
		Params: map[string]any{
			"action": str("list, show, history, run, pause, resume, edit o delete."),
			"id":     str("Id o nombre de la tarea."),
			"prompt": str("Nuevo prompt (edit)."),
			"cron":   str("Nueva programación cron (edit)."),
			"every":  str("Nuevo intervalo (edit)."),
		}},
	{Name: "notify",
		Desc: "Avisa al usuario: notificación en el ordenador o el móvil y, si hay secretos configurados, por ntfy (NTFY_TOPIC), Telegram (TELEGRAM_BOT_TOKEN y TELEGRAM_CHAT_ID), Discord (DISCORD_WEBHOOK_URL), Slack (SLACK_WEBHOOK_URL), un webhook (WEBHOOK_URL) o correo. Úsalo al terminar trabajos largos o en tareas programadas.",
		Params: map[string]any{
			"title":   str("Título corto."),
			"message": str("Texto del aviso."),
			"channel": str("auto (por defecto: todos los configurados), local, ntfy, telegram, discord, slack, webhook o email; varios separados por comas."),
		}, Req: []string{"message"}},
	{Name: "secrets",
		Desc: "Guarda claves de API, tokens y contraseñas que te dé el usuario, sin que queden en archivos ni en el chat: action=set (name, value), list, check o delete. Úsalos escribiendo {{secret:NOMBRE}} en comandos, peticiones HTTP, el navegador o el código; los programas también los tienen como variable de entorno $NOMBRE. Nunca verás los valores.",
		Params: map[string]any{
			"action": str("set, list, check o delete."),
			"name":   str("Nombre en mayúsculas, por ejemplo OPENWEATHER_API_KEY."),
			"value":  str("Valor (solo con set)."),
		}, Req: []string{"action"}},
	{Name: "send_email", Risky: true,
		Desc: "Envía un correo (SMTP) con adjuntos del proyecto. La cuenta va en secretos: EMAIL_ADDRESS y EMAIL_PASSWORD (Gmail, Outlook, Yahoo, iCloud… se configuran solos; si no, SMTP_HOST y SMTP_PORT).",
		Params: map[string]any{
			"to":          str("Destinatarios, separados por comas."),
			"cc":          str("Copia, separados por comas."),
			"subject":     str("Asunto."),
			"body":        str("Texto del correo."),
			"html":        boolean("true si body es HTML."),
			"attachments": strList("Archivos del proyecto que adjuntar."),
		}, Req: []string{"to", "subject", "body"}},
	{Name: "read_email",
		Desc: "Lee el correo (IMAP) con la misma cuenta que send_email: list (los últimos, con filtros), read (uno entero por uid, y sus adjuntos), folders, mark_read, mark_unread o delete.",
		Params: map[string]any{
			"action":           str("list (por defecto), read, folders, mark_read, mark_unread o delete."),
			"folder":           str("Carpeta (por defecto INBOX)."),
			"uid":              num("Id del correo (read, mark_*, delete)."),
			"unread":           boolean("Solo los no leídos (list)."),
			"from":             str("Filtrar por remitente (list)."),
			"subject":          str("Filtrar por asunto (list)."),
			"text":             str("Buscar este texto (list)."),
			"since_days":       num("Solo los de los últimos N días (list)."),
			"max_results":      num("Cuántos como mucho (por defecto 15)."),
			"save_attachments": boolean("Guardar los adjuntos en el proyecto (read)."),
			"mark_read":        boolean("Marcarlo como leído al leerlo (read)."),
		}},
	{Name: "browser",
		Desc: "Maneja un navegador de verdad (Chrome/Edge/Chromium sin ventana) para webs que necesitan JavaScript, iniciar sesión, pulsar botones o rellenar formularios. open devuelve el texto y una lista de elementos numerados (ref) para click/type. La sesión (cookies, inicios de sesión) se conserva entre usos.",
		Params: map[string]any{
			"action":    str("open, elements, text, html, click, type, press, select, scroll, wait, eval, back, forward, reload, screenshot, pdf o close."),
			"url":       str("Dirección (open)."),
			"ref":       num("Número del elemento de la lista (click, type, select)."),
			"selector":  str("Selector CSS en lugar de ref (click, type, text, html, wait)."),
			"text":      str("Texto que escribir (type), opción (select), texto del botón o enlace que pulsar (click), texto que esperar (wait), o top/bottom (scroll)."),
			"submit":    boolean("Pulsar Intro después de escribir (type)."),
			"key":       str("Tecla (press): Enter, Tab, Escape, ArrowDown…"),
			"script":    str("JavaScript que ejecutar en la página (eval); devuelve su valor."),
			"path":      str("Dónde guardar la captura o el PDF, relativo al proyecto."),
			"full_page": boolean("Captura de la página entera (screenshot)."),
			"seconds":   num("Segundos de espera (wait)."),
			"pixels":    num("Píxeles de scroll."),
			"start":     num("Carácter desde el que seguir leyendo (text)."),
			"show":      boolean("Abrir el navegador con ventana para que el usuario lo vea (por ejemplo, para que inicie sesión él)."),
		}, Req: []string{"action"}},
	{Name: "scrape_page",
		Desc: "Saca datos concretos de una página web (o de un HTML del proyecto) sin navegador: lo que encaje con un selector CSS (texto o un atributo), los enlaces o las tablas como CSV. Sin selector da un resumen (título, encabezados, cuántos enlaces y tablas hay).",
		Params: map[string]any{
			"url":         str("Dirección de la página."),
			"path":        str("O un archivo HTML del proyecto."),
			"selector":    str("Selector CSS, por ejemplo «.price», «article h2 a», «#tabla tr»."),
			"attribute":   str("Atributo que sacar en vez del texto (href, src, content…) o «html»."),
			"extract":     str("links, tables o summary."),
			"max_results": num("Cuántos como mucho (por defecto 100)."),
			"save_to":     str("Guardar el resultado en este archivo del proyecto."),
		}},
	{Name: "read_document",
		Desc: "Lee el texto de un documento del proyecto: PDF, Word (.docx), Excel (.xlsx, como CSV), PowerPoint (.pptx), OpenDocument (.odt/.ods/.odp), EPUB, RTF, HTML o texto.",
		Params: map[string]any{
			"path":  str("Ruta del documento, relativa al proyecto."),
			"start": num("Carácter desde el que seguir leyendo si es largo."),
		}, Req: []string{"path"}},
	{Name: "create_document",
		Desc: "Crea un documento en el proyecto: Word (.docx), PDF o HTML a partir de Markdown (títulos, listas, negrita, tablas, código), o Excel (.xlsx) / CSV a partir de filas.",
		Params: map[string]any{
			"path":    str("Dónde guardarlo, relativo al proyecto (la extensión decide el formato)."),
			"format":  str("docx, pdf, html, xlsx, csv o md (si no va en la extensión)."),
			"content": str("Contenido en Markdown (docx, pdf, html) o CSV / tabla Markdown (xlsx, csv)."),
			"source":  str("O un archivo del proyecto con el contenido (Markdown o CSV)."),
			"rows":    map[string]any{"type": "array", "items": map[string]any{"type": "array", "items": map[string]any{}}, "description": "Filas de la hoja (xlsx, csv): la primera es la cabecera."},
			"title":   str("Título del documento."),
			"sheet":   str("Nombre de la hoja (xlsx)."),
		}, Req: []string{"path"}},
	{Name: "archive",
		Desc: "Comprime y descomprime: create (zip o tar.gz con archivos o carpetas del proyecto), extract (zip, tar, tar.gz/tgz) o list. Funciona aunque el sistema no tenga zip ni tar.",
		Params: map[string]any{
			"action":  str("create, extract o list."),
			"archive": str("Archivo comprimido, relativo al proyecto (.zip, .tar, .tar.gz o .tgz)."),
			"paths":   strList("Qué meter (create): archivos o carpetas del proyecto."),
			"dest":    str("Carpeta donde descomprimir (extract; por defecto junto al archivo)."),
		}, Req: []string{"action", "archive"}},
	{Name: "run_code", Risky: true,
		Desc: "Ejecuta un trozo de código y devuelve su salida: python, javascript (Node, siempre disponible), bash/sh, powershell o go. Mejor que run_command para cálculos, procesar datos o probar algo rápido.",
		Params: map[string]any{
			"language":        str("python, javascript, bash, sh, powershell o go."),
			"code":            str("El código completo."),
			"timeout_seconds": num("Tiempo máximo (por defecto 120)."),
			"stdin":           str("Texto de entrada para el programa."),
		}, Req: []string{"language", "code"}},
	{Name: "git",
		Desc: "Usa git en el proyecto sin shell: status, diff, log, add, commit, branch, checkout, pull, push, clone, init, stash, tag, remote, show… Pasa los argumentos como lista. push, reset, clean, rebase y borrar ramas piden permiso.",
		Params: map[string]any{
			"args": strList("Argumentos de git, por ejemplo [\"commit\", \"-am\", \"Arreglo\"] o [\"log\", \"--oneline\", \"-10\"]."),
			"dir":  str("Subcarpeta del proyecto donde ejecutarlo (vacío = la raíz)."),
		}, Req: []string{"args"},
		RiskyFn: func(a map[string]any) bool {
			l, _ := a["args"].([]any)
			if len(l) == 0 {
				return false
			}
			first := fmt.Sprint(l[0])
			all := strings.ToLower(fmt.Sprint(l))
			switch first {
			case "push", "reset", "clean", "rebase", "filter-branch", "gc", "prune", "rm", "update-ref", "reflog":
				return true
			case "branch":
				return strings.Contains(all, "-d") || strings.Contains(all, "--delete") || strings.Contains(all, "-m")
			case "checkout", "restore":
				return strings.Contains(all, " .") || strings.Contains(all, "--") || strings.Contains(all, "-f")
			case "stash":
				return strings.Contains(all, "drop") || strings.Contains(all, "clear")
			case "tag", "remote":
				return strings.Contains(all, "-d") || strings.Contains(all, "remove") || strings.Contains(all, "rm")
			}
			return false
		}},
	{Name: "clipboard",
		Desc: "Lee o escribe el portapapeles del usuario (Windows, Linux con wl-clipboard/xclip, Termux con Termux:API).",
		Params: map[string]any{
			"action": str("get o set."),
			"text":   str("Texto que copiar (set)."),
		}, Req: []string{"action"}},
	{Name: "wait_for",
		Desc: "Espera: unos segundos, a que una web responda (url), a que exista un archivo (file), a que un puerto acepte conexiones (port, por ejemplo 127.0.0.1:8000) o a que termine un proceso en segundo plano (process). Útil tras arrancar servidores o lanzar trabajos.",
		Params: map[string]any{
			"seconds": num("Segundos que esperar; con url/file/port/process es el tiempo máximo (por defecto 60, máximo 3600)."),
			"url":     str("Esperar a que esta dirección responda."),
			"file":    str("Esperar a que exista este archivo del proyecto."),
			"port":    str("Esperar a que este host:puerto acepte conexiones."),
			"process": str("Esperar a que termine este proceso de start_process."),
		}},
	{Name: "generate_video",
		Desc: "Crea un vídeo corto con IA (FreeLLMAPI) a partir de una descripción y lo guarda en el proyecto (videos/).",
		Params: map[string]any{
			"prompt": str("Descripción del vídeo (mejor en inglés)."),
			"path":   str("Dónde guardarlo, relativo al proyecto."),
		}, Req: []string{"prompt"}},
	{Name: "transcribe_audio",
		Desc: "Convierte en texto un audio o vídeo del proyecto (mp3, wav, m4a, ogg, mp4…) con Whisper en el propio equipo (o FreeLLMAPI si no hay).",
		Params: map[string]any{
			"path":     str("Archivo, relativo al proyecto."),
			"language": str("Idioma (es, en…), opcional."),
			"save_to":  str("Guardar la transcripción en este archivo del proyecto."),
		}, Req: []string{"path"}},
	{Name: "analyze_image",
		Desc: "Mira una imagen (del proyecto o de una dirección) con un modelo de visión y responde a lo que preguntes: describirla, leer su texto (OCR), sacar datos de una captura o una factura…",
		Params: map[string]any{
			"path":     str("Imagen del proyecto (png, jpg, webp, gif)."),
			"url":      str("O la dirección de una imagen."),
			"question": str("Qué quieres saber (por defecto, describirla y leer su texto)."),
		}},
}

func autoTitle(name string, a map[string]any) string {
	switch name {
	case "plan":
		switch argStr(a, "action") {
		case "update":
			return fmt.Sprintf("Plan: paso %d → %s", argInt(a, "index"), normStatus(argStr(a, "status")))
		case "add":
			return "Plan: añadir «" + short(argStr(a, "text"), 100) + "»"
		case "set":
			l, _ := a["items"].([]any)
			return fmt.Sprintf("Plan de %d pasos", len(l))
		}
		return "Ver el plan"
	case "delegate_task":
		if l, ok := a["tasks"].([]any); ok && len(l) > 0 {
			return fmt.Sprintf("Repartir entre %d subagentes", len(l))
		}
		return "Subagente: " + short(argStr(a, "task"), 140)
	case "schedule_task":
		return "Programar la tarea «" + argStr(a, "name") + "»"
	case "manage_tasks":
		act := argStr(a, "action")
		if act == "" || act == "list" {
			return "Ver las tareas programadas"
		}
		return "Tarea " + argStr(a, "id") + ": " + act
	case "notify":
		return "Avisar: " + short(firstNonEmpty(argStr(a, "title"), argStr(a, "message")), 120)
	case "secrets":
		if n := argStr(a, "name"); n != "" {
			return "Secretos: " + argStr(a, "action") + " " + normSecretName(n)
		}
		return "Ver los secretos"
	case "send_email":
		return "Enviar correo a " + argStr(a, "to") + ": " + short(argStr(a, "subject"), 100)
	case "read_email":
		if argStr(a, "action") == "read" {
			return fmt.Sprintf("Leer el correo %d", argInt(a, "uid"))
		}
		return "Mirar el correo"
	case "browser":
		act := argStr(a, "action")
		switch act {
		case "open", "":
			return "Navegador: abrir " + argStr(a, "url")
		case "click":
			return "Navegador: pulsar " + firstNonEmpty(argStr(a, "text"), refLabel(a))
		case "type":
			return "Navegador: escribir en " + refLabel(a)
		}
		return "Navegador: " + act
	case "scrape_page":
		return "Sacar datos de " + firstNonEmpty(argStr(a, "url"), argStr(a, "path"))
	case "read_document":
		return "Leer el documento " + argStr(a, "path")
	case "create_document":
		return "Crear el documento " + argStr(a, "path")
	case "archive":
		return map[string]string{"create": "Comprimir en ", "extract": "Descomprimir ", "list": "Ver dentro de "}[argStr(a, "action")] + argStr(a, "archive")
	case "run_code":
		return "Ejecutar código " + argStr(a, "language")
	case "git":
		l, _ := a["args"].([]any)
		var p []string
		for _, x := range l {
			p = append(p, fmt.Sprint(x))
		}
		return "git " + short(strings.Join(p, " "), 200)
	case "clipboard":
		if argStr(a, "action") == "set" {
			return "Copiar al portapapeles"
		}
		return "Leer el portapapeles"
	case "wait_for":
		switch {
		case argStr(a, "url") != "":
			return "Esperar a " + argStr(a, "url")
		case argStr(a, "port") != "":
			return "Esperar al puerto " + argStr(a, "port")
		case argStr(a, "file") != "":
			return "Esperar al archivo " + argStr(a, "file")
		case argStr(a, "process") != "":
			return "Esperar al proceso " + argStr(a, "process")
		}
		return fmt.Sprintf("Esperar %d s", argInt(a, "seconds"))
	case "generate_video":
		return "Crear vídeo: " + short(argStr(a, "prompt"), 120)
	case "transcribe_audio":
		return "Transcribir " + argStr(a, "path")
	case "analyze_image":
		return "Mirar la imagen " + firstNonEmpty(argStr(a, "path"), argStr(a, "url"))
	}
	return ""
}

func refLabel(a map[string]any) string {
	if r := argInt(a, "ref"); r > 0 {
		return fmt.Sprintf("[%d]", r)
	}
	return argStr(a, "selector")
}

func firstNonEmpty(l ...string) string {
	for _, s := range l {
		if strings.TrimSpace(s) != "" {
			return s
		}
	}
	return ""
}

func autoAskWhat(name string) string {
	switch name {
	case "schedule_task":
		return "quiere programar una tarea que se hará sola"
	case "send_email":
		return "quiere enviar este correo"
	case "run_code":
		return "quiere ejecutar este código"
	case "git":
		return "quiere usar git"
	}
	return ""
}

// runAutoTool ejecuta las herramientas de este archivo; handled = false si
// no es ninguna de ellas.
func (c *Core) runAutoTool(ctx context.Context, name string, a map[string]any, ws string) (string, bool, bool) {
	var out string
	ok := true
	switch name {
	case "plan":
		out, ok = planTool(ws, a)
	case "schedule_task":
		out, ok = c.scheduleTaskTool(ctx, a)
	case "manage_tasks":
		out, ok = c.manageTasksTool(a)
	case "notify":
		out, ok = notifyAll(ctx, argStr(a, "title"), argStr(a, "message"), argStr(a, "channel"))
	case "secrets":
		out, ok = secretsTool(a)
	case "send_email":
		out, ok = c.sendEmailTool(ws, a)
	case "read_email":
		out, ok = readEmailTool(ws, a)
	case "browser":
		out, ok = c.browserTool(ctx, ws, a)
	case "scrape_page":
		out, ok = scrapeTool(ctx, ws, a)
	case "read_document":
		out, ok = readDocumentTool(ws, a)
	case "create_document":
		out, ok = createDocumentTool(ws, a)
	case "archive":
		out, ok = archiveTool(ws, a)
	case "run_code":
		out, ok = runCodeTool(ctx, ws, a)
	case "git":
		out, ok = gitTool(ctx, ws, a)
	case "clipboard":
		out, ok = clipboardTool(a)
	case "wait_for":
		out, ok = waitForTool(ctx, ws, a)
	case "transcribe_audio":
		out, ok = c.transcribeTool(ctx, ws, a)
	case "analyze_image":
		out, ok = c.analyzeImageTool(ctx, ws, a)
	default:
		return "", false, false
	}
	return out, ok, true
}

// ---------- Comprimidos ----------

func archiveTool(ws string, a map[string]any) (string, bool) {
	arc, err := insideDir(ws, argStr(a, "archive"))
	if err != nil {
		return err.Error(), false
	}
	low := strings.ToLower(arc)
	isZip := strings.HasSuffix(low, ".zip")
	isTar := strings.HasSuffix(low, ".tar")
	isTgz := strings.HasSuffix(low, ".tar.gz") || strings.HasSuffix(low, ".tgz")
	if !isZip && !isTar && !isTgz {
		return "El archivo tiene que ser .zip, .tar, .tar.gz o .tgz.", false
	}
	switch argStr(a, "action") {
	case "create":
		l, _ := a["paths"].([]any)
		if len(l) == 0 {
			return "Falta paths.", false
		}
		var srcs []string
		for _, x := range l {
			p, err := insideDir(ws, fmt.Sprint(x))
			if err != nil {
				return err.Error(), false
			}
			srcs = append(srcs, p)
		}
		_ = os.MkdirAll(filepath.Dir(arc), 0o755)
		n, err := createArchive(arc, srcs, isZip, isTgz)
		if err != nil {
			os.Remove(arc)
			return err.Error(), false
		}
		st, _ := os.Stat(arc)
		return fmt.Sprintf("Creado %s con %d archivos (%s).", argStr(a, "archive"), n, humanSize(st.Size())), true
	case "extract":
		dest := filepath.Dir(arc)
		if d := argStr(a, "dest"); d != "" {
			if dest, err = insideDir(ws, d); err != nil {
				return err.Error(), false
			}
		}
		n, err := extractArchive(arc, dest, isZip, isTgz)
		if err != nil {
			return err.Error(), false
		}
		rel, _ := filepath.Rel(ws, dest)
		return fmt.Sprintf("Descomprimidos %d archivos en %s.", n, filepath.ToSlash(rel)), true
	case "list":
		names, err := listArchive(arc, isZip, isTgz)
		if err != nil {
			return err.Error(), false
		}
		if len(names) > 500 {
			names = append(names[:500], fmt.Sprintf("… y %d más", len(names)-500))
		}
		return strings.Join(names, "\n"), true
	}
	return "action tiene que ser create, extract o list.", false
}

func createArchive(dst string, srcs []string, isZip, gz bool) (int, error) {
	f, err := os.Create(dst)
	if err != nil {
		return 0, err
	}
	defer f.Close()
	n := 0
	var zw *zip.Writer
	var tw *tar.Writer
	var gw *gzip.Writer
	if isZip {
		zw = zip.NewWriter(f)
	} else {
		var w io.Writer = f
		if gz {
			gw = gzip.NewWriter(f)
			w = gw
		}
		tw = tar.NewWriter(w)
	}
	absDst, _ := filepath.Abs(dst)
	for _, src := range srcs {
		base := filepath.Dir(src)
		err := filepath.WalkDir(src, func(p string, d os.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if ap, _ := filepath.Abs(p); ap == absDst {
				return nil
			}
			rel, _ := filepath.Rel(base, p)
			rel = filepath.ToSlash(rel)
			info, err := d.Info()
			if err != nil {
				return err
			}
			if d.Type()&os.ModeSymlink != 0 {
				return nil
			}
			if zw != nil {
				h, _ := zip.FileInfoHeader(info)
				h.Name = rel
				if d.IsDir() {
					h.Name += "/"
					_, err := zw.CreateHeader(h)
					return err
				}
				h.Method = zip.Deflate
				w, err := zw.CreateHeader(h)
				if err != nil {
					return err
				}
				return copyInto(w, p)
			}
			h, _ := tar.FileInfoHeader(info, "")
			h.Name = rel
			if d.IsDir() {
				h.Name += "/"
			}
			if err := tw.WriteHeader(h); err != nil {
				return err
			}
			if d.IsDir() {
				return nil
			}
			return copyInto(tw, p)
		})
		if err != nil {
			return n, err
		}
		n++
	}
	if zw != nil {
		return countFilesZip(zw, n), zw.Close()
	}
	if err := tw.Close(); err != nil {
		return n, err
	}
	if gw != nil {
		if err := gw.Close(); err != nil {
			return n, err
		}
	}
	names, _ := listArchive(dst, false, gz)
	return len(names), nil
}

func countFilesZip(_ *zip.Writer, n int) int { return n }

func copyInto(w io.Writer, p string) error {
	f, err := os.Open(p)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = io.Copy(w, f)
	return err
}

func safeJoin(dest, name string) (string, error) {
	p := filepath.Join(dest, filepath.FromSlash(name))
	if r, err := filepath.Rel(dest, p); err != nil || r == ".." || strings.HasPrefix(r, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("el comprimido intenta escribir fuera de la carpeta (%s): no lo descomprimo", name)
	}
	return p, nil
}

func extractArchive(arc, dest string, isZip, gz bool) (int, error) {
	if err := os.MkdirAll(dest, 0o755); err != nil {
		return 0, err
	}
	n := 0
	if isZip {
		z, err := zip.OpenReader(arc)
		if err != nil {
			return 0, err
		}
		defer z.Close()
		for _, f := range z.File {
			p, err := safeJoin(dest, f.Name)
			if err != nil {
				return n, err
			}
			if f.FileInfo().IsDir() {
				os.MkdirAll(p, 0o755)
				continue
			}
			os.MkdirAll(filepath.Dir(p), 0o755)
			rc, err := f.Open()
			if err != nil {
				return n, err
			}
			out, err := os.OpenFile(p, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, f.Mode().Perm()|0o600)
			if err != nil {
				rc.Close()
				return n, err
			}
			_, err = io.Copy(out, io.LimitReader(rc, 4<<30))
			out.Close()
			rc.Close()
			if err != nil {
				return n, err
			}
			n++
		}
		return n, nil
	}
	f, err := os.Open(arc)
	if err != nil {
		return 0, err
	}
	defer f.Close()
	var r io.Reader = f
	if gz {
		g, err := gzip.NewReader(f)
		if err != nil {
			return 0, err
		}
		defer g.Close()
		r = g
	}
	tr := tar.NewReader(r)
	for {
		h, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return n, err
		}
		p, err := safeJoin(dest, h.Name)
		if err != nil {
			return n, err
		}
		switch h.Typeflag {
		case tar.TypeDir:
			os.MkdirAll(p, 0o755)
		case tar.TypeReg:
			os.MkdirAll(filepath.Dir(p), 0o755)
			out, err := os.OpenFile(p, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, os.FileMode(h.Mode).Perm()|0o600)
			if err != nil {
				return n, err
			}
			_, err = io.Copy(out, io.LimitReader(tr, 4<<30))
			out.Close()
			if err != nil {
				return n, err
			}
			n++
		}
	}
	return n, nil
}

func listArchive(arc string, isZip, gz bool) ([]string, error) {
	var names []string
	if isZip {
		z, err := zip.OpenReader(arc)
		if err != nil {
			return nil, err
		}
		defer z.Close()
		for _, f := range z.File {
			if !f.FileInfo().IsDir() {
				names = append(names, fmt.Sprintf("%s (%s)", f.Name, humanSize(int64(f.UncompressedSize64))))
			}
		}
		return names, nil
	}
	f, err := os.Open(arc)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var r io.Reader = f
	if gz {
		g, err := gzip.NewReader(f)
		if err != nil {
			return nil, err
		}
		defer g.Close()
		r = g
	}
	tr := tar.NewReader(r)
	for {
		h, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return names, err
		}
		if h.Typeflag == tar.TypeReg {
			names = append(names, fmt.Sprintf("%s (%s)", h.Name, humanSize(h.Size)))
		}
	}
	return names, nil
}

// ---------- Código ----------

func runCodeTool(ctx context.Context, ws string, a map[string]any) (string, bool) {
	lang := strings.ToLower(strings.TrimSpace(argStr(a, "language")))
	code, err := expandSecrets(argStr(a, "code"))
	if err != nil {
		return err.Error(), false
	}
	var ext string
	var prog []string
	switch lang {
	case "python", "py", "python3":
		ext = ".py"
		p := lookTool("python3", "python", "py")
		if p == "" || isTermuxRuntime() && !isTermux() {
			if b := bundledPython(); b != "" {
				p = b
			}
		}
		if p == "" {
			return "No hay Python. " + installHint("python"), false
		}
		prog = []string{p, "-u"}
	case "javascript", "js", "node", "nodejs":
		ext = ".js"
		p := lookTool("node")
		if nodeInstalled() && p == "" {
			p = nodeBin()
		}
		if p == "" {
			return "No hay Node.js.", false
		}
		prog = []string{p}
	case "bash", "sh", "shell":
		ext = ".sh"
		p := lookTool(lang, "bash", "sh")
		if p == "" && runtime.GOOS != "windows" {
			p = "/system/bin/sh"
		}
		if p == "" {
			return "No hay bash en Windows: usa powershell.", false
		}
		prog = []string{p}
	case "powershell", "ps", "ps1", "pwsh":
		ext = ".ps1"
		p := lookTool("pwsh", "powershell.exe", "powershell")
		if p == "" {
			return "No hay PowerShell.", false
		}
		prog = []string{p, "-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass", "-File"}
	case "go", "golang":
		ext = ".go"
		p := lookTool("go")
		if p == "" {
			return "No hay Go. " + installHint("golang"), false
		}
		prog = []string{p, "run"}
	default:
		return "Lenguaje no admitido: usa python, javascript, bash, sh, powershell o go.", false
	}
	dir := filepath.Join(ws, ".infinito", "codigo")
	_ = os.MkdirAll(dir, 0o755)
	f := filepath.Join(dir, "fragmento-"+randHex(3)+ext)
	if err := os.WriteFile(f, []byte(code), 0o700); err != nil {
		return err.Error(), false
	}
	defer os.Remove(f)
	secs := argInt(a, "timeout_seconds")
	if secs <= 0 {
		secs = cmdDefaultSecs
	}
	secs = min(secs, cmdMaxSecs)
	cctx, cancel := context.WithTimeout(ctx, time.Duration(secs)*time.Second)
	defer cancel()
	cmd := exec.Command(prog[0], append(prog[1:], f)...)
	cmd.Dir = ws
	cmd.Env = cmdEnv(ws)
	if s := argStr(a, "stdin"); s != "" {
		cmd.Stdin = strings.NewReader(s)
	}
	out := &limitedBuf{max: toolOutMax}
	cmd.Stdout, cmd.Stderr = out, out
	procGroup(cmd)
	if err := cmd.Start(); err != nil {
		return "No se pudo ejecutar: " + err.Error(), false
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case <-done:
	case <-cctx.Done():
		killTree(cmd)
		<-done
		return out.String() + fmt.Sprintf("\n[detenido: superó %d s]", secs), false
	}
	res := out.String()
	if strings.TrimSpace(res) == "" {
		res = "(sin salida)"
	}
	code2 := cmd.ProcessState.ExitCode()
	return res + fmt.Sprintf("\n[código de salida: %d]", code2), code2 == 0
}

func installHint(pkg string) string {
	switch {
	case isTermux():
		return "Instálalo con: pkg install -y " + pkg
	case runtime.GOOS == "windows":
		return "Instálalo con winget (por ejemplo: winget install Python.Python.3.12)."
	case isTermuxRuntime():
		return "En la app de Android no se pueden instalar lenguajes: usa javascript."
	}
	return "Instálalo con el gestor de paquetes (apt, dnf, pacman…)."
}

// ---------- git ----------

func gitTool(ctx context.Context, ws string, a map[string]any) (string, bool) {
	l, _ := a["args"].([]any)
	if len(l) == 0 {
		return "Falta args.", false
	}
	var args []string
	for _, x := range l {
		s, err := expandSecrets(fmt.Sprint(x))
		if err != nil {
			return err.Error(), false
		}
		args = append(args, s)
	}
	var pre []string
	g := lookTool("git")
	if g == "" || isTermuxRuntime() && !isTermux() {
		g = bundledGit()
	}
	if g == "" {
		// Sin git en el equipo: el integrado (go-git) en un proceso aparte.
		exe, err := os.Executable()
		if err != nil {
			return "No hay git. " + installHint("git"), false
		}
		g = exe
		pre = []string{"git"}
	}
	dir := ws
	if d := argStr(a, "dir"); d != "" {
		var err error
		if dir, err = insideDir(ws, d); err != nil {
			return err.Error(), false
		}
	}
	cctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(cctx, g, append(append(pre, "-c", "color.ui=false", "-c", "core.pager=cat"), args...)...)
	cmd.Dir = dir
	cmd.Env = cmdEnv(ws)
	out := &limitedBuf{max: toolOutMax}
	cmd.Stdout, cmd.Stderr = out, out
	err := cmd.Run()
	res := strings.TrimSpace(out.String())
	if res == "" {
		res = "(sin salida)"
	}
	if err != nil {
		return res + "\n[error: " + err.Error() + "]", false
	}
	return res, true
}

// ---------- Portapapeles ----------

func clipboardTool(a map[string]any) (string, bool) {
	switch argStr(a, "action") {
	case "set":
		t := argStr(a, "text")
		var cmd *exec.Cmd
		switch {
		case runtime.GOOS == "windows":
			cmd = exec.Command("powershell.exe", "-NoProfile", "-Command", "$input | Set-Clipboard")
		case runtime.GOOS == "darwin":
			cmd = exec.Command("pbcopy")
		case which("termux-clipboard-set") != "":
			cmd = exec.Command("termux-clipboard-set")
		case which("wl-copy") != "":
			cmd = exec.Command("wl-copy")
		case which("xclip") != "":
			cmd = exec.Command("xclip", "-selection", "clipboard")
		case which("xsel") != "":
			cmd = exec.Command("xsel", "--clipboard", "--input")
		default:
			return "No hay portapapeles accesible. " + clipHint(), false
		}
		cmd.Stdin = strings.NewReader(t)
		if out, err := cmd.CombinedOutput(); err != nil {
			return "No se pudo copiar: " + err.Error() + " " + short(string(out), 200), false
		}
		return fmt.Sprintf("Copiado al portapapeles (%d caracteres).", len([]rune(t))), true
	case "get":
		var cmd *exec.Cmd
		switch {
		case runtime.GOOS == "windows":
			cmd = exec.Command("powershell.exe", "-NoProfile", "-Command", "Get-Clipboard -Raw")
		case runtime.GOOS == "darwin":
			cmd = exec.Command("pbpaste")
		case which("termux-clipboard-get") != "":
			cmd = exec.Command("termux-clipboard-get")
		case which("wl-paste") != "":
			cmd = exec.Command("wl-paste", "--no-newline")
		case which("xclip") != "":
			cmd = exec.Command("xclip", "-selection", "clipboard", "-o")
		case which("xsel") != "":
			cmd = exec.Command("xsel", "--clipboard", "--output")
		default:
			return "No hay portapapeles accesible. " + clipHint(), false
		}
		out, err := cmd.Output()
		if err != nil {
			return "No se pudo leer: " + err.Error(), false
		}
		if len(out) == 0 {
			return "(el portapapeles está vacío)", true
		}
		return short(string(out), toolOutMax), true
	}
	return "action tiene que ser get o set.", false
}

func clipHint() string {
	switch {
	case isTermux():
		return "Instala Termux:API (pkg install termux-api y la app Termux:API)."
	case isTermuxRuntime():
		return "La app de Android no deja usar el portapapeles desde aquí."
	}
	return "Instala wl-clipboard (Wayland) o xclip (X11)."
}

// ---------- Esperar ----------

func waitForTool(ctx context.Context, ws string, a map[string]any) (string, bool) {
	secs := argInt(a, "seconds")
	cond := argStr(a, "url") != "" || argStr(a, "file") != "" || argStr(a, "port") != "" || argStr(a, "process") != ""
	if secs <= 0 {
		secs = 60
		if !cond {
			secs = 5
		}
	}
	secs = min(secs, 3600)
	deadline := time.Now().Add(time.Duration(secs) * time.Second)
	sleep := func(d time.Duration) bool {
		select {
		case <-ctx.Done():
			return false
		case <-time.After(d):
			return true
		}
	}
	if !cond {
		if !sleep(time.Duration(secs) * time.Second) {
			return "Cancelado.", false
		}
		return fmt.Sprintf("Esperados %d s.", secs), true
	}
	start := time.Now()
	check := func() (bool, string) {
		if u := argStr(a, "url"); u != "" {
			cctx, cancel := context.WithTimeout(ctx, 10*time.Second)
			defer cancel()
			req, err := http.NewRequestWithContext(cctx, "GET", u, nil)
			if err != nil {
				return false, err.Error()
			}
			resp, err := http.DefaultClient.Do(req)
			if err != nil {
				return false, ""
			}
			resp.Body.Close()
			return resp.StatusCode < 500, fmt.Sprintf("%s responde (HTTP %d)", u, resp.StatusCode)
		}
		if f := argStr(a, "file"); f != "" {
			p, err := insideDir(ws, f)
			if err != nil {
				return false, err.Error()
			}
			if st, err := os.Stat(p); err == nil {
				return true, fmt.Sprintf("%s existe (%s)", f, humanSize(st.Size()))
			}
			return false, ""
		}
		if hp := argStr(a, "port"); hp != "" {
			if !strings.Contains(hp, ":") {
				hp = "127.0.0.1:" + hp
			}
			c, err := net.DialTimeout("tcp", hp, 2*time.Second)
			if err != nil {
				return false, ""
			}
			c.Close()
			return true, hp + " acepta conexiones"
		}
		id := argStr(a, "process")
		bgProcs.Lock()
		p := bgProcs.m[id]
		bgProcs.Unlock()
		if p == nil {
			return true, "No hay ningún proceso " + id
		}
		select {
		case <-p.done:
			res, _ := processOutput(id)
			return true, res
		default:
			return false, ""
		}
	}
	for {
		ok, msg := check()
		if ok {
			return fmt.Sprintf("Listo tras %s: %s", time.Since(start).Round(time.Second), msg), true
		}
		if time.Now().After(deadline) {
			return fmt.Sprintf("No ocurrió en %d s.", secs), false
		}
		if !sleep(time.Second) {
			return "Cancelado.", false
		}
	}
}

// ---------- Audio e imágenes con FreeLLMAPI ----------

func (c *Core) transcribeTool(ctx context.Context, ws string, a map[string]any) (string, bool) {
	p, err := insideDir(ws, argStr(a, "path"))
	if err != nil {
		return err.Error(), false
	}
	if st, err := os.Stat(p); err != nil {
		return err.Error(), false
	} else if st.Size() > 100<<20 && localSTTEngine() == "" {
		return "El archivo pasa de 100 MB: córtalo antes (por ejemplo con ffmpeg).", false
	}
	// 1.16.0: Whisper local primero (o FreeLLMAPI, según el motor de voz).
	text, via, err := c.TranscribeFile(ctx, p, argStr(a, "language"))
	if err != nil {
		return "No se pudo transcribir: " + err.Error() + " (la versión completa de Infinito trae Whisper local; también vale un proveedor con Whisper en FreeLLMAPI, como Groq).", false
	}
	text = strings.TrimSpace(text)
	if s := argStr(a, "save_to"); s != "" {
		if sp, err := insideDir(ws, s); err == nil {
			_ = os.MkdirAll(filepath.Dir(sp), 0o755)
			_ = os.WriteFile(sp, []byte(text+"\n"), 0o644)
			text = "Guardado en " + s + ".\n\n" + text
		}
	}
	return short(text+"\n\n(transcrito con "+via+")", docMaxChars), true
}

// remoteTranscribe pasa a texto un archivo con FreeLLMAPI (/audio/transcriptions).
func (c *Core) remoteTranscribe(ctx context.Context, p, lang string) (string, error) {
	data, err := os.ReadFile(p)
	if err != nil {
		return "", err
	}
	if len(data) > 100<<20 {
		return "", errors.New("el archivo pasa de 100 MB")
	}
	if err := c.ensureFreeLLMAPI(ctx, nil); err != nil {
		return "", err
	}
	base, key := c.endpoint()
	var lastErr string
	for _, model := range []string{"auto", "whisper-large-v3", "whisper-1"} {
		var buf bytes.Buffer
		mw := multipart.NewWriter(&buf)
		fw, _ := mw.CreateFormFile("file", filepath.Base(p))
		fw.Write(data)
		mw.WriteField("model", model)
		mw.WriteField("response_format", "json")
		if lang != "" {
			mw.WriteField("language", lang)
		}
		mw.Close()
		cctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
		req, _ := http.NewRequestWithContext(cctx, "POST", base+"/audio/transcriptions", &buf)
		req.Header.Set("Content-Type", mw.FormDataContentType())
		if key != "" {
			req.Header.Set("Authorization", "Bearer "+key)
		}
		resp, err := httpc.Do(req)
		if err != nil {
			cancel()
			return "", err
		}
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
		resp.Body.Close()
		cancel()
		if resp.StatusCode/100 != 2 {
			lastErr = apiError(resp.StatusCode, b).Error()
			if resp.StatusCode == 404 || resp.StatusCode == 501 {
				break
			}
			continue
		}
		var r struct {
			Text string `json:"text"`
		}
		text := string(b)
		if json.Unmarshal(b, &r) == nil && r.Text != "" {
			text = r.Text
		}
		return strings.TrimSpace(text), nil
	}
	return "", errors.New("FreeLLMAPI no pudo transcribirlo: " + lastErr)
}

func (c *Core) analyzeImageTool(ctx context.Context, ws string, a map[string]any) (string, bool) {
	var imgURL string
	if u := strings.TrimSpace(argStr(a, "url")); u != "" {
		imgURL = u
	} else {
		p, err := insideDir(ws, argStr(a, "path"))
		if err != nil {
			return err.Error(), false
		}
		data, err := os.ReadFile(p)
		if err != nil {
			return err.Error(), false
		}
		if len(data) > 20<<20 {
			return "La imagen pasa de 20 MB.", false
		}
		ct := mime.TypeByExtension(strings.ToLower(filepath.Ext(p)))
		if !strings.HasPrefix(ct, "image/") {
			ct = http.DetectContentType(data)
		}
		imgURL = "data:" + ct + ";base64," + base64.StdEncoding.EncodeToString(data)
	}
	q := argStr(a, "question")
	if q == "" {
		q = "Describe la imagen con detalle y copia todo el texto que aparezca en ella. Responde en español."
	}
	base, key := c.endpoint()
	mdl, _ := c.requestModel()
	body := map[string]any{"model": mdl, "stream": false, "messages": []any{map[string]any{"role": "user", "content": []any{
		map[string]any{"type": "text", "text": q},
		map[string]any{"type": "image_url", "image_url": map[string]any{"url": imgURL}},
	}}}}
	b, _ := json.Marshal(body)
	cctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	req, _ := http.NewRequestWithContext(cctx, "POST", base+"/chat/completions", bytes.NewReader(b))
	req.Header.Set("Content-Type", "application/json")
	if key != "" {
		req.Header.Set("Authorization", "Bearer "+key)
	}
	resp, err := httpc.Do(req)
	if err != nil {
		return "No se pudo analizar: " + err.Error(), false
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if resp.StatusCode/100 != 2 {
		return "FreeLLMAPI no pudo mirar la imagen: " + apiError(resp.StatusCode, data).Error() + " (hace falta un proveedor con modelos de visión, como Gemini o Groq).", false
	}
	var r struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(data, &r); err != nil || len(r.Choices) == 0 {
		return "Respuesta no válida: " + short(string(data), 300), false
	}
	return strings.TrimSpace(r.Choices[0].Message.Content), true
}
