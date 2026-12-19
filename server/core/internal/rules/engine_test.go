package rules

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/SamuelDenani/estufa/server/core/internal/store"
	"github.com/SamuelDenani/estufa/server/core/internal/telemetry"
	"github.com/SamuelDenani/estufa/server/core/internal/testutil"
)

var t0 = time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)

type recorder struct {
	mu     sync.Mutex
	opened []Request
}

func (r *recorder) RequestOpened(_ context.Context, req Request) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.opened = append(r.opened, req)
	return nil
}

type fixture struct {
	t     *testing.T
	st    *store.Store
	e     *Engine
	notes *recorder
}

func newFixture(t *testing.T) *fixture {
	rules, err := Load("../../rules.yaml")
	if err != nil {
		t.Fatal(err)
	}
	st := testutil.Store(t)
	notes := &recorder{}
	return &fixture{t: t, st: st, notes: notes,
		e: &Engine{DB: st.DB(), Rules: rules, Log: testutil.Logger(t), Notifier: notes}}
}

// feed stores a reading and runs the rules, like the ingest handler does.
func (f *fixture) feed(at time.Time, values map[string]float64) {
	f.t.Helper()
	ctx := context.Background()
	if err := f.st.InsertReadings(ctx, "bench-1", at, at, values); err != nil {
		f.t.Fatal(err)
	}
	if err := f.e.OnReading(ctx, telemetry.Reading{NodeID: "bench-1", TS: at, Values: values}); err != nil {
		f.t.Fatal(err)
	}
}

func (f *fixture) requests(rule, state string) []Request {
	f.t.Helper()
	all, err := f.e.List(context.Background(), state)
	if err != nil {
		f.t.Fatal(err)
	}
	var out []Request
	for _, r := range all {
		if r.Rule == rule {
			out = append(out, r)
		}
	}
	return out
}

func soil(v float64) map[string]float64 { return map[string]float64{"soil_pct": v} }

func TestRulesFileIsValid(t *testing.T) {
	rules, err := Load("../../rules.yaml")
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"soil_dry", "soil_wet", "air_hot", "air_cold", "air_dry", "air_humid", "node_silent"}
	if len(rules) != len(want) {
		t.Fatalf("got %d rules", len(rules))
	}
	for i, id := range want {
		if rules[i].ID != id {
			t.Errorf("rule %d = %s, want %s", i, rules[i].ID, id)
		}
	}
}

func TestParseRejectsBadRules(t *testing.T) {
	bad := []string{
		"rules: []",
		"rules: [{id: a, metric: soil_pct, limit: nope, direction: below, text: x}]",
		"rules: [{id: a, metric: soil_pct, limit: min_soil_pct, direction: sideways, text: x}]",
		"rules: [{id: a, kind: silence, text: x}]",
		"rules: [{id: a, metric: soil_pct, limit: min_soil_pct, direction: below}]",
	}
	for _, y := range bad {
		if _, err := Parse([]byte(y)); err == nil {
			t.Errorf("accepted %q", y)
		}
	}
}

func TestDrySoilOpensExactlyOneRequest(t *testing.T) {
	f := newFixture(t)
	// generic profile: min_soil_pct 30, soil_dry for 30m.
	for i := 0; i <= 29; i++ {
		f.feed(t0.Add(time.Duration(i)*time.Minute), soil(20))
	}
	if n := len(f.requests("soil_dry", "")); n != 0 {
		t.Fatalf("opened before 30 min: %d", n)
	}
	for i := 30; i < 90; i++ {
		f.feed(t0.Add(time.Duration(i)*time.Minute), soil(20))
	}
	open := f.requests("soil_dry", StateOpen)
	if len(open) != 1 {
		t.Fatalf("open requests = %d, want 1", len(open))
	}
	if !open[0].OpenedAt.Equal(t0.Add(30 * time.Minute)) {
		t.Errorf("opened at %v", open[0].OpenedAt)
	}
	if open[0].Text != "Solo seco no vaso 1 (20,0%, mínimo 30,0%). Hora de regar." {
		t.Errorf("text = %q", open[0].Text)
	}
	if len(f.notes.opened) != 1 {
		t.Errorf("notifications = %d", len(f.notes.opened))
	}
}

func TestHysteresisAvoidsFlapping(t *testing.T) {
	f := newFixture(t)
	at := t0
	step := func(v float64) {
		f.feed(at, soil(v))
		at = at.Add(time.Minute)
	}
	for i := 0; i < 31; i++ {
		step(25)
	}
	if len(f.requests("soil_dry", StateOpen)) != 1 {
		t.Fatal("request not opened")
	}
	// Bouncing around the limit (30) but under limit + hysteresis (35).
	for _, v := range []float64{29, 31, 30, 33, 28, 34.9, 31, 29} {
		step(v)
	}
	if all := f.requests("soil_dry", ""); len(all) != 1 || all[0].State != StateOpen {
		t.Fatalf("requests while bouncing = %+v", all)
	}
	step(36)
	all := f.requests("soil_dry", "")
	if len(all) != 1 || all[0].State != StateDone || all[0].ClosedAt == nil {
		t.Fatalf("not closed by return to range: %+v", all)
	}
	// Bouncing just under the limit again does not reopen before "for".
	for _, v := range []float64{29, 31, 29, 31, 29} {
		step(v)
	}
	if n := len(f.requests("soil_dry", StateOpen)); n != 0 {
		t.Fatalf("reopened while bouncing: %d", n)
	}
}

