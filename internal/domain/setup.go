package domain

import (
	"context"
	"fmt"
	"log/slog"
	"math"
	"sort"
	"strconv"
	"strings"
	"time"

	"zenvosoft.com/merchandiser-attendance-app/internal/platform/audit"
	"zenvosoft.com/merchandiser-attendance-app/internal/platform/fault"
	"zenvosoft.com/merchandiser-attendance-app/internal/platform/store"
)

// Service is the entry point to all operations.
//
// The audit trail cannot be erased. It therefore holds what managers change,
// and nothing about when or where a merchandiser worked: check-ins and own
// corrections are written only into the visit.
type Service struct {
	db       *store.DB
	log      *audit.Log
	settings *store.Table[Settings, *Settings]
	reads    *store.Table[Read, *Read]
	stores   *store.Table[Store, *Store]
	plans    *store.Table[Plan, *Plan]
	visits   *store.Table[Visit, *Visit]
}

// New registers the tables.
func New(db *store.DB, log *audit.Log) *Service {
	return &Service{
		db: db, log: log,
		settings: store.NewTable[Settings](db, "settings"),
		reads:    store.NewTable[Read](db, "reads"),
		stores:   store.NewTable[Store](db, "stores"),
		plans:    store.NewTable[Plan](db, "plans"),
		visits:   store.NewTable[Visit](db, "visits"),
	}
}

func (s *Service) rules(tx *store.Tx) Settings {
	if x, ok := s.settings.First(tx, nil); ok {
		return x
	}
	return defaults()
}

// Settings returns the rules of the team.
func (s *Service) Settings() (x Settings, err error) {
	err = s.db.View(func(tx *store.Tx) error { x = s.rules(tx); return nil })
	return x, err
}

// SaveSettings changes the rules. Everybody has to read a new notice again.
func (s *Service) SaveSettings(actor string, x Settings) error {
	if x.PositionDays > x.VisitDays {
		return fault.Invalid("position_days", "Positions cannot be kept longer than the visits.")
	}
	return s.db.Update(func(tx *store.Tx) error {
		old := s.rules(tx)
		x.Meta, x.NoticeNo = old.Meta, old.NoticeNo
		if old.Notice != x.Notice || old.PositionDays != x.PositionDays || old.VisitDays != x.VisitDays || old.Owner != x.Owner {
			x.NoticeNo++
		}
		var err error
		if x.ID == 0 {
			err = s.settings.Insert(tx, &x)
		} else {
			err = s.settings.Update(tx, &x)
		}
		if err != nil {
			return err
		}
		return s.log.Add(tx, actor, "changed", "settings", x.ID, fmt.Sprintf("positions %d days, visits %d days", x.PositionDays, x.VisitDays))
	})
}

func (s *Service) hasRead(tx *store.Tx, user string) (Read, bool) {
	no := s.rules(tx).NoticeNo
	return s.reads.First(tx, func(r Read) bool { return r.User == user && r.NoticeNo == no })
}

// HasRead reports whether somebody confirmed the current notice, and when.
func (s *Service) HasRead(user string) (r Read, ok bool, err error) {
	err = s.db.View(func(tx *store.Tx) error { r, ok = s.hasRead(tx, user); return nil })
	return r, ok, err
}

// MarkRead records that somebody has read the current notice.
func (s *Service) MarkRead(user string) error {
	return s.db.Update(func(tx *store.Tx) error {
		if _, ok := s.hasRead(tx, user); ok {
			return nil
		}
		return s.reads.Insert(tx, &Read{User: user, NoticeNo: s.rules(tx).NoticeNo, At: time.Now().UTC()})
	})
}

func checkPlace(x Store) error {
	if x.Located && (math.Abs(x.Lat) > 90 || math.Abs(x.Lon) > 180 || (x.Lat == 0 && x.Lon == 0)) {
		return fault.Invalid("lat", "This is no valid position. Latitude is between -90 and 90, longitude between -180 and 180.")
	}
	if x.Radius < 20 || x.Radius > 5000 {
		return fault.Invalid("radius", "The radius must be between 20 and 5000 m.")
	}
	return nil
}

// SaveStore adds a store when x.ID is zero and changes it otherwise.
func (s *Service) SaveStore(actor string, x Store) (int64, error) {
	if err := checkPlace(x); err != nil {
		return 0, err
	}
	err := s.db.Update(func(tx *store.Tx) error {
		if _, dup := s.stores.First(tx, func(o Store) bool { return o.ID != x.ID && same(o.Code, x.Code) }); dup {
			return fault.Invalid("code", "Another store has this code.")
		}
		return s.putStore(tx, actor, &x)
	})
	return x.ID, err
}

