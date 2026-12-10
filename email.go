package main

import (
	"bytes"
	"crypto/tls"
	"encoding/base64"
	"fmt"
	"io"
	"mime"
	"net"
	"net/smtp"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/emersion/go-imap"
	"github.com/emersion/go-imap/client"
	_ "github.com/emersion/go-message/charset"
	"github.com/emersion/go-message/mail"
)

// Correo: enviar con SMTP y leer con IMAP. Los datos de la cuenta van en
// secretos: EMAIL_ADDRESS y EMAIL_PASSWORD bastan para Gmail, Outlook,
// Yahoo, iCloud, GMX y otros conocidos; para el resto, SMTP_HOST/SMTP_PORT e
// IMAP_HOST/IMAP_PORT (y si el usuario es otro, SMTP_USER/IMAP_USER).

func b64(s string) string { return base64.StdEncoding.EncodeToString([]byte(s)) }

var mailHosts = map[string][2]string{
	"gmail.com":      {"smtp.gmail.com", "imap.gmail.com"},
	"googlemail.com": {"smtp.gmail.com", "imap.gmail.com"},
	"outlook.com":    {"smtp-mail.outlook.com", "outlook.office365.com"},
	"hotmail.com":    {"smtp-mail.outlook.com", "outlook.office365.com"},
	"hotmail.es":     {"smtp-mail.outlook.com", "outlook.office365.com"},
	"live.com":       {"smtp-mail.outlook.com", "outlook.office365.com"},
	"yahoo.com":      {"smtp.mail.yahoo.com", "imap.mail.yahoo.com"},
	"yahoo.es":       {"smtp.mail.yahoo.com", "imap.mail.yahoo.com"},
	"icloud.com":     {"smtp.mail.me.com", "imap.mail.me.com"},
	"me.com":         {"smtp.mail.me.com", "imap.mail.me.com"},
	"gmx.com":        {"mail.gmx.com", "imap.gmx.com"},
	"gmx.es":         {"mail.gmx.com", "imap.gmx.com"},
	"zoho.com":       {"smtp.zoho.com", "imap.zoho.com"},
	"yandex.com":     {"smtp.yandex.com", "imap.yandex.com"},
	"proton.me":      {"127.0.0.1", "127.0.0.1"}, // Proton Mail Bridge
}

type mailAccount struct {
	addr, user, pass, host string
	port                   int
}

func firstSecret(names ...string) string {
	for _, n := range names {
		if v := secret(n); v != "" {
			return v
		}
	}
	return ""
}

func mailAccountFor(kind string) (mailAccount, error) {
	var a mailAccount
	a.addr = firstSecret("EMAIL_ADDRESS", "SMTP_FROM", "SMTP_USER", "IMAP_USER")
	K := strings.ToUpper(kind)
	a.user = firstSecret(K+"_USER", "EMAIL_ADDRESS", "SMTP_USER", "IMAP_USER")
	a.pass = firstSecret(K+"_PASSWORD", "EMAIL_PASSWORD", "SMTP_PASSWORD", "IMAP_PASSWORD")
	a.host = secret(K + "_HOST")
	if p, err := strconv.Atoi(secret(K + "_PORT")); err == nil {
		a.port = p
	}
	if a.addr == "" {
		a.addr = a.user
	}
	if a.host == "" {
		dom := strings.ToLower(a.addr[strings.LastIndex(a.addr, "@")+1:])
		if h, ok := mailHosts[dom]; ok {
			if kind == "smtp" {
				a.host = h[0]
			} else {
				a.host = h[1]
			}
		}
	}
	if a.port == 0 {
		a.port = map[string]int{"smtp": 587, "imap": 993}[kind]
		if a.host == "127.0.0.1" { // Proton Mail Bridge
			a.port = map[string]int{"smtp": 1025, "imap": 1143}[kind]
		}
	}
	if a.user == "" || a.pass == "" {
		return a, fmt.Errorf("falta la cuenta de correo: guarda con secrets EMAIL_ADDRESS y EMAIL_PASSWORD (en Gmail, una «contraseña de aplicación»)")
	}
	if a.host == "" {
		return a, fmt.Errorf("no conozco el servidor de %s: guarda con secrets %s_HOST (y %s_PORT si no es el normal)", a.addr, K, K)
	}
	return a, nil
}

