package domain

import (
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"zenvosoft.com/merchandiser-attendance-app/internal/platform/audit"
	"zenvosoft.com/merchandiser-attendance-app/internal/platform/store"
)

func TestEraseOld(t *testing.T) {
	dir := t.TempDir()
	db, err := store.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	s := New(db, audit.New(db))
	if err := db.Load(); err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	now := time.Now()
	add := func(days int, note string) {
		at := now.AddDate(0, 0, -days)
		p := &Point{Lat: 12.34567, Lon: 1, Acc: 5}
		v := Visit{User: "ann", In: Stamp{At: at, Result: AtStore, Position: p, Distance: 7}, Out: Stamp{At: at.Add(time.Hour), Result: AtStore, Position: p}, State: Confirmed, Note: note}
		if err := db.Update(func(tx *store.Tx) error { return s.visits.Insert(tx, &v) }); err != nil {
			t.Fatal(err)
		}
	}
	add(29, "young")
	add(31, "position gone")
	add(731, "all gone")
	n, err := s.EraseOld(now)
	if err != nil || n.Positions != 1 || n.Visits != 1 {
		t.Fatalf("got %+v, %v", n, err)
	}
	rows, _ := s.Visits(VisitFilter{})
	if len(rows) != 2 || rows[0].Visit.In.Position == nil || rows[1].Visit.In.Position != nil || rows[1].Visit.Out.Position != nil || rows[1].Visit.In.Distance != 0 || rows[1].Visit.In.Result != AtStore {
		t.Errorf("got %+v", rows)
	}
	// Nothing of it is left in the files either.
	text := ""
	files, _ := filepath.Glob(filepath.Join(dir, "*"))
	for _, f := range files {
		raw, _ := os.ReadFile(f)
		text += string(raw)
	}
	if strings.Contains(text, "all gone") || strings.Count(text, "12.34567") != 2 {
		t.Errorf("old data is still on the disk: %d positions", strings.Count(text, "12.34567"))
	}
	if n, err := s.EraseOld(now); err != nil || n != (Erased{}) {
		t.Errorf("second run: %+v, %v", n, err)
	}
}

func TestMetres(t *testing.T) {
	// One degree of latitude is 111.19 km on a sphere with 6,371 km.
	if d := Metres(53, 10, 54, 10); math.Abs(d-111194.9) > 1 {
		t.Errorf("one degree of latitude: %.1f", d)
	}
	if d := Metres(60, 10, 60, 11); math.Abs(d-55597) > 5 {
		t.Errorf("one degree of longitude at 60 degrees north: %.1f", d)
	}
	if d := Metres(0, 179.9995, 0, -179.9995); math.Abs(d-111.2) > 0.1 {
		t.Errorf("over the date line: %.1f", d)
	}
}

func TestJudge(t *testing.T) {
	x := Store{Located: true, Lat: 53.55, Lon: 10, Radius: 150}
	at := func(metres, acc float64) *Point { return &Point{Lat: 53.55 + metres/111194.9, Lon: 10, Acc: acc} }
	for _, c := range []struct {
		name string
		p    *Point
		x    Store
		want string
	}{
		{"in the store", at(10, 20), x, AtStore},
		{"at the edge with accuracy", at(180, 40), x, AtStore},
		{"just too far", at(195, 40), x, Away},
		{"far away", at(4000, 10), x, Away},
		{"not precise", at(10, 151), x, Vague},
		{"no position", nil, x, Missing},
		{"store without position", at(10, 10), Store{Radius: 150}, NoTarget},
	} {
		if got, _ := Judge(c.p, c.x, 150); got != c.want {
			t.Errorf("%s: got %s, want %s", c.name, got, c.want)
		}
	}
	if _, d := Judge(at(4000, 10), x, 150); d != 4000 {
		t.Errorf("distance %d", d)
	}
}

func TestWorkDays(t *testing.T) {
	clock := func(h, m int) time.Time { return time.Date(2026, 3, 4, h, m, 0, 0, time.Local) }
	visit := func(h1, m1, h2, m2, pause int, state string) Visit {
		return Visit{User: "ann", In: Stamp{At: clock(h1, m1)}, Out: Stamp{At: clock(h2, m2)}, Break: pause, State: state}
	}
	list := []Visit{
		visit(13, 0, 15, 30, 15, Waiting),
		visit(8, 0, 9, 30, 0, Confirmed),
		visit(10, 0, 12, 0, 0, Accepted),
		visit(16, 0, 20, 0, 0, Rejected),
	}
	got := WorkDays(list, defaults())
	if len(got) != 1 {
		t.Fatalf("got %d days", len(got))
	}
	d := got[0]
	// 08:00 to 15:30 is 450 minutes, minus 15 of break.
	if d.Visits != 3 || d.Work != 435 || d.Store != 90+120+135 || d.Between != 30+60 || d.Break != 15 || !d.Open {
		t.Errorf("got %+v", d)
	}
	if len(d.Alerts) != 1 {
		t.Errorf("15 minutes of break are not enough: %v", d.Alerts)
	}
	x := defaults()
	x.LongDay, x.BreakMinutes = 7, 0
	if a := WorkDays(list, x)[0].Alerts; len(a) != 1 || a[0] != "More than 7:00 hours of work" {
		t.Errorf("got %v", a)
	}
}

func TestMonday(t *testing.T) {
	for day := 2; day <= 8; day++ {
		if got := Monday(time.Date(2026, 3, day, 23, 59, 0, 0, time.Local)); got.Day() != 2 {
			t.Errorf("%d March: got %v", day, got)
		}
	}
	if Hours(65) != "1:05" || Hours(-30) != "-0:30" {
		t.Error("hours")
	}
}