func (s *Service) putStore(tx *store.Tx, actor string, x *Store) error {
	action := "added"
	if x.ID == 0 {
		x.Active = true
		if err := s.stores.Insert(tx, x); err != nil {
			return err
		}
	} else {
		old, err := s.stores.Get(tx, x.ID)
		if err != nil {
			return err
		}
		x.Meta, action = old.Meta, "changed"
		if err := s.stores.Update(tx, x); err != nil {
			return err
		}
	}
	return s.log.Add(tx, actor, action, "store", x.ID, x.Code+" "+x.Name)
}

// ImportStores reads lines with code; name; address; latitude; longitude;
// radius. The last three can be empty. A known code changes that store.
func (s *Service) ImportStores(actor, text string) (added, changed int, err error) {
	text = strings.NewReplacer("\r\n", "\n", "\r", "\n").Replace(text)
	var list []Store
	for i, line := range strings.Split(text, "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		sep := ";"
		if strings.Contains(line, "\t") {
			sep = "\t"
		}
		f := strings.Split(line, sep)
		for len(f) < 6 {
			f = append(f, "")
		}
		for j := range f {
			f[j] = strings.TrimSpace(f[j])
		}
		if i == 0 && same(f[0], "code") {
			continue
		}
		bad := func(what string) error { return fault.Invalid("text", "Line %d: %s", i+1, what) }
		if f[0] == "" || f[1] == "" || len(f[0]) > 20 || len(f[1]) > 120 || len(f[2]) > 200 {
			return 0, 0, bad("a store needs a code of at most 20 and a name of at most 120 characters.")
		}
		x := Store{Code: f[0], Name: f[1], Address: f[2], Radius: 150}
		if f[3] != "" || f[4] != "" {
			lat, err1 := strconv.ParseFloat(strings.ReplaceAll(f[3], ",", "."), 64)
			lon, err2 := strconv.ParseFloat(strings.ReplaceAll(f[4], ",", "."), 64)
			if err1 != nil || err2 != nil {
				return 0, 0, bad("latitude and longitude must be numbers such as 53.5503.")
			}
			x.Lat, x.Lon, x.Located = lat, lon, true
		}
		if f[5] != "" {
			if x.Radius, err = strconv.Atoi(f[5]); err != nil {
				return 0, 0, bad("the radius must be a number of metres.")
			}
		}
		if err := checkPlace(x); err != nil {
			return 0, 0, bad(err.Error())
		}
		list = append(list, x)
	}
	if len(list) == 0 || len(list) > 5000 {
		return 0, 0, fault.Invalid("text", "Enter between 1 and 5000 lines.")
	}
	err = s.db.Update(func(tx *store.Tx) error {
		for _, x := range list {
			if old, ok := s.stores.First(tx, func(o Store) bool { return same(o.Code, x.Code) }); ok {
				x.ID, x.Every, x.Active = old.ID, old.Every, old.Active
				if !x.Located {
					x.Located, x.Lat, x.Lon, x.Radius = old.Located, old.Lat, old.Lon, old.Radius
				}
				changed++
			} else {
				added++
			}
			if err := s.putStore(tx, actor, &x); err != nil {
				return err
			}
		}
		return nil
	})
	return added, changed, err
}

// PlaceFromVisit takes the position of a check-in as the place of the store.
func (s *Service) PlaceFromVisit(actor string, visitID int64) (storeID int64, err error) {
	err = s.db.Update(func(tx *store.Tx) error {
		v, err := s.visits.Get(tx, visitID)
		if err != nil {
			return err
		}
		if v.In.Position == nil {
			return fault.Invalid("", "This check-in has no position.")
		}
		if v.User == actor {
			return fault.Denied("This is your own visit. Another manager has to do this.")
		}
		x, err := s.stores.Get(tx, v.StoreID)
		if err != nil {
			return err
		}
		storeID = x.ID
		x.Lat, x.Lon, x.Located = v.In.Position.Lat, v.In.Position.Lon, true
		return s.putStore(tx, actor, &x)
	})
	return storeID, err
}

// StoreRow is a store with its visits.
type StoreRow struct {
	Store Store
	Last  time.Time
	Due   time.Time // zero without a rule
	Count int       // visits in the last 30 days
}

// Late reports whether a visit is overdue.
func (r StoreRow) Late() bool {
	return r.Store.Active && !r.Due.IsZero() && Day(time.Now()).After(r.Due)
}

