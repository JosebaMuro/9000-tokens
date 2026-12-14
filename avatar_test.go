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
		n, err := ExportAvatar(a.ID)
		if err != nil {
			t.Fatal(err)
		}
		p, _ := FilePath(n)
		l, err := ImportAvatarPath(p, "")
		if err != nil || len(l) != 1 {
			t.Fatal(err)
		}
		if l[0].Name != a.Name || len(l[0].States) != len(a.States) || l[0].Still == "" {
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
