package main

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/color"
	"image/jpeg"
	"math"
	"runtime"
	"sync"
	"time"

	"github.com/SamuelDenani/estufa/server/core/internal/events"
	"github.com/SamuelDenani/estufa/server/core/internal/photos"
	"github.com/SamuelDenani/estufa/server/core/internal/rules"
	"github.com/SamuelDenani/estufa/server/core/internal/store"
)

const (
	days      = 45
	photoDays = 12
)

var (
	dryPerDay = 11.0 // how much soil moisture a day takes, in points
	watered   = 66.0
	thirsty   = 30.0 // the minimum of the generic profile
)

// world is the simulated greenhouse.
type world struct {
	store    *store.Store
	engine   *rules.Engine
	photos   *photos.Store
	hub      *events.Hub
	scenario string

	mu       sync.Mutex
	lastRain map[string]time.Time // when each pot was last watered
}

// wobble is noise that is the same on every run.
func wobble(ts time.Time, seed float64) float64 {
	x := float64(ts.Unix())/613 + seed*37
	return math.Sin(x) + 0.5*math.Sin(x*2.7+1) + 0.25*math.Sin(x*6.1+2)
}

// daylight goes from 0 at night to 1 at noon.
func daylight(ts time.Time) float64 {
	local := ts.Local()
	h := float64(local.Hour()) + float64(local.Minute())/60
	return math.Max(0, math.Sin((h-6)/13*math.Pi))
}

func air(ts time.Time) (temp, rh, light float64) {
	sun := daylight(ts)
	late := daylight(ts.Add(-2 * time.Hour)) // the air warms after the light
	cloud := 0.85 + 0.15*math.Sin(float64(ts.YearDay())*1.7)
	temp = 19.5 + 8.5*late*cloud + 0.4*wobble(ts, 1)
	rh = 82 - 27*late*cloud + 1.6*wobble(ts, 2)
	light = 40 + 3500*math.Pow(sun, 0.7)*cloud + 40*sun*wobble(ts, 3)
	return round1(temp), round1(rh), math.Round(math.Max(0, light))
}

func round1(v float64) float64 { return math.Round(v*10) / 10 }

func soil(ts, rain time.Time) float64 {
	return round1(math.Max(4, watered-dryPerDay*ts.Sub(rain).Hours()/24+0.3*wobble(ts, 4)))
}

func values(ts, rain time.Time) map[string]float64 {
	temp, rh, light := air(ts)
	s := soil(ts, rain)
	return map[string]float64{"air_temp_c": temp, "air_rh_pct": rh, "light_raw": light,
		"soil_pct": s, "soil_raw": math.Round(3200 - 18*s), "rssi_dbm": -58, "uptime_s": 86400}
}

func (w *world) seed(ctx context.Context, now time.Time) error {
	w.lastRain = map[string]time.Time{}
	if w.scenario == "empty" {
		return nil
	}
	end := now
	if w.scenario == "silent" {
		end = now.Add(-2*time.Hour - 10*time.Minute)
	}
	// How long ago the pot was watered decides how it is today.
	cycle := time.Duration((watered - thirsty) / dryPerDay * 24 * float64(time.Hour))
	age := 30 * time.Hour
	if w.scenario == "thirsty" || w.scenario == "two" {
		age = cycle + 8*time.Hour
	}
	pots := []struct {
		node string
		age  time.Duration
	}{{"bench-1", age}}
	if w.scenario == "two" {
		pots = append(pots, struct {
			node string
			age  time.Duration
		}{"window-1", 20 * time.Hour})
	}
	for _, pot := range pots {
		rain := end.Add(-pot.age)
		w.lastRain[pot.node] = rain
		if err := w.seedPot(ctx, pot.node, rain, cycle, end); err != nil {
			return err
		}
	}
	if w.scenario == "silent" {
		if err := w.store.SetNodeStatus(ctx, "bench-1", "offline", end); err != nil {
			return err
		}
		if err := w.request(ctx, "node_silent", "bench-1", end.Add(10*time.Minute), nil, "open",
			"O nó bench-1 está sem mandar dados há mais de 10 minutos. Confere a energia e o Wi-Fi."); err != nil {
			return err
		}
	}
	if _, err := w.store.Compact(ctx, now); err != nil {
		return err
	}
	return w.seedPhotos(ctx, end)
}

