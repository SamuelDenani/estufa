package photos

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/SamuelDenani/estufa/server/core/internal/testutil"
)

var (
	t0   = time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)
	jpeg = []byte{0xFF, 0xD8, 0xFF, 0xE0, 0, 0x10, 'J', 'F', 'I', 'F', 0xFF, 0xD9}
)

func newStore(t *testing.T) *Store {
	return &Store{DB: testutil.Store(t).DB(), Dir: t.TempDir(), Tokens: map[string]string{"cam-1": "good"}}
}

func TestUploadWritesFileAndRow(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	p, err := s.Save(ctx, "cam-1", "good", t0.Add(-time.Minute), t0, jpeg)
	if err != nil {
		t.Fatal(err)
	}
	if p.Path != filepath.Join("cam-1", "2026", "12", "19", "cam-1-20261219T115900Z.jpg") {
		t.Errorf("path = %s", p.Path)
	}
	data, err := os.ReadFile(filepath.Join(s.Dir, p.Path))
	if err != nil || len(data) != len(jpeg) {
		t.Fatalf("file: %v", err)
	}
	list, _ := s.List(ctx, "cam-1", 0, 10)
	if len(list) != 1 || !list[0].TS.Equal(t0.Add(-time.Minute)) {
		t.Fatalf("rows = %+v", list)
	}
}

func TestWrongTokenIsRefused(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	for _, c := range []struct{ node, token string }{{"cam-1", "bad"}, {"cam-1", ""}, {"cam-2", "good"}, {"../x", "good"}} {
		if _, err := s.Save(ctx, c.node, c.token, time.Time{}, t0, jpeg); err != ErrUnauthorized {
			t.Errorf("%+v: %v", c, err)
		}
	}
	entries, _ := os.ReadDir(s.Dir)
	if len(entries) != 0 {
		t.Errorf("files written: %v", entries)
	}
}

func TestNotJPEGIsRefused(t *testing.T) {
	s := newStore(t)
	if _, err := s.Save(context.Background(), "cam-1", "good", time.Time{}, t0, []byte("hello")); err != ErrNotJPEG {
		t.Fatalf("got %v", err)
	}
}

func TestClockOffUsesArrival(t *testing.T) {
	s := newStore(t)
	p, err := s.Save(context.Background(), "cam-1", "good", time.Unix(0, 0), t0, jpeg)
	if err != nil || !p.TS.Equal(t0) {
		t.Fatalf("ts = %v, err %v", p.TS, err)
	}
}

func TestRetentionDeletesOlderThan30Days(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	now := t0
	old, _ := s.Save(ctx, "cam-1", "good", time.Time{}, now.Add(-31*24*time.Hour), jpeg)
	edge, _ := s.Save(ctx, "cam-1", "good", time.Time{}, now.Add(-29*24*time.Hour), jpeg)
	fresh, _ := s.Save(ctx, "cam-1", "good", time.Time{}, now.Add(-time.Hour), jpeg)

	n, err := s.Prune(ctx, now)
	if err != nil || n != 1 {
		t.Fatalf("pruned %d, err %v", n, err)
	}
	if _, err := os.Stat(filepath.Join(s.Dir, old.Path)); !os.IsNotExist(err) {
		t.Error("old file still there")
	}
	for _, p := range []Photo{edge, fresh} {
		if _, err := os.Stat(filepath.Join(s.Dir, p.Path)); err != nil {
			t.Errorf("kept file missing: %v", err)
		}
	}
	list, _ := s.List(ctx, "", 0, 10)
	if len(list) != 2 {
		t.Errorf("rows = %d", len(list))
	}
}

func TestParseTokens(t *testing.T) {
	m, err := ParseTokens("cam-1:abc cam-2:def")
	if err != nil || m["cam-1"] != "abc" || m["cam-2"] != "def" {
		t.Fatalf("%v %v", m, err)
	}
	if _, err := ParseTokens("nocolon"); err == nil {
		t.Error("accepted bad entry")
	}
	if m, err := ParseTokens("cam-1: cam-2:def"); err != nil || len(m) != 1 || m["cam-2"] != "def" {
		t.Errorf("camera without a token: %v %v", m, err)
	}
	if m, err := ParseTokens(""); err != nil || len(m) != 0 {
		t.Error("empty should be fine")
	}
}

func TestNeighborsStayWithTheCamera(t *testing.T) {
	ctx := context.Background()
	s := &Store{DB: testutil.Store(t).DB(), Dir: t.TempDir(), Tokens: map[string]string{"cam-1": "a", "cam-2": "b"}}
	at := time.Now().Truncate(time.Hour)
	save := func(node, token string, ago int) int64 {
		ts := at.Add(-time.Duration(ago) * time.Hour)
		p, err := s.Save(ctx, node, token, ts, ts, jpeg)
		if err != nil {
			t.Fatal(err)
		}
		return p.ID
	}
	// The newest arrives first, so ids and hours disagree.
	last, first, middle := save("cam-1", "a", 0), save("cam-1", "a", 2), save("cam-1", "a", 1)
	save("cam-2", "b", 1)
	id := func(p *Photo) int64 {
		if p == nil {
			return 0
		}
		return p.ID
	}
	for photo, want := range map[int64][2]int64{first: {0, middle}, middle: {first, last}, last: {middle, 0}} {
		p, older, newer, err := s.Neighbors(ctx, photo)
		if err != nil || p.ID != photo || id(older) != want[0] || id(newer) != want[1] {
			t.Errorf("photo %d: got %d, %d and %d, %v, want %v", photo, id(older), p.ID, id(newer), err, want)
		}
	}
	if _, _, _, err := s.Neighbors(ctx, 99); err != sql.ErrNoRows {
		t.Errorf("missing photo: %v", err)
	}
}
