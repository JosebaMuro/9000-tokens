package main

import (
	"archive/zip"
	"bytes"
	"context"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"
)

func testFace(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			c := color.RGBA{230, 240, 255, 255}
			dx, dy := float64(x-w/2), float64(y-h/3)
			if dx*dx+dy*dy < float64(w*w)/12 {
				c = color.RGBA{250, 200, 150, 255}
			}
			img.SetRGBA(x, y, c)
		}
	}
	var b bytes.Buffer
	_ = png.Encode(&b, img)
	return b.Bytes()
}

func avatarEnv(t *testing.T) {
	t.Setenv("INFINITO_HOME", t.TempDir())
	t.Setenv("INFINITO_FILES", t.TempDir())
}

func TestStatesFromName(t *testing.T) {
	cases := map[string][]string{
		"idle.mp4":                       {"idle"},
		"states/idle-and-connecting.mp4": {"connecting", "idle"},
		"working-and-waiting.mp4":        {"waiting_for_subagents", "working"},
		"making-something.mp4":           {"making_something"},
		"milestone.mp4":                  {"milestone_level_up"},
		"milestone-level-up.mp4":         {"milestone_level_up"},
		"milestone_level_up.mp4":         {"milestone_level_up"},
		"waking.mp4":                     {"waking"},
		"waiting_for_subagents_dark.mp4": {"waiting_for_subagents"},
		"avatar.webp":                    nil,
	}
	for name, want := range cases {
		got, _ := statesFromName(name)
		sort.Strings(got)
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%s: %v, quería %v", name, got, want)
		}
	}
	if _, dark := statesFromName("idle_dark.mp4"); !dark {
		t.Error("idle_dark no se reconoce como oscuro")
	}
}

func zipOf(t *testing.T, files map[string][]byte) []byte {
	var b bytes.Buffer
	zw := zip.NewWriter(&b)
	for n, d := range files {
		w, _ := zw.Create(n)
		_, _ = w.Write(d)
	}
	_ = zw.Close()
	return b.Bytes()
}

func TestImportCommunityPacks(t *testing.T) {
	avatarEnv(t)
	img := testFace(t, 64, 64)
	clip := []byte("\x00\x00\x00\x18ftypmp42fake")
	// Como Kaliwinki/muse-avatars: varias carpetas de temas.
	z := zipOf(t, map[string][]byte{
		"muse-avatars/mario/mario-1/avatar.webp":                     img,
		"muse-avatars/mario/mario-1/animations/idle.mp4":             clip,
		"muse-avatars/mario/mario-1/animations/working.mp4":          clip,
		"muse-avatars/mario/mario-1/animations/making-something.mp4": clip,
		"muse-avatars/mario/mario-1/animations/milestone.mp4":        clip,
		"muse-avatars/kirby/kirby-1/avatar.webp":                     img,
		"muse-avatars/README.md":                                     []byte("hola"),
	})
	l, err := ImportAvatarFiles(map[string][]byte{"muse-avatars.zip": z}, "", "")
	if err != nil {
		t.Fatal(err)
	}
	if len(l) != 2 {
		t.Fatalf("quería 2 avatares, hay %d", len(l))
	}
	var mario *Avatar
	for _, a := range l {
		if a.Name == "mario-1" {
			mario = a
		}
	}
	if mario == nil || mario.Still != "avatar.webp" || mario.States["milestone_level_up"] != "animations/milestone-level-up.mp4" {
		t.Fatalf("mario mal importado: %+v", mario)
	}
	if mario.Clip("connecting", false) != "animations/idle.mp4" || mario.Clip("waiting_for_subagents", true) != "animations/working.mp4" {
		t.Fatal("respaldos de estado mal")
	}
	// Como Stevenzhou-09/muse-avatar-pack: estados combinados.
	l, err = ImportAvatarFiles(map[string][]byte{
		"avatar-main.png":                img,
		"states/idle-and-connecting.mp4": clip,
		"states/working-and-waiting.mp4": clip,
		"states/milestone-level-up.mp4":  clip,
	}, "Muse chica", "")
	if err != nil || len(l) != 1 {
		t.Fatal(err, len(l))
	}
	a := l[0]
	if a.States["connecting"] == "" || a.States["waiting_for_subagents"] == "" || a.Still == "" {
		t.Fatalf("estados combinados mal: %+v", a)
	}
}