func TestSilentNodeOpensAndPublishingCloses(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	f.feed(t0, soil(50))

	if err := f.e.CheckSilence(ctx, t0.Add(9*time.Minute)); err != nil {
		t.Fatal(err)
	}
	if n := len(f.requests("node_silent", "")); n != 0 {
		t.Fatalf("opened after 9 min: %d", n)
	}
	for _, m := range []int{10, 11, 15} {
		if err := f.e.CheckSilence(ctx, t0.Add(time.Duration(m)*time.Minute)); err != nil {
			t.Fatal(err)
		}
	}
	open := f.requests("node_silent", StateOpen)
	if len(open) != 1 {
		t.Fatalf("open silence requests = %d, want 1", len(open))
	}

	f.feed(t0.Add(16*time.Minute), soil(50))
	if all := f.requests("node_silent", ""); len(all) != 1 || all[0].State != StateDone {
		t.Fatalf("not closed after publishing: %+v", all)
	}
}

func TestChangingProfileChangesLimit(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	if _, err := f.st.DB().Exec(`INSERT INTO plant_profiles VALUES ('succulent', 'Suculenta', 20, 70, 10, 50, 8, 35)`); err != nil {
		t.Fatal(err)
	}
	// 20% is dry for generic (min 30) ...
	for i := 0; i <= 30; i++ {
		f.feed(t0.Add(time.Duration(i)*time.Minute), soil(20))
	}
	if len(f.requests("soil_dry", StateOpen)) != 1 {
		t.Fatal("generic profile should open soil_dry")
	}
	pots, _ := f.e.Pots(ctx)
	if _, err := f.e.SetPotProfile(ctx, pots[0].ID, "succulent"); err != nil {
		t.Fatal(err)
	}
	// ... and fine for succulent (min 10, back above 15): the next reading closes it.
	f.feed(t0.Add(31*time.Minute), soil(20))
	if all := f.requests("soil_dry", ""); len(all) != 1 || all[0].State != StateDone {
		t.Fatalf("new profile not used on next reading: %+v", all)
	}
	if _, err := f.e.SetPotProfile(ctx, pots[0].ID, "nope"); err == nil {
		t.Error("unknown profile accepted")
	}
}

func TestDismissStaysQuietUntilBackInRange(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	for i := 0; i <= 30; i++ {
		f.feed(t0.Add(time.Duration(i)*time.Minute), soil(20))
	}
	req := f.requests("soil_dry", StateOpen)[0]
	if _, err := f.e.Close(ctx, req.ID, StateDismissed, t0.Add(31*time.Minute)); err != nil {
		t.Fatal(err)
	}
	if _, err := f.e.Close(ctx, req.ID, StateDone, t0.Add(31*time.Minute)); err != ErrNotOpen {
		t.Errorf("closing twice: %v", err)
	}
	for i := 32; i < 120; i++ {
		f.feed(t0.Add(time.Duration(i)*time.Minute), soil(20))
	}
	if n := len(f.requests("soil_dry", StateOpen)); n != 0 {
		t.Fatalf("reopened after dismiss: %d", n)
	}
	f.feed(t0.Add(120*time.Minute), soil(50))
	for i := 121; i <= 152; i++ {
		f.feed(t0.Add(time.Duration(i)*time.Minute), soil(20))
	}
	if n := len(f.requests("soil_dry", StateOpen)); n != 1 {
		t.Fatalf("should ask again after going back to range and out again: %d", n)
	}
}

func TestDoneRestartsTimer(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	for i := 0; i <= 30; i++ {
		f.feed(t0.Add(time.Duration(i)*time.Minute), soil(20))
	}
	req := f.requests("soil_dry", StateOpen)[0]
	if _, err := f.e.Close(ctx, req.ID, StateDone, t0.Add(31*time.Minute)); err != nil {
		t.Fatal(err)
	}
	for i := 32; i < 61; i++ {
		f.feed(t0.Add(time.Duration(i)*time.Minute), soil(20))
	}
	if n := len(f.requests("soil_dry", StateOpen)); n != 0 {
		t.Fatalf("reopened before a new 30 min: %d", n)
	}
	f.feed(t0.Add(62*time.Minute), soil(20))
	if n := len(f.requests("soil_dry", StateOpen)); n != 1 {
		t.Fatalf("open = %d, want 1", n)
	}
}
