package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
)

// Avisos: la IA avisa al usuario cuando termina algo o pasa algo, en el
// ordenador (notify-send, notificaciones de Windows o de Termux:API) y, si
// hay secretos configurados, en el móvil con ntfy, Telegram, Discord, Slack,
// un webhook propio o por correo. También se guardan en avisos.log y la GUI
// y la TUI enseñan los últimos.

type Notice struct {
	Time  time.Time `json:"time"`
	Title string    `json:"title"`
	Text  string    `json:"text"`
}

var notices = struct {
	sync.Mutex
	l []Notice
}{}

// Notices devuelve los avisos recientes (los más nuevos al final).
func Notices() []Notice {
	notices.Lock()
	defer notices.Unlock()
	return append([]Notice(nil), notices.l...)
}

func noticesLog() string { return filepath.Join(configDir(), "avisos.log") }

func recordNotice(title, text string) {
	n := Notice{Time: time.Now(), Title: title, Text: text}
	notices.Lock()
	notices.l = append(notices.l, n)
	if len(notices.l) > 50 {
		notices.l = notices.l[len(notices.l)-50:]
	}
	notices.Unlock()
	if f, err := os.OpenFile(noticesLog(), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600); err == nil {
		fmt.Fprintf(f, "[%s] %s: %s\n", n.Time.Format("2006-01-02 15:04:05"), title, strings.ReplaceAll(text, "\n", " ⏎ "))
		f.Close()
	}
}

// notifyChannels dice qué canales hay configurados.
func notifyChannels() []string {
	l := []string{"local"}
	if secret("NTFY_TOPIC") != "" {
		l = append(l, "ntfy")
	}
	if secret("TELEGRAM_BOT_TOKEN") != "" && secret("TELEGRAM_CHAT_ID") != "" {
		l = append(l, "telegram")
	}
	if secret("DISCORD_WEBHOOK_URL") != "" {
		l = append(l, "discord")
	}
	if secret("SLACK_WEBHOOK_URL") != "" {
		l = append(l, "slack")
	}
	if secret("WEBHOOK_URL") != "" {
		l = append(l, "webhook")
	}
	return l
}

// notifyAll avisa por los canales pedidos ("" o "auto" = todos los que haya).
func notifyAll(ctx context.Context, title, text, channel string) (string, bool) {
	title = strings.TrimSpace(title)
	if title == "" {
		title = "Infinito"
	}
	text = strings.TrimSpace(text)
	recordNotice(title, text)
	var chans []string
	switch ch := strings.ToLower(strings.TrimSpace(channel)); ch {
	case "", "auto", "todos", "all":
		chans = notifyChannels()
	default:
		for _, c := range strings.Split(ch, ",") {
			if c = strings.TrimSpace(c); c != "" {
				chans = append(chans, c)
			}
		}
	}
	var res []string
	ok := true
	for _, ch := range chans {
		err := sendNotice(ctx, ch, title, text)
		if err != nil {
			res = append(res, ch+": "+err.Error())
			if ch != "local" {
				ok = false
			}
		} else {
			res = append(res, ch+": enviado")
		}
	}
	return "Aviso «" + title + "» → " + strings.Join(res, " · "), ok
}

func sendNotice(ctx context.Context, ch, title, text string) error {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	switch ch {
	case "local", "escritorio":
		return localNotify(ctx, title, text)
	case "ntfy":
		server := strings.TrimRight(secret("NTFY_SERVER"), "/")
		if server == "" {
			server = "https://ntfy.sh"
		}
		topic := secret("NTFY_TOPIC")
		if topic == "" {
			return fmt.Errorf("falta el secreto NTFY_TOPIC")
		}
		req, _ := http.NewRequestWithContext(ctx, "POST", server+"/"+url.PathEscape(topic), strings.NewReader(text))
		req.Header.Set("Title", mimeHeader(title))
		if t := secret("NTFY_TOKEN"); t != "" {
			req.Header.Set("Authorization", "Bearer "+t)
		}
		return doNotice(req)
	case "telegram":
		tok, chat := secret("TELEGRAM_BOT_TOKEN"), secret("TELEGRAM_CHAT_ID")
		if tok == "" || chat == "" {
			return fmt.Errorf("faltan los secretos TELEGRAM_BOT_TOKEN y TELEGRAM_CHAT_ID")
		}
		return postJSON(ctx, "https://api.telegram.org/bot"+tok+"/sendMessage", map[string]any{"chat_id": chat, "text": "*" + title + "*\n" + text, "parse_mode": "Markdown"})
	case "discord":
		u := secret("DISCORD_WEBHOOK_URL")
		if u == "" {
			return fmt.Errorf("falta el secreto DISCORD_WEBHOOK_URL")
		}
		return postJSON(ctx, u, map[string]any{"content": short("**"+title+"**\n"+text, 1900)})
	case "slack":
		u := secret("SLACK_WEBHOOK_URL")
		if u == "" {
			return fmt.Errorf("falta el secreto SLACK_WEBHOOK_URL")
		}
		return postJSON(ctx, u, map[string]any{"text": "*" + title + "*\n" + text})
	case "webhook":
		u := secret("WEBHOOK_URL")
		if u == "" {
			return fmt.Errorf("falta el secreto WEBHOOK_URL")
		}
		return postJSON(ctx, u, map[string]any{"title": title, "text": text, "source": "infinito", "time": time.Now().Format(time.RFC3339)})
	case "email", "correo":
		to := secret("NOTIFY_EMAIL")
		if to == "" {
			to = secret("SMTP_USER")
		}
		if to == "" {
			return fmt.Errorf("falta el secreto NOTIFY_EMAIL (o la configuración SMTP)")
		}
		_, err := sendMail([]string{to}, nil, title, text, "", nil)
		return err
	}
	return fmt.Errorf("canal desconocido (usa local, ntfy, telegram, discord, slack, webhook o email)")
}

