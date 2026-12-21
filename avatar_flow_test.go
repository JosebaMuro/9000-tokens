package main

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"image"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestMain(m *testing.M) {
	// En las pruebas las piezas se generan a mano (runPieces), no en segundo
	// plano: así nada escribe en las carpetas temporales cuando ya se borran.
	piecesInBackground = false
	os.Exit(m.Run())
}

func flowCore(t *testing.T) *Core {
	avatarEnv(t)
	c := &Core{cfg: defaultConfig()}
	c.cfg.path = filepath.Join(os.Getenv("INFINITO_HOME"), "config.json")
	return c
}

func readPNG(t *testing.T, p string) image.Image {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	im, err := png.Decode(bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	return im
}

// Candidatas sin IA → elegir una → piezas en segundo plano → todo listo.
func TestCandidatesChooseAndPieces(t *testing.T) {
	c := flowCore(t)
	set, err := c.AvatarCandidates(context.Background(), testFace(t, 240, 320), "", nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(set.Files) != nCandidates || len(set.Labels) != nCandidates {
		t.Fatalf("quería %d candidatas: %+v", nCandidates, set)
	}
	if len(ListAvatars()) != 0 {
		t.Fatal("nada debe quedar activo antes de elegir")
	}
	for i := 1; i <= nCandidates; i++ {
		p, err := CandidateFile(set.ID, i)
		if err != nil {
			t.Fatal(err)
		}
		im := readPNG(t, p)
		if b := im.Bounds(); b.Dx() != 720 || b.Dy() != 720 {
			t.Fatalf("candidata %d de %v", i, b)
		}
		// Ninguna puede salir lisa (un recorte fuera de la imagen).
		r0, g0, b0, _ := im.At(5, 5).RGBA()
		same := true
		for y := 0; y < 720 && same; y += 37 {
			for x := 0; x < 720; x += 37 {
				if r, g, b, _ := im.At(x, y).RGBA(); r != r0 || g != g0 || b != b0 {
					same = false
					break
				}
			}
		}
		if same {
			t.Errorf("candidata %d (%s) es un color liso", i, set.Labels[i-1])
		}
	}
	if _, err := CandidateFile(set.ID, 5); err == nil {
		t.Fatal("la opción 5 no existe")
	}
	a, err := c.ChooseCandidate(set.ID, 2, AvatarCreateOpts{Name: "Elegida", Format: "gif"})
	if err != nil {
		t.Fatal(err)
	}
	if a.Still == "" || a.piece("still").Status != pieceReady {
		t.Fatalf("la imagen principal tiene que estar ya: %+v", a.piece("still"))
	}
	if a.Clip("idle", false) != "" {
		t.Fatal("los clips se hacen después")
	}
	if _, err := loadCandidates(set.ID); err == nil {
		t.Fatal("las candidatas se borran al elegir")
	}
	if done, total := a.PiecesDone(); done != 13 || total < 20 { // la imagen y las 12 bajo demanda
		t.Fatalf("piezas %d/%d", done, total)
	}
	if err := c.runPieces(context.Background(), a.ID, AvatarCreateOpts{Format: "gif"}, nil); err != nil {
		t.Fatal(err)
	}
	a, _ = LoadAvatar(a.ID)
	// Los clips para editar vídeo (croma, rgba) no se hacen solos.
	for _, p := range a.Pieces {
		k, _, _ := strings.Cut(p.ID, ":")
		if (k == "keyed" || k == "rgba") != (p.Status == pieceSkipped && p.Error == onDemand) {
			t.Errorf("%s: %s %s", p.ID, p.Status, p.Error)
		}
	}
	if a.Clip("idle", false) == "" || a.Dark["idle"] == "" || a.Model == "" {
		t.Fatal("lo que usa la app tiene que estar listo")
	}
	if err := c.CompleteForEditing(a.ID); err != nil {
		t.Fatal(err)
	}
	if err := c.runPieces(context.Background(), a.ID, AvatarCreateOpts{Format: "gif"}, nil); err != nil {
		t.Fatal(err)
	}
	a, _ = LoadAvatar(a.ID)
	for _, p := range a.Pieces {
		if p.Status == pieceSkipped && strings.HasPrefix(p.ID, "rgba:") && ffmpegPath() == "" {
			continue
		}
		if p.Status != pieceReady {
			t.Errorf("%s: %s %s", p.ID, p.Status, p.Error)
			continue
		}
		fp, _ := AvatarFile(a.ID, p.File)
		if fileSize(fp) == 0 {
			t.Errorf("%s: falta %s", p.ID, p.File)
		}
	}
	for _, st := range clipStates {
		if a.States[st] == "" || a.Dark[st] == "" || a.Keyed[st] == "" {
			t.Errorf("faltan clips de %s: %q %q %q", st, a.States[st], a.Dark[st], a.Keyed[st])
		}
	}
	// Variantes de la imagen: esquinas transparentes, oscuras y verdes.
	corner := func(v string) (r, g, b, al uint32) {
		fp, _ := AvatarFile(a.ID, a.Images[v])
		return readPNG(t, fp).At(4, 4).RGBA()
	}
	if _, _, _, al := corner("alpha"); al > 0x2000 {
		t.Errorf("alpha: la esquina debería ser transparente (%x)", al)
	}
	if r, g, b, _ := corner("dark"); r>>8 > 40 || g>>8 > 40 || b>>8 > 40 {
		t.Errorf("dark: esquina %d,%d,%d", r>>8, g>>8, b>>8)
	}
	if r, g, b, _ := corner("keyed"); g>>8 < 150 || r>>8 > 40 || b>>8 > 90 {
		t.Errorf("keyed: esquina %d,%d,%d", r>>8, g>>8, b>>8)
	}
	// Y la cara (el personaje) sigue en el centro, opaca.
	fp, _ := AvatarFile(a.ID, a.Images["alpha"])
	if _, _, _, al := readPNG(t, fp).At(360, 250).RGBA(); al < 0xe000 {
		t.Errorf("alpha: el personaje debería ser opaco (%x)", al)
	}
	if ffmpegPath() != "" {
		if a.RGBA["idle"] == "" {
			t.Error("falta el clip con transparencia")
		}
	}
}

func TestRetryPieceAndAutoRetries(t *testing.T) {
	c := flowCore(t)
	a, err := c.newAvatarBase(mustDecode(t, testFace(t, 120, 160)), AvatarCreateOpts{Name: "Reintento", Format: "gif"})
	if err != nil {
		t.Fatal(err)
	}
	// Sin imagen fija, las piezas que salen de ella fallan: tres intentos solos.
	p, _ := AvatarFile(a.ID, a.Still)
	good, _ := os.ReadFile(p)
	_ = os.WriteFile(p, []byte("no es una imagen"), 0o644)
	only := func(id string) bool { return id == "image:alpha" }
	if err := c.runPieces(context.Background(), a.ID, AvatarCreateOpts{Format: "gif"}, only); err != nil {
		t.Fatal(err)
	}
	a, _ = LoadAvatar(a.ID)
	if pc := a.piece("image:alpha"); pc.Status != pieceFailed || pc.Tries != pieceAutoTries || pc.Error == "" {
		t.Fatalf("quería fallida tras %d intentos: %+v", pieceAutoTries, pc)
	}
	// A mano, solo esa pieza, con la imagen arreglada.
	_ = os.WriteFile(p, good, 0o644)
	if err := c.RetryPiece(a.ID, "image:alpha"); err != nil {
		t.Fatal(err)
	}
	a, _ = LoadAvatar(a.ID)
	if pc := a.piece("image:alpha"); pc.Status != pieceWaiting || pc.Tries != 0 {
		t.Fatalf("quería pendiente: %+v", pc)
	}
	if err := c.runPieces(context.Background(), a.ID, AvatarCreateOpts{Format: "gif"}, only); err != nil {
		t.Fatal(err)
	}
	a, _ = LoadAvatar(a.ID)
	if pc := a.piece("image:alpha"); pc.Status != pieceReady {
		t.Fatalf("quería lista: %+v", pc)
	}
	if err := c.RetryPiece(a.ID, "nada:raro"); err == nil {
		t.Fatal("una pieza que no existe es un error")
	}
}

func mustDecode(t *testing.T, b []byte) image.Image {
	im, err := decodeImage(b)
	if err != nil {
		t.Fatal(err)
	}
	return im
}

// Un avatar a medias se exporta marcado como incompleto, con manifiesto y
// sumas que se comprueban.
func TestExportPartialManifest(t *testing.T) {
	c := flowCore(t)
	a, err := c.newAvatarBase(mustDecode(t, testFace(t, 120, 160)), AvatarCreateOpts{Name: "A medias", Format: "gif"})
	if err != nil {
		t.Fatal(err)
	}
	only := func(id string) bool { return id == "clip:idle" || id == "image:dark" }
	if err := c.runPieces(context.Background(), a.ID, AvatarCreateOpts{Format: "gif"}, only); err != nil {
		t.Fatal(err)
	}
	name, err := ExportAvatar(a.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(name, "incompleto") {
		t.Fatalf("el nombre debería decir incompleto: %s", name)
	}
	b, err := os.ReadFile(filepath.Join(filesDir(), name))
	if err != nil {
		t.Fatal(err)
	}
	if err := verifyPackZip(b); err != nil {
		t.Fatal(err)
	}
	zr, _ := zip.NewReader(bytes.NewReader(b), int64(len(b)))
	files := map[string]*zip.File{}
	for _, f := range zr.File {
		files[f.Name] = f
	}
	for _, n := range []string{"avatar.png", "avatar.json", "manifest.json", "README.txt", "SHA256SUMS", "variants/avatar-dark.png", "animations/idle.gif"} {
		if files[n] == nil {
			t.Errorf("falta %s en el ZIP", n)
		}
	}
	rc, _ := files["manifest.json"].Open()
	var man packManifest
	_ = json.NewDecoder(rc).Decode(&man)
	rc.Close()
	if man.Complete || len(man.Missing) == 0 {
		t.Fatalf("debería estar incompleto: %+v", man)
	}
	for _, p := range man.Pieces {
		if p.Status == pieceReady {
			f := files[p.File]
			if f == nil {
				t.Fatalf("%s lista pero no está en el ZIP", p.ID)
			}
			rc, _ := f.Open()
			h := sha256.New()
			_, _ = io.Copy(h, rc)
			rc.Close()
			if hex.EncodeToString(h.Sum(nil)) != p.SHA256 {
				t.Errorf("%s: SHA-256 del manifiesto distinto", p.ID)
			}
		}
	}
	rr, _ := files["README.txt"].Open()
	readme, _ := io.ReadAll(rr)
	rr.Close()
	if !strings.Contains(string(readme), "INCOMPLETO") {
		t.Error("el README debería avisar de que está incompleto")
	}
	// Un ZIP manipulado no pasa la comprobación.
	bad := append([]byte(nil), b...)
	i := bytes.Index(bad, []byte("IDAT"))
	bad[i+40] ^= 0xff // un byte de la imagen principal (guardada sin comprimir)
	if err := verifyPackZip(bad); err == nil {
		t.Error("un archivo cambiado tiene que fallar")
	}
	// Al volver a importarlo, lo que falta queda pendiente y lo que hay, listo.
	l, err := ImportAvatarFiles(map[string][]byte{name: b}, "", "")
	if err != nil {
		t.Fatal(err)
	}
	im := l[0]
	if pc := im.piece("clip:idle"); pc == nil || pc.Status != pieceReady {
		t.Fatalf("clip:idle importado: %+v", pc)
	}
	if pc := im.piece("clip:working"); pc == nil || pc.Status != pieceWaiting {
		t.Fatalf("clip:working importado: %+v", pc)
	}
	if im.Images["dark"] == "" {
		t.Fatal("la variante oscura se pierde al importar")
	}
}

// Las candidatas con IA pasan la petición tal cual al motor elegido; aquí la
// IA local es un servidor propio compatible con OpenAI.
func TestCandidatesWithLocalAIServer(t *testing.T) {
	c := flowCore(t)
	var mu sync.Mutex
	var prompts []string
	var edits, gens int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var prompt string
		switch r.URL.Path {
		case "/v1/images/edits":
			if err := r.ParseMultipartForm(8 << 20); err != nil {
				http.Error(w, err.Error(), 400)
				return
			}
			if _, _, err := r.FormFile("image"); err != nil {
				http.Error(w, "sin imagen", 400)
				return
			}
			prompt = r.FormValue("prompt")
			mu.Lock()
			edits++
			mu.Unlock()
		case "/v1/images/generations":
			var in map[string]any
			_ = json.NewDecoder(r.Body).Decode(&in)
			prompt, _ = in["prompt"].(string)
			mu.Lock()
			gens++
			mu.Unlock()
		default:
			http.NotFound(w, r)
			return
		}
		mu.Lock()
		prompts = append(prompts, prompt)
		mu.Unlock()
		var b bytes.Buffer
		_ = png.Encode(&b, squareBase(mustDecode(t, testFace(t, 64, 64)), 512))
		_ = json.NewEncoder(w).Encode(map[string]any{"data": []map[string]string{{"b64_json": b64bytes(b.Bytes())}}})
	}))
	defer srv.Close()
	local, url := "local", srv.URL
	if err := c.SetIALocal(IALocalSettings{Imagen: &local, URL: &url}); err != nil {
		t.Fatal(err)
	}
	const pedido = "Cambia tu avatar a una geisha con kimono rojo, estilo acuarela"
	set, err := c.AvatarCandidates(context.Background(), testFace(t, 100, 100), pedido, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(set.Files) != nCandidates || set.Via != "IA local" || edits != nCandidates {
		t.Fatalf("candidatas %d vía %q, edits %d", len(set.Files), set.Via, edits)
	}
	for _, p := range prompts {
		if p != pedido {
			t.Fatalf("la petición se reescribió: %q", p)
		}
	}
	// Sin referencia se crea desde el texto.
	if _, err := c.AvatarCandidates(context.Background(), nil, pedido, nil); err != nil {
		t.Fatal(err)
	}
	if gens != nCandidates {
		t.Fatalf("generations %d", gens)
	}
	// Y si la IA falla con referencia, salen encuadres locales.
	srv.Close()
	set, err = c.AvatarCandidates(context.Background(), testFace(t, 100, 100), pedido, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(set.Via, "en tu equipo") || len(set.Notes) == 0 || len(set.Files) != nCandidates {
		t.Fatalf("respaldo local: %+v", set)
	}
}

// Descarga de un modelo: sigue donde lo dejó y comprueba la suma.
func TestDownloadLocalModelResumeAndSHA(t *testing.T) {
	avatarEnv(t)
	data := bytes.Repeat([]byte("infinito-ia-local "), 50000)
	sum := sha256.Sum256(data)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.ServeContent(w, r, "m.gguf", fileTimeZero, bytes.NewReader(data))
	}))
	defer srv.Close()
	m := &localModel{ID: "prueba", Kind: "chat", File: "prueba.gguf", Size: int64(len(data)), SHA256: hex.EncodeToString(sum[:]), URL: srv.URL}
	// Medio archivo ya descargado.
	_ = os.MkdirAll(iaLocalModelDir(), 0o755)
	_ = os.WriteFile(m.path()+".part", data[:len(data)/2], 0o644)
	var last int64
	if err := fetchModel(context.Background(), m, func(n int64) { last = n }); err != nil {
		t.Fatal(err)
	}
	if !m.installed() || last != m.Size {
		t.Fatalf("instalado %v, progreso %d de %d", m.installed(), last, m.Size)
	}
	// Una suma que no cuadra no deja el modelo.
	m2 := *m
	m2.File, m2.SHA256 = "mala.gguf", strings.Repeat("0", 64)
	if err := fetchModel(context.Background(), &m2, func(int64) {}); err == nil || m2.installed() {
		t.Fatal("una descarga dañada no se puede dar por buena")
	}
	if isFile(m2.path() + ".part") {
		t.Fatal("el .part dañado se borra")
	}
}