// Stores lists stores by name.
func (s *Service) Stores(q string, all bool) (out []StoreRow, err error) {
	month := time.Now().AddDate(0, 0, -30)
	err = s.db.View(func(tx *store.Tx) error {
		at := map[int64]int{}
		for _, x := range s.stores.List(tx, func(x Store) bool { return (all || x.Active) && has(q, x.Code, x.Name, x.Address) }) {
			out = append(out, StoreRow{Store: x})
		}
		sort.SliceStable(out, func(i, j int) bool {
			return strings.ToLower(out[i].Store.Name) < strings.ToLower(out[j].Store.Name)
		})
		for i, r := range out {
			at[r.Store.ID] = i
		}
		for _, v := range s.visits.List(tx, func(v Visit) bool { return v.State != Rejected }) {
			i, ok := at[v.StoreID]
			if !ok {
				continue
			}
			if v.In.At.After(out[i].Last) {
				out[i].Last = v.In.At
			}
			if v.In.At.After(month) {
				out[i].Count++
			}
		}
		return nil
	})
	for i, r := range out {
		if r.Store.Every > 0 {
			from := r.Last
			if from.IsZero() {
				from = r.Store.CreatedAt
			}
			out[i].Due = Day(from).AddDate(0, 0, r.Store.Every)
		}
	}
	return out, err
}

// Store returns one store.
func (s *Service) Store(id int64) (x Store, err error) {
	err = s.db.View(func(tx *store.Tx) error { x, err = s.stores.Get(tx, id); return err })
	return x, err
}

// Erased says what the clean-up removed.
type Erased struct{ Positions, Visits int }

// EraseOld removes positions and visits whose time is over.
func (s *Service) EraseOld(now time.Time) (n Erased, err error) {
	err = s.db.Update(func(tx *store.Tx) error {
		x := s.rules(tx)
		positions, visits := now.AddDate(0, 0, -x.PositionDays), now.AddDate(0, 0, -x.VisitDays)
		for _, v := range s.visits.List(tx, func(v Visit) bool { return v.In.At.Before(positions) }) {
			if v.In.At.Before(visits) {
				if err := s.visits.Delete(tx, v.ID); err != nil {
					return err
				}
				n.Visits++
				continue
			}
			if clearPosition(&v) {
				if err := s.visits.Update(tx, &v); err != nil {
					return err
				}
				n.Positions++
			}
		}
		for _, p := range s.plans.List(tx, func(p Plan) bool { return p.Day.Before(visits) }) {
			if err := s.plans.Delete(tx, p.ID); err != nil {
				return err
			}
			n.Visits++
		}
		if n == (Erased{}) {
			return nil
		}
		return s.log.Add(tx, "system", "erased old data", "settings", x.ID, plural(n.Positions, "position")+", "+plural(n.Visits, "visit or plan"))
	})
	if err != nil || n == (Erased{}) {
		return n, err
	}
	return n, s.db.Purge()
}

func clearPosition(v *Visit) (had bool) {
	for _, x := range []*Stamp{&v.In, &v.Out} {
		if x.Position != nil {
			x.Position, x.Distance, had = nil, 0, true
		}
	}
	return had
}

// ErasePerson removes the plans, visits and notices of a person up to a day.
func (s *Service) ErasePerson(actor, user string, until time.Time) (n int, err error) {
	if !until.Before(time.Now()) {
		return 0, fault.Invalid("until", "The day must not be in the future.")
	}
	end := Day(until).AddDate(0, 0, 1)
	err = s.db.Update(func(tx *store.Tx) error {
		for _, v := range s.visits.List(tx, func(v Visit) bool { return v.User == user && v.In.At.Before(end) }) {
			if err := s.visits.Delete(tx, v.ID); err != nil {
				return err
			}
			n++
		}
		for _, p := range s.plans.List(tx, func(p Plan) bool { return p.User == user && p.Day.Before(end) }) {
			if err := s.plans.Delete(tx, p.ID); err != nil {
				return err
			}
			n++
		}
		for _, r := range s.reads.List(tx, func(r Read) bool { return r.User == user && r.At.Before(end) }) {
			if err := s.reads.Delete(tx, r.ID); err != nil {
				return err
			}
			n++
		}
		return s.log.Add(tx, actor, "erased a person", "settings", 0, plural(n, "record"))
	})
	if err != nil {
		return 0, err
	}
	return n, s.db.Purge()
}

// KeepErasing removes old data at the start and then every hour.
func (s *Service) KeepErasing(log *slog.Logger) func(context.Context) error {
	return func(ctx context.Context) error {
		if _, err := s.EraseOld(time.Now()); err != nil {
			return err
		}
		go func() {
			t := time.NewTicker(time.Hour)
			defer t.Stop()
			for {
				select {
				case <-ctx.Done():
					return
				case now := <-t.C:
					if _, err := s.EraseOld(now); err != nil {
						log.Error("erase old data", "error", err)
					}
				}
			}
		}()
		return nil
	}
}
