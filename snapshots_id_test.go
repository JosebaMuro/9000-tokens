package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// Dos instantáneas en el mismo microsegundo (reloj de Windows) no se pisan y
// la segunda queda como la más reciente.
func TestSnapshotIDSameInstant(t *testing.T) {
	ws := t.TempDir()
	if err := os.MkdirAll(snapDir(ws), 0o755); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 15, 9, 0, 0, 123456000, time.UTC)
	var ids []string
	for i := 0; i < 3; i++ {
		id := snapshotID(ws, now)
		if err := os.WriteFile(filepath.Join(snapDir(ws), id+".json"), []byte(`{"id":"`+id+`"}`), 0o644); err != nil {
			t.Fatal(err)
		}
		ids = append(ids, id)
	}
	if ids[0] == ids[1] || ids[1] == ids[2] {
		t.Fatalf("identificadores repetidos: %v", ids)
	}
	l := ListSnapshots(ws)
	if len(l) != 3 || l[0].ID != ids[2] || l[2].ID != ids[0] {
		t.Fatalf("orden: %+v (creadas %v)", l, ids)
	}
}