func TestIALocalSettings(t *testing.T) {
	c := flowCore(t)
	if c.iaMotor("chat") != "freellmapi" || c.iaMotor("imagen") != "freellmapi" {
		t.Fatal("por defecto, FreeLLMAPI")
	}
	l, small, bad := "local", "qwen2.5-0.5b", "sd-turbo"
	if err := c.SetIALocal(IALocalSettings{Chat: &l, ChatModel: &small}); err != nil {
		t.Fatal(err)
	}
	if c.iaMotor("chat") != "local" || c.localModelID("chat") != small {
		t.Fatal("no se guardó")
	}
	if err := c.SetIALocal(IALocalSettings{ChatModel: &bad}); err == nil {
		t.Fatal("un modelo de imagen no vale para el chat")
	}
	u := "ftp://x"
	if err := c.SetIALocal(IALocalSettings{URL: &u}); err == nil {
		t.Fatal("la dirección tiene que ser http(s)")
	}
	// Sin modelo descargado, el chat local explica qué hacer.
	if _, err := c.backend(context.Background(), "chat", nil); err == nil || !strings.Contains(err.Error(), "descárgalo") {
		t.Fatalf("quería aviso de descarga: %v", err)
	}
	info := c.IALocalInfo()
	if len(info.Models) != len(localModels)-1 || !strings.Contains(info.String(), "IA local") {
		t.Fatalf("info: %+v", info)
	}
}

var fileTimeZero = time.Time{}

func b64bytes(b []byte) string { return base64.StdEncoding.EncodeToString(b) }