func TestCreateExportImport(t *testing.T) {
	avatarEnv(t)
	c := &Core{cfg: defaultConfig()}
	c.cfg.path = filepath.Join(os.Getenv("INFINITO_HOME"), "config.json")
	formats := []string{"gif"}
	if ffmpegPath() != "" {
		formats = append(formats, "mp4")
	}
	for _, f := range formats {
		a, notes, err := c.CreateAvatarFromImage(context.Background(), testFace(t, 200, 300), AvatarCreateOpts{Name: "Prueba " + f, Format: f})
		if err != nil {
			t.Fatal(f, err)
		}
		if len(notes) != 0 {
			t.Fatal(notes)
		}
		for _, st := range clipStates {
			p, _ := AvatarFile(a.ID, a.States[st])
			if st, err := os.Stat(p); err != nil || st.Size() < 1000 {
				t.Fatalf("%s: clip %s vacío: %v", f, p, err)
			}
		}
		if mp, err := AvatarFile(a.ID, a.Model); a.Model != model3DFile || err != nil {
			t.Fatalf("%s: sin modelo 3D: %q", f, a.Model)
		} else if st, err := os.Stat(mp); err != nil || st.Size() < 10000 {
			t.Fatalf("%s: modelo 3D vacío: %v", f, err)
		}
		n, err := ExportAvatar(a.ID)
		if err != nil {
			t.Fatal(err)
		}
		p, _ := FilePath(n)
		l, err := ImportAvatarPath(p, "")
		if err != nil || len(l) != 1 {
			t.Fatal(err)
		}
		if l[0].Name != a.Name || len(l[0].States) != len(a.States) || l[0].Still == "" || l[0].Model != model3DFile || l[0].Original == "" {
			t.Fatalf("reimportado distinto: %+v vs %+v", l[0], a)
		}
		if err := c.UseAvatar(l[0].ID, "bot"); err != nil {
			t.Fatal(err)
		}
	}
	if len(ListAvatars()) != 2*len(formats) {
		t.Fatal("lista de avatares", len(ListAvatars()))
	}
}

func TestAvatarFileStaysInside(t *testing.T) {
	for _, bad := range []string{"../config.json", "/../../x", ".hidden"} {
		p, err := AvatarFile("ok", bad)
		if err == nil && !filepathHasPrefix(p, filepath.Join(avatarsDir(), "ok")) {
			t.Fatalf("%s se sale: %s", bad, p)
		}
	}
	if _, err := AvatarFile("../x", "a.png"); err == nil {
		t.Fatal("id con ..")
	}
}

func filepathHasPrefix(p, dir string) bool {
	r, err := filepath.Rel(dir, p)
	return err == nil && r != ".." && !filepath.IsAbs(r) && (len(r) < 3 || r[:3] != "../")
}

func TestAvatarEditor(t *testing.T) {
	avatarEnv(t)
	c := &Core{cfg: defaultConfig()}
	c.cfg.path = filepath.Join(os.Getenv("INFINITO_HOME"), "config.json")
	a, _, err := c.CreateAvatarFromImage(context.Background(), testFace(t, 80, 80), AvatarCreateOpts{Name: "Editor", Format: "gif"})
	if err != nil {
		t.Fatal(err)
	}
	gifClip, _ := os.ReadFile(func() string { p, _ := AvatarFile(a.ID, a.States["idle"]); return p }())
	if err := SetAvatarClip(a.ID, "working", false, "mio.gif", gifClip); err != nil {
		t.Fatal(err)
	}
	if err := SetAvatarClip(a.ID, "idle", true, "noche.mp4", []byte("fake")); err != nil {
		t.Fatal(err)
	}
	b, _ := LoadAvatar(a.ID)
	if b.States["working"] != "animations/working.gif" || b.Dark["idle"] != "animations/idle-dark.mp4" || b.Clip("idle", true) != "animations/idle-dark.mp4" {
		t.Fatalf("clips: %+v %+v", b.States, b.Dark)
	}
	if err := RemoveAvatarClip(a.ID, "making_something", false); err != nil {
		t.Fatal(err)
	}
	b, _ = LoadAvatar(a.ID)
	if b.States["making_something"] != "" || b.Clip("making_something", false) != "animations/working.gif" {
		t.Fatal("quitar clip")
	}
	if p, _ := AvatarFile(a.ID, "animations/making-something.gif"); fileExists(p) {
		t.Fatal("el clip quitado sigue en disco")
	}
	if err := SetAvatarStill(a.ID, "nueva.png", testFace(t, 50, 70)); err != nil {
		t.Fatal(err)
	}
	if _, err := c.ReanimateAvatar(context.Background(), a.ID, []string{"making_something"}, AvatarCreateOpts{Format: "gif"}); err != nil {
		t.Fatal(err)
	}
	b, _ = LoadAvatar(a.ID)
	if b.States["making_something"] != "animations/making-something.gif" {
		t.Fatal("rehacer", b.States)
	}
	if _, err := c.ReanimateAvatar(context.Background(), a.ID, []string{"bailar"}, AvatarCreateOpts{}); err == nil {
		t.Fatal("estado desconocido aceptado")
	}
}