func mimeHeader(s string) string {
	for _, r := range s {
		if r > 127 {
			return "=?UTF-8?B?" + b64(s) + "?="
		}
	}
	return s
}

func postJSON(ctx context.Context, u string, v any) error {
	b, _ := json.Marshal(v)
	req, err := http.NewRequestWithContext(ctx, "POST", u, bytes.NewReader(b))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	return doNotice(req)
}

func doNotice(req *http.Request) error {
	req.Header.Set("User-Agent", "Infinito/"+version)
	resp, err := webc.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 300))
		return fmt.Errorf("HTTP %d: %s", resp.StatusCode, short(string(b), 200))
	}
	return nil
}

// localNotify enseña una notificación en este ordenador o móvil.
func localNotify(ctx context.Context, title, text string) error {
	body := short(text, 400)
	switch {
	case runtime.GOOS == "windows":
		ps := `$ErrorActionPreference='Stop'
[Windows.UI.Notifications.ToastNotificationManager, Windows.UI.Notifications, ContentType = WindowsRuntime] | Out-Null
[Windows.Data.Xml.Dom.XmlDocument, Windows.Data.Xml.Dom.XmlDocument, ContentType = WindowsRuntime] | Out-Null
$t = [Windows.UI.Notifications.ToastNotificationManager]::GetTemplateContent([Windows.UI.Notifications.ToastTemplateType]::ToastText02)
$x = $t.GetElementsByTagName('text')
$x.Item(0).AppendChild($t.CreateTextNode($env:INF_T)) | Out-Null
$x.Item(1).AppendChild($t.CreateTextNode($env:INF_B)) | Out-Null
$app = '{1AC14E77-02E7-4E5D-B744-2EB1AE5198B7}\WindowsPowerShell\v1.0\powershell.exe'
[Windows.UI.Notifications.ToastNotificationManager]::CreateToastNotifier($app).Show([Windows.UI.Notifications.ToastNotification]::new($t))`
		cmd := exec.CommandContext(ctx, "powershell.exe", "-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass", "-Command", ps)
		cmd.Env = append(os.Environ(), "INF_T="+title, "INF_B="+body)
		procGroup(cmd)
		if out, err := cmd.CombinedOutput(); err != nil {
			return fmt.Errorf("%v %s", err, short(strings.TrimSpace(string(out)), 200))
		}
		return nil
	case isTermux() && which("termux-notification") != "":
		return exec.CommandContext(ctx, "termux-notification", "--title", title, "--content", body, "--group", "infinito").Run()
	case runtime.GOOS == "darwin":
		return exec.CommandContext(ctx, "osascript", "-e", fmt.Sprintf("display notification %q with title %q", body, title)).Run()
	case which("notify-send") != "":
		return exec.CommandContext(ctx, "notify-send", "-a", "Infinito", title, body).Run()
	}
	if f := os.Getenv("INFINITO_NOTIFY_FILE"); f != "" {
		b, _ := json.Marshal(map[string]string{"title": title, "text": body})
		return os.WriteFile(f, b, 0o600)
	}
	if isTermux() {
		return fmt.Errorf("instala Termux:API (pkg install termux-api) para ver avisos; queda guardado en avisos.log")
	}
	return fmt.Errorf("no hay sistema de notificaciones (notify-send); queda guardado en avisos.log")
}