func (w *world) seedPot(ctx context.Context, node string, rain time.Time, cycle time.Duration, end time.Time) error {
	start := end.Add(-days * 24 * time.Hour)
	rains := []time.Time{rain}
	for t := rain; t.After(start); {
		t = t.Add(-cycle - 9*time.Hour - time.Duration(t.Day()%4)*time.Hour)
		rains = append(rains, t)
	}
	at := func(ts time.Time) time.Time {
		for _, r := range rains {
			if !r.After(ts) {
				return r
			}
		}
		return rains[len(rains)-1]
	}
	for ts := start; ts.Before(end); {
		if err := w.store.InsertReadings(ctx, node, ts, ts, values(ts, at(ts))); err != nil {
			return err
		}
		if end.Sub(ts) > 36*time.Hour {
			ts = ts.Add(15 * time.Minute)
		} else {
			ts = ts.Add(2 * time.Minute)
		}
	}
	if err := w.store.InsertReadings(ctx, node, end, end, values(end, rain)); err != nil {
		return err
	}
	if _, err := w.store.DB().ExecContext(ctx, `INSERT INTO pots(node_id, profile_id) VALUES (?, 'generic')`, node); err != nil {
		return err
	}
	var pot string
	if err := w.store.DB().QueryRowContext(ctx, `SELECT id FROM pots WHERE node_id = ?`, node).Scan(&pot); err != nil {
		return err
	}
	text := "Solo seco no vaso " + pot + " (29,4%, mínimo 30,0%). Hora de regar."
	for i := len(rains) - 1; i >= 0; i-- {
		asked := rains[i].Add(cycle + 30*time.Minute)
		if asked.Before(start) || asked.After(end) {
			continue
		}
		var answered *time.Time
		state := "open"
		if i > 0 {
			answered, state = &rains[i-1], "done"
		}
		if err := w.request(ctx, "soil_dry", node, asked, answered, state, text); err != nil {
			return err
		}
	}
	hot := time.Date(end.Year(), end.Month(), end.Day(), 14, 20, 0, 0, time.Local).AddDate(0, 0, -4)
	cooled := hot.Add(2 * time.Hour)
	return w.request(ctx, "air_dry", node, hot, &cooled, "dismissed", "Umidade do ar baixa no vaso "+pot+": 38,6% (mínimo 40,0%).")
}

func (w *world) request(ctx context.Context, rule, node string, opened time.Time, closed *time.Time, state, text string) error {
	var end any
	if closed != nil {
		end = closed.Unix()
	}
	_, err := w.store.DB().ExecContext(ctx,
		`INSERT INTO requests(rule, node_id, opened_at, closed_at, state, text) VALUES (?, ?, ?, ?, ?, ?)`,
		rule, node, opened.Unix(), end, state, text)
	return err
}

func (w *world) seedPhotos(ctx context.Context, end time.Time) error {
	day := time.Date(end.Year(), end.Month(), end.Day(), 0, 0, 0, 0, time.Local)
	type shot struct {
		ts   time.Time
		body chan []byte
	}
	var shots []shot
	slots := make(chan struct{}, runtime.NumCPU())
	for d := photoDays; d >= 0; d-- {
		for h := 6; h <= 19; h++ {
			ts := day.AddDate(0, 0, -d).Add(time.Duration(h) * time.Hour)
			if ts.After(end) {
				break
			}
			dry := 0.0
			if rain, ok := w.lastRain["bench-1"]; ok && ts.After(rain) {
				dry = math.Max(0, math.Min(1, (45-soil(ts, rain))/25))
			}
			s := shot{ts, make(chan []byte, 1)}
			shots = append(shots, s)
			go func() {
				slots <- struct{}{}
				defer func() { <-slots }()
				s.body <- drawPhoto(ts, dry)
			}()
		}
	}
	for _, s := range shots {
		if _, err := w.photos.Save(ctx, "cam-1", "demo", s.ts, s.ts, <-s.body); err != nil {
			return err
		}
	}
	return nil
}