// sendMail envía un correo. attach son rutas de archivos.
func sendMail(to, cc []string, subject, text, html string, attach []string) (string, error) {
	acc, err := mailAccountFor("smtp")
	if err != nil {
		return "", err
	}
	if len(to) == 0 {
		return "", fmt.Errorf("falta el destinatario")
	}
	from := acc.addr
	if f := secret("SMTP_FROM"); f != "" {
		from = f
	}
	var msg bytes.Buffer
	hdr := func(k, v string) { fmt.Fprintf(&msg, "%s: %s\r\n", k, v) }
	hdr("From", from)
	hdr("To", strings.Join(to, ", "))
	if len(cc) > 0 {
		hdr("Cc", strings.Join(cc, ", "))
	}
	hdr("Subject", mime.QEncoding.Encode("utf-8", subject))
	hdr("Date", time.Now().Format(time.RFC1123Z))
	hdr("Message-ID", fmt.Sprintf("<%s@infinito>", randHex(12)))
	hdr("MIME-Version", "1.0")
	hdr("X-Mailer", "Infinito "+version)
	bound := "inf-" + randHex(10)
	hdr("Content-Type", `multipart/mixed; boundary="`+bound+`"`)
	msg.WriteString("\r\n")
	part := func(ctype string, data []byte, extra ...string) {
		fmt.Fprintf(&msg, "--%s\r\nContent-Type: %s\r\nContent-Transfer-Encoding: base64\r\n", bound, ctype)
		for _, e := range extra {
			msg.WriteString(e + "\r\n")
		}
		msg.WriteString("\r\n")
		enc := base64.StdEncoding.EncodeToString(data)
		for len(enc) > 76 {
			msg.WriteString(enc[:76] + "\r\n")
			enc = enc[76:]
		}
		msg.WriteString(enc + "\r\n")
	}
	if html != "" {
		part("text/html; charset=utf-8", []byte(html))
	} else {
		part("text/plain; charset=utf-8", []byte(text))
	}
	for _, p := range attach {
		b, err := os.ReadFile(p)
		if err != nil {
			return "", err
		}
		ct := mime.TypeByExtension(filepath.Ext(p))
		if ct == "" {
			ct = "application/octet-stream"
		}
		name := mime.QEncoding.Encode("utf-8", filepath.Base(p))
		part(ct+`; name="`+name+`"`, b, `Content-Disposition: attachment; filename="`+name+`"`)
	}
	fmt.Fprintf(&msg, "--%s--\r\n", bound)

	addr := net.JoinHostPort(acc.host, strconv.Itoa(acc.port))
	rcpt := append(append([]string{}, to...), cc...)
	for i := range rcpt {
		if a, err := mail.ParseAddress(rcpt[i]); err == nil {
			rcpt[i] = a.Address
		}
	}
	envFrom := from
	if a, err := mail.ParseAddress(from); err == nil {
		envFrom = a.Address
	}
	if err := smtpSend(addr, acc, envFrom, rcpt, msg.Bytes()); err != nil {
		return "", err
	}
	return fmt.Sprintf("Correo enviado a %s (%s).", strings.Join(append(to, cc...), ", "), humanSize(int64(msg.Len()))), nil
}