func fileExists(p string) bool { _, err := os.Stat(p); return err == nil }

func TestCustomStates(t *testing.T) {
	avatarEnv(t)
	c := &Core{cfg: defaultConfig()}
	c.cfg.path = filepath.Join(os.Getenv("INFINITO_HOME"), "config.json")
	a, _, err := c.CreateAvatarFromImage(context.Background(), testFace(t, 60, 60), AvatarCreateOpts{Name: "Ánimos", Format: "gif"})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	cs, _, err := c.GenerateCustomState(ctx, a.ID, CustomStateSpec{Name: "Muy alegre", Kind: "animo", Description: "sonríe feliz", Triggers: []string{"genial", " Enhorabuena "}}, AvatarCreateOpts{Format: "gif"})
	if err != nil {
		t.Fatal(err)
	}
	if cs.ID != "muy-alegre" || cs.Motion != "alegria" || cs.Clip != "animations/x-muy-alegre.gif" {
		t.Fatalf("estado: %+v", cs)
	}
	if !contains(cs.Triggers, "enhorabuena") || !contains(cs.Triggers, "muy alegre") {
		t.Fatalf("palabras clave: %v", cs.Triggers)
	}
	sc, _, err := c.GenerateCustomState(ctx, a.ID, CustomStateSpec{Name: "En la playa", Kind: "escena", Description: "mirando el mar al atardecer"}, AvatarCreateOpts{Format: "gif"})
	if err != nil || sc.Motion != "escena" {
		t.Fatalf("escena: %+v %v", sc, err)
	}
	si, _, err := c.GenerateCustomState(ctx, a.ID, CustomStateSpec{Name: "Cumpleaños", Kind: "situacion", Action: "baila y sopla las velas de una tarta"}, AvatarCreateOpts{Format: "gif"})
	if err != nil || si.Action != "baila y sopla las velas de una tarta" || si.Motion != "fiesta" {
		t.Fatalf("situación con acción: %+v %v", si, err)
	}
	if p := customPrompt(*si); !strings.Contains(p, "sopla las velas") {
		t.Fatalf("la acción no va en el prompt: %s", p)
	}
	if err := RemoveCustomState(a.ID, si.ID); err != nil {
		t.Fatal(err)
	}
	if _, _, err := c.GenerateCustomState(ctx, a.ID, CustomStateSpec{Name: "Muy alegre", Motion: "bailar"}, AvatarCreateOpts{Format: "gif"}); err == nil {
		t.Fatal("movimiento desconocido aceptado")
	}
	// Rehacer con otro movimiento, mismo archivo.
	if cs, _, err = c.GenerateCustomState(ctx, a.ID, CustomStateSpec{ID: "muy-alegre", Motion: "fiesta"}, AvatarCreateOpts{Format: "gif"}); err != nil || cs.Motion != "fiesta" || cs.Name != "Muy alegre" {
		t.Fatalf("rehacer: %+v %v", cs, err)
	}
	b, _ := LoadAvatar(a.ID)
	if len(b.Custom) != 2 || b.Clip("x-muy-alegre", false) != "animations/x-muy-alegre.gif" {
		t.Fatalf("guardado: %+v", b.Custom)
	}
	// Exportar e importar conserva los estados propios.
	zp, err := ExportAvatar(a.ID)
	if err != nil {
		t.Fatal(err)
	}
	zf, _ := FilePath(zp)
	imp, err := ImportAvatarPath(zf, "")
	if err != nil || len(imp) != 1 {
		t.Fatalf("importar: %v %v", imp, err)
	}
	if len(imp[0].Custom) != 2 || imp[0].Clip("x-en-la-playa", false) == "" {
		t.Fatalf("importado sin estados propios: %+v", imp[0].Custom)
	}
	if p, _ := AvatarFile(imp[0].ID, imp[0].Clip("x-en-la-playa", false)); !fileExists(p) {
		t.Fatal("falta el clip importado")
	}
	if err := RemoveCustomState(a.ID, "en-la-playa"); err != nil {
		t.Fatal(err)
	}
	b, _ = LoadAvatar(a.ID)
	if len(b.Custom) != 1 {
		t.Fatal("no se borró")
	}
	if p, _ := AvatarFile(a.ID, "animations/x-en-la-playa.gif"); fileExists(p) {
		t.Fatal("el clip borrado sigue en disco")
	}
}