// live keeps readings coming. A request marked as done waters the pot.
func (w *world) live(ctx context.Context, every time.Duration) {
	stream, stop := w.hub.Subscribe()
	defer stop()
	ticker := time.NewTicker(every)
	defer ticker.Stop()
	send := func() {
		now := time.Now()
		w.mu.Lock()
		defer w.mu.Unlock()
		for node, rain := range w.lastRain {
			v := values(now, rain)
			if w.store.InsertReadings(ctx, node, now, now, v) == nil {
				w.hub.Publish(events.Reading, map[string]any{"node_id": node, "ts": now.UTC().Truncate(time.Second), "values": v})
			}
		}
	}
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			send()
		case ev, open := <-stream:
			if !open {
				stream, stop = w.hub.Subscribe()
				continue
			}
			var r rules.Request
			if ev.Type != events.Request || json.Unmarshal(ev.Data, &r) != nil || r.State != rules.StateDone || r.Rule != "soil_dry" {
				continue
			}
			w.mu.Lock()
			w.lastRain[r.NodeID] = time.Now()
			w.mu.Unlock()
			time.AfterFunc(1500*time.Millisecond, send)
		}
	}
}

// drawPhoto makes a small picture of a pot by a window. It is a drawing, not
// a photo of anything.
func drawPhoto(ts time.Time, dry float64) []byte {
	const width, height = 480, 360
	img := image.NewRGBA(image.Rect(0, 0, width, height))
	sun := math.Pow(daylight(ts), 0.6)
	sway := 4 * wobble(ts, 5)
	type leaf struct{ x, y, long, wide, angle, shade float64 }
	var leaves []leaf
	for i := range 13 {
		f := float64(i)/12*2 - 1 // -1 left, 1 right
		angle := f*(1.05+0.65*dry) + sway/90
		long := 74 - 16*math.Abs(f)
		base := 198.0 - 9*float64(i%3)
		leaves = append(leaves, leaf{240 + 8*f + math.Sin(angle)*long*0.8, base - math.Cos(angle)*long*0.8 + 26*dry*math.Abs(f), long * 0.62, 15 + 3*float64(i%3), angle, 0.72 + 0.09*float64(i%4)})
	}
	for y := range height {
		for x := range width {
			fx, fy := float64(x), float64(y)
			// Window behind, a shelf in front.
			r, g, b := 196+30*fy/height, 208+20*fy/height, 206+12*fy/height
			if int(fx)%160 < 7 || (fy > 118 && fy < 125) {
				r, g, b = 226, 228, 222
			}
			if fy > 292 {
				r, g, b = 150-0.2*(fy-292), 122-0.2*(fy-292), 96-0.2*(fy-292)
			}
			if half := 58 - (fy-204)*0.16; fy > 204 && fy < 306 && math.Abs(fx-240) < half {
				side := 1 - 0.35*math.Pow((fx-240)/half, 2) - 0.12*(fx-240)/half
				r, g, b = 214*side, 218*side, 212*side
				if fy < 216 {
					r, g, b = 92+46*dry, 68+44*dry, 50+42*dry
				}
			}
			for _, l := range leaves {
				dx, dy := fx-l.x, fy-l.y
				u := dx*math.Sin(l.angle) - dy*math.Cos(l.angle)
				v := dx*math.Cos(l.angle) + dy*math.Sin(l.angle)
				taper := 1 - 0.45*u/l.long
				if e := u*u/(l.long*l.long) + v*v/(l.wide*l.wide*taper*taper); e < 1 {
					k := l.shade * (1.06 - 0.25*e)
					if math.Abs(v) < 0.9 {
						k *= 1.18
					}
					r, g, b = (74+54*dry)*k, (132-6*dry)*k, (70+2*dry)*k
				}
			}
			lit := 0.2 + 0.86*sun
			grain := 3 * math.Sin(fx*12.9898+fy*78.233+float64(ts.Unix()%97))
			img.SetRGBA(x, y, color.RGBA{shade(r*lit + grain), shade(g*lit + grain), shade(b*(lit+0.06*(1-sun)) + grain), 255})
		}
	}
	var out bytes.Buffer
	_ = jpeg.Encode(&out, img, &jpeg.Options{Quality: 82})
	return out.Bytes()
}

func shade(v float64) uint8 { return uint8(math.Max(0, math.Min(255, v))) }