func smtpSend(addr string, acc mailAccount, from string, to []string, msg []byte) error {
	var conn net.Conn
	var err error
	d := &net.Dialer{Timeout: 30 * time.Second}
	tcfg := &tls.Config{ServerName: acc.host}
	if acc.port == 465 && acc.host != "127.0.0.1" && acc.host != "localhost" {
		conn, err = tls.DialWithDialer(d, "tcp", addr, tcfg)
	} else {
		conn, err = d.Dial("tcp", addr)
	}
	if err != nil {
		return err
	}
	_ = conn.SetDeadline(time.Now().Add(2 * time.Minute))
	c, err := smtp.NewClient(conn, acc.host)
	if err != nil {
		conn.Close()
		return err
	}
	defer c.Close()
	if ok, _ := c.Extension("STARTTLS"); ok && acc.port != 465 {
		if err := c.StartTLS(tcfg); err != nil {
			return err
		}
	}
	if ok, _ := c.Extension("AUTH"); ok {
		if err := c.Auth(plainAuth{acc.user, acc.pass, acc.host}); err != nil {
			return fmt.Errorf("el servidor no aceptó el usuario o la contraseña: %v", err)
		}
	}
	if err := c.Mail(from); err != nil {
		return err
	}
	for _, r := range to {
		if err := c.Rcpt(r); err != nil {
			return fmt.Errorf("%s: %v", r, err)
		}
	}
	w, err := c.Data()
	if err != nil {
		return err
	}
	if _, err := w.Write(msg); err != nil {
		return err
	}
	if err := w.Close(); err != nil {
		return err
	}
	return c.Quit()
}

// plainAuth es smtp.PlainAuth sin exigir TLS a 127.0.0.1 (Proton Bridge y
// servidores de prueba).
type plainAuth struct{ user, pass, host string }

func (a plainAuth) Start(si *smtp.ServerInfo) (string, []byte, error) {
	if !si.TLS && a.host != "127.0.0.1" && a.host != "localhost" {
		return "", nil, fmt.Errorf("conexión sin cifrar: no envío la contraseña")
	}
	return "PLAIN", []byte("\x00" + a.user + "\x00" + a.pass), nil
}

func (a plainAuth) Next(_ []byte, more bool) ([]byte, error) {
	if more {
		return nil, fmt.Errorf("respuesta inesperada del servidor")
	}
	return nil, nil
}

func splitAddrs(s string) []string {
	var out []string
	for _, p := range strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == ';' }) {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

func (c *Core) sendEmailTool(ws string, a map[string]any) (string, bool) {
	var files []string
	if l, ok := a["attachments"].([]any); ok {
		for _, x := range l {
			p, err := insideDir(ws, fmt.Sprint(x))
			if err != nil {
				return err.Error(), false
			}
			files = append(files, p)
		}
	}
	body := argStr(a, "body")
	html := ""
	if argBool(a, "html") {
		html = body
	}
	out, err := sendMail(splitAddrs(argStr(a, "to")), splitAddrs(argStr(a, "cc")), argStr(a, "subject"), body, html, files)
	if err != nil {
		return "No se pudo enviar: " + err.Error(), false
	}
	return out, true
}

// ---------- Leer (IMAP) ----------

func imapLogin() (*client.Client, error) {
	acc, err := mailAccountFor("imap")
	if err != nil {
		return nil, err
	}
	addr := net.JoinHostPort(acc.host, strconv.Itoa(acc.port))
	var cl *client.Client
	d := &net.Dialer{Timeout: 30 * time.Second}
	if acc.port == 143 || acc.port == 1143 || acc.host == "127.0.0.1" || acc.host == "localhost" {
		cl, err = client.DialWithDialer(d, addr)
		if err == nil {
			if ok, _ := cl.SupportStartTLS(); ok {
				err = cl.StartTLS(&tls.Config{ServerName: acc.host})
			}
		}
	} else {
		cl, err = client.DialWithDialerTLS(d, addr, &tls.Config{ServerName: acc.host})
	}
	if err != nil {
		return nil, err
	}
	cl.Timeout = 90 * time.Second
	if err := cl.Login(acc.user, acc.pass); err != nil {
		cl.Logout()
		return nil, fmt.Errorf("el servidor no aceptó el usuario o la contraseña: %v", err)
	}
	return cl, nil
}

func fmtAddrs(l []*imap.Address) string {
	var out []string
	for _, a := range l {
		s := a.Address()
		if a.PersonalName != "" {
			s = a.PersonalName + " <" + s + ">"
		}
		out = append(out, s)
	}
	return strings.Join(out, ", ")
}

func readEmailTool(ws string, a map[string]any) (string, bool) {
	cl, err := imapLogin()
	if err != nil {
		return err.Error(), false
	}
	defer cl.Logout()
	folder := argStr(a, "folder")
	if folder == "" {
		folder = "INBOX"
	}
	switch act := argStr(a, "action"); act {
	case "folders":
		ch := make(chan *imap.MailboxInfo, 50)
		done := make(chan error, 1)
		go func() { done <- cl.List("", "*", ch) }()
		var names []string
		for m := range ch {
			names = append(names, m.Name)
		}
		if err := <-done; err != nil {
			return err.Error(), false
		}
		return "Carpetas: " + strings.Join(names, ", "), true
	case "read":
		uid := uint32(argInt(a, "uid"))
		if uid == 0 {
			return "Falta uid (lo da action=list).", false
		}
		if _, err := cl.Select(folder, false); err != nil {
			return err.Error(), false
		}
		return readOneMail(cl, uid, ws, argBool(a, "save_attachments"), argBool(a, "mark_read"))
	case "mark_read", "mark_unread", "delete":
		uid := uint32(argInt(a, "uid"))
		if uid == 0 {
			return "Falta uid.", false
		}
		if _, err := cl.Select(folder, false); err != nil {
			return err.Error(), false
		}
		set := new(imap.SeqSet)
		set.AddNum(uid)
		op, flag := imap.FormatFlagsOp(imap.AddFlags, true), imap.SeenFlag
		switch act {
		case "mark_unread":
			op = imap.FormatFlagsOp(imap.RemoveFlags, true)
		case "delete":
			flag = imap.DeletedFlag
		}
		if err := cl.UidStore(set, op, []any{flag}, nil); err != nil {
			return err.Error(), false
		}
		if act == "delete" {
			if err := cl.Expunge(nil); err != nil {
				return err.Error(), false
			}
		}
		return "Hecho (" + act + ") con el correo " + strconv.Itoa(int(uid)) + ".", true
	}
	// list / search
	mbox, err := cl.Select(folder, true)
	if err != nil {
		return err.Error(), false
	}
	if mbox.Messages == 0 {
		return "La carpeta " + folder + " está vacía.", true
	}
	crit := imap.NewSearchCriteria()
	if argBool(a, "unread") {
		crit.WithoutFlags = []string{imap.SeenFlag}
	}
	if s := argStr(a, "from"); s != "" {
		crit.Header.Add("From", s)
	}
	if s := argStr(a, "subject"); s != "" {
		crit.Header.Add("Subject", s)
	}
	if s := argStr(a, "text"); s != "" {
		crit.Text = []string{s}
	}
	if d := argInt(a, "since_days"); d > 0 {
		crit.Since = time.Now().AddDate(0, 0, -d)
	}
	uids, err := cl.UidSearch(crit)
	if err != nil {
		return err.Error(), false
	}
	if len(uids) == 0 {
		return "No hay correos que cumplan eso.", true
	}
	n := argInt(a, "max_results")
	if n <= 0 {
		n = 15
	}
	n = min(n, 100)
	if len(uids) > n {
		uids = uids[len(uids)-n:]
	}
	set := new(imap.SeqSet)
	set.AddNum(uids...)
	ch := make(chan *imap.Message, len(uids))
	done := make(chan error, 1)
	go func() {
		done <- cl.UidFetch(set, []imap.FetchItem{imap.FetchEnvelope, imap.FetchFlags, imap.FetchUid, imap.FetchRFC822Size}, ch)
	}()
	var msgs []*imap.Message
	for m := range ch {
		msgs = append(msgs, m)
	}
	if err := <-done; err != nil {
		return err.Error(), false
	}
	var sb strings.Builder
	fmt.Fprintf(&sb, "%s: %d correos (enseño %d, los más recientes al final). Lee uno con action=read y su uid.\n\n", folder, mbox.Messages, len(msgs))
	for _, m := range msgs {
		e := m.Envelope
		if e == nil {
			continue
		}
		seen := "nuevo"
		for _, f := range m.Flags {
			if f == imap.SeenFlag {
				seen = "leído"
			}
		}
		fmt.Fprintf(&sb, "uid %d · %s · %s · %s\n   %s\n", m.Uid, e.Date.Local().Format("02/01 15:04"), seen, fmtAddrs(e.From), e.Subject)
	}
	return sb.String(), true
}

func readOneMail(cl *client.Client, uid uint32, ws string, save, markRead bool) (string, bool) {
	set := new(imap.SeqSet)
	set.AddNum(uid)
	section := &imap.BodySectionName{Peek: !markRead}
	ch := make(chan *imap.Message, 1)
	done := make(chan error, 1)
	go func() { done <- cl.UidFetch(set, []imap.FetchItem{section.FetchItem(), imap.FetchEnvelope}, ch) }()
	m := <-ch
	for range ch {
	}
	if err := <-done; err != nil {
		return err.Error(), false
	}
	if m == nil {
		return "No hay ningún correo con uid " + strconv.Itoa(int(uid)) + ".", false
	}
	r := m.GetBody(section)
	if r == nil {
		return "El servidor no devolvió el correo.", false
	}
	mr, err := mail.CreateReader(r)
	if err != nil {
		return err.Error(), false
	}
	var sb strings.Builder
	h := mr.Header
	from, _ := h.AddressList("From")
	to, _ := h.AddressList("To")
	subj, _ := h.Subject()
	date, _ := h.Date()
	addrs := func(l []*mail.Address) string {
		var o []string
		for _, a := range l {
			o = append(o, a.String())
		}
		return strings.Join(o, ", ")
	}
	fmt.Fprintf(&sb, "De: %s\nPara: %s\nFecha: %s\nAsunto: %s\n\n", addrs(from), addrs(to), date.Local().Format("02/01/2006 15:04"), subj)
	var plain, htm string
	var atts []string
	for {
		p, err := mr.NextPart()
		if err == io.EOF {
			break
		}
		if err != nil {
			break
		}
		switch ph := p.Header.(type) {
		case *mail.InlineHeader:
			ct, _, _ := ph.ContentType()
			b, _ := io.ReadAll(io.LimitReader(p.Body, 2<<20))
			if strings.HasPrefix(ct, "text/html") && htm == "" {
				htm = string(b)
			} else if strings.HasPrefix(ct, "text/") && plain == "" {
				plain = string(b)
			}
		case *mail.AttachmentHeader:
			name, _ := ph.Filename()
			if name == "" {
				name = "adjunto-" + randHex(3)
			}
			if save {
				dst := filepath.Join(ws, "correo", strconv.Itoa(int(uid)), filepath.Base(name))
				_ = os.MkdirAll(filepath.Dir(dst), 0o755)
				if f, err := os.Create(dst); err == nil {
					n, _ := io.Copy(f, io.LimitReader(p.Body, downloadMaxSize))
					f.Close()
					rel, _ := filepath.Rel(ws, dst)
					atts = append(atts, fmt.Sprintf("%s (%s, guardado en %s)", name, humanSize(n), filepath.ToSlash(rel)))
					continue
				}
			}
			atts = append(atts, name)
		}
	}
	body := plain
	if strings.TrimSpace(body) == "" && htm != "" {
		body = htmlToText(htm)
	}
	sb.WriteString(short(strings.TrimSpace(body), 12000))
	if len(atts) > 0 {
		sb.WriteString("\n\nAdjuntos: " + strings.Join(atts, "; "))
		if !save {
			sb.WriteString(" (usa save_attachments=true para guardarlos en el proyecto)")
		}
	}
	return sb.String(), true
}
