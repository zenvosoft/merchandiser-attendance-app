package domain

import (
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"zenvosoft.com/merchandiser-attendance-app/internal/platform/fault"
	"zenvosoft.com/merchandiser-attendance-app/internal/platform/store"
)

// AddPlan plans a visit, and the same visit in the following weeks.
func (s *Service) AddPlan(actor string, p Plan, weeks int) error {
	p.Day = Day(p.Day)
	if p.Day.Before(Day(time.Now())) {
		return fault.Invalid("day", "The day has passed.")
	}
	return s.db.Update(func(tx *store.Tx) error {
		x, err := s.stores.Get(tx, p.StoreID)
		if err != nil {
			return err
		}
		if !x.Active {
			return fault.Invalid("store_id", "This store is not active.")
		}
		first := p.Day
		for i := range weeks {
			p.Meta, p.Day = store.Meta{}, first.AddDate(0, 0, 7*i)
			if _, dup := s.plans.First(tx, func(o Plan) bool {
				return o.User == p.User && o.StoreID == p.StoreID && o.Day.Equal(p.Day) && o.From == p.From
			}); dup {
				return fault.Invalid("day", "This visit is already planned on %s.", p.Day.Format("2 Jan 2006"))
			}
			if err := s.plans.Insert(tx, &p); err != nil {
				return err
			}
		}
		return s.log.Add(tx, actor, "planned", "store", x.ID, plural(weeks, "visit"))
	})
}

// DeletePlan removes a planned visit that was not started. With a user, it
// must be the plan of this user.
func (s *Service) DeletePlan(user string, id int64) (p Plan, err error) {
	err = s.db.Update(func(tx *store.Tx) error {
		if p, err = s.plans.Get(tx, id); err != nil {
			return err
		}
		if user != "" && p.User != user {
			return fault.Denied("This is the plan of another person.")
		}
		if _, ok := s.visits.First(tx, func(v Visit) bool { return v.PlanID == id }); ok {
			return fault.Invalid("", "This visit has already started.")
		}
		return s.plans.Delete(tx, id)
	})
	return p, err
}

// MissPlan records why a planned visit was not possible.
func (s *Service) MissPlan(user string, id int64, why string) error {
	if why == "" {
		return fault.Invalid("", "Write why the visit is not possible.")
	}
	return s.db.Update(func(tx *store.Tx) error {
		p, err := s.plans.Get(tx, id)
		if err != nil {
			return err
		}
		if p.User != user {
			return fault.Denied("This is the plan of another person.")
		}
		if _, ok := s.visits.First(tx, func(v Visit) bool { return v.PlanID == id }); ok {
			return fault.Invalid("", "This visit has already started.")
		}
		p.Missed = why
		return s.plans.Update(tx, &p)
	})
}

// stamp makes a check-in or check-out and asks for a reason when the location
// does not confirm it.
func (s *Service) stamp(tx *store.Tx, x Store, p *Point, why string) (Stamp, error) {
	out := Stamp{At: time.Now().UTC(), Position: p, Why: why}
	out.Result, out.Distance = Judge(p, x, s.rules(tx).MaxAccuracy)
	if out.Result == AtStore {
		out.Why = ""
	}
	if why == "" {
		switch out.Result {
		case Away:
			return out, fault.Invalid("why", "Your phone says that you are %d m away from %s. Go to the store and try again, or write why.", out.Distance, x.Name)
		case Missing:
			return out, fault.Invalid("why", "There is no position. Allow it in the browser and try again, or write why.")
		case Vague:
			return out, fault.Invalid("why", "The position is only accurate to %.0f m. Try again near a window or outside, or write why.", p.Acc)
		}
	}
	return out, nil
}

// CheckIn starts a visit now.
func (s *Service) CheckIn(user string, storeID, planID int64, p *Point, why string) (v Visit, err error) {
	err = s.db.Update(func(tx *store.Tx) error {
		if _, ok := s.hasRead(tx, user); !ok {
			return fault.Invalid("", "Please read the information about your data first.")
		}
		if o, ok := s.visits.First(tx, func(v Visit) bool { return v.User == user && v.State == Running }); ok {
			return fault.Invalid("", "Your visit from %s is still running. Check out first.", o.In.At.Local().Format("2 Jan 15:04"))
		}
		if planID != 0 {
			plan, err := s.plans.Get(tx, planID)
			if errors.Is(err, store.ErrNotFound) {
				return fault.Invalid("", "This planned visit was deleted in the meantime. Choose the store under My day.")
			}
			if err != nil {
				return err
			}
			if plan.User != user || plan.StoreID != storeID {
				return fault.Denied("This is the plan of another person or store.")
			}
			if _, ok := s.visits.First(tx, func(v Visit) bool { return v.PlanID == planID }); ok {
				return fault.Invalid("", "This planned visit was already started.")
			}
			if plan.Missed != "" {
				plan.Missed = ""
				if err := s.plans.Update(tx, &plan); err != nil {
					return err
				}
			}
		}
		x, err := s.stores.Get(tx, storeID)
		if err != nil {
			return err
		}
		if !x.Active {
			return fault.Invalid("store_id", "This store is not active.")
		}
		in, err := s.stamp(tx, x, p, why)
		if err != nil {
			return err
		}
		v = Visit{User: user, StoreID: storeID, PlanID: planID, In: in, State: Running}
		return s.visits.Insert(tx, &v)
	})
	return v, err
}

// CheckOut ends a visit now.
func (s *Service) CheckOut(user string, id int64, p *Point, why string, pause int, note string) (v Visit, err error) {
	err = s.db.Update(func(tx *store.Tx) error {
		if v, err = s.own(tx, user, id); err != nil {
			return err
		}
		if v.State != Running {
			return fault.Invalid("", "This visit has already ended.")
		}
		x, err := s.stores.Get(tx, v.StoreID)
		if err != nil {
			return err
		}
		if v.Out, err = s.stamp(tx, x, p, why); err != nil {
			return err
		}
		if time.Duration(pause)*time.Minute > v.Out.At.Sub(v.In.At) {
			return fault.Invalid("break", "The break is longer than the visit.")
		}
		v.Break, v.Note, v.State = pause, note, Waiting
		if v.In.Result == AtStore && v.Out.Result == AtStore {
			v.State = Confirmed
		}
		return s.visits.Update(tx, &v)
	})
	return v, err
}

func (s *Service) own(tx *store.Tx, user string, id int64) (Visit, error) {
	v, err := s.visits.Get(tx, id)
	if err == nil && v.User != user {
		err = fault.Denied("This is the visit of another person.")
	}
	return v, err
}

// times checks hand-written times of a visit.
func (s *Service) times(tx *store.Tx, id int64, user string, in, out time.Time, pause int) error {
	switch now := time.Now(); {
	case !in.Before(out):
		return fault.Invalid("out", "The end must be after the start.")
	case out.After(now):
		return fault.Invalid("out", "The end is in the future.")
	case out.Sub(in) > 24*time.Hour:
		return fault.Invalid("out", "A visit can last 24 hours at most.")
	case time.Duration(pause)*time.Minute > out.Sub(in):
		return fault.Invalid("break", "The break is longer than the visit.")
	case in.Before(now.AddDate(0, 0, -s.rules(tx).VisitDays)):
		return fault.Invalid("in", "Visits as old as this are erased.")
	}
	if o, ok := s.visits.First(tx, func(v Visit) bool {
		end := v.Out.At
		if v.State == Running {
			end = time.Now()
		}
		return v.ID != id && v.User == user && v.State != Rejected && in.Before(end) && v.In.At.Before(out)
	}); ok {
		return fault.Invalid("in", "This overlaps with the visit from %s.", o.In.At.Local().Format("2 Jan 15:04"))
	}
	return nil
}

// AddVisit enters a visit afterwards, for example when the phone was empty. A
// field manager has to accept it.
func (s *Service) AddVisit(user string, storeID int64, in, out time.Time, pause int, why string) (v Visit, err error) {
	err = s.db.Update(func(tx *store.Tx) error {
		if _, err := s.stores.Get(tx, storeID); err != nil {
			return err
		}
		if err := s.times(tx, 0, user, in, out, pause); err != nil {
			return err
		}
		v = Visit{
			User: user, StoreID: storeID, Break: pause, State: Waiting,
			In: Stamp{At: in.UTC(), Result: Typed, Why: why}, Out: Stamp{At: out.UTC(), Result: Typed},
		}
		return s.visits.Insert(tx, &v)
	})
	return v, err
}

// Correct changes the times of a visit. The old times stay in its history.
// A manager's correction is accepted at once, except for the own visit.
func (s *Service) Correct(actor string, manager bool, id int64, in, out time.Time, pause int, why string) error {
	return s.db.Update(func(tx *store.Tx) error {
		v, err := s.visits.Get(tx, id)
		if err != nil {
			return err
		}
		if v.User != actor && !manager {
			return fault.Denied("This is the visit of another person.")
		}
		if v.State == Rejected && !manager {
			return fault.Invalid("", "This visit was rejected. Talk to your field manager.")
		}
		if err := s.times(tx, id, v.User, in, out, pause); err != nil {
			return err
		}
		clock := func(t time.Time) string {
			if t.IsZero() {
				return "open"
			}
			return t.Local().Format("2 Jan 15:04")
		}
		v.Changes = append(v.Changes, Change{
			At: time.Now().UTC(), By: actor, Why: why,
			What: fmt.Sprintf("before: %s to %s, break %d min", clock(v.In.At), clock(v.Out.At), v.Break),
		})
		// The position belongs to the old time, so it proves nothing any more.
		if !minute(v.In.At).Equal(minute(in)) {
			v.In = Stamp{At: in.UTC(), Result: Typed, Why: v.In.Why}
		}
		if !minute(v.Out.At).Equal(minute(out)) {
			v.Out = Stamp{At: out.UTC(), Result: Typed, Why: v.Out.Why}
		}
		v.Break, v.State, v.Decided, v.Comment = pause, Waiting, "", ""
		if v.User != actor {
			v.State, v.Decided = Accepted, actor
			if err := s.log.Add(tx, actor, "corrected", "visit", id, ""); err != nil {
				return err
			}
		}
		return s.visits.Update(tx, &v)
	})
}

func minute(t time.Time) time.Time { return t.Truncate(time.Minute) }

// Decide accepts or rejects a visit that the location did not confirm.
func (s *Service) Decide(actor string, id int64, yes bool, comment string) error {
	return s.db.Update(func(tx *store.Tx) error {
		v, err := s.visits.Get(tx, id)
		if err != nil {
			return err
		}
		if v.User == actor {
			return fault.Denied("This is your own visit. Another manager has to decide.")
		}
		if v.State != Waiting {
			return fault.Invalid("", "There is nothing to decide. The visit is: %s.", strings.ToLower(v.StateText()))
		}
		if !yes && comment == "" {
			return fault.Invalid("", "Write why you reject the visit.")
		}
		v.State, v.Decided, v.Comment = Accepted, actor, comment
		if !yes {
			v.State = Rejected
		}
		if err := s.visits.Update(tx, &v); err != nil {
			return err
		}
		return s.log.Add(tx, actor, v.State, "visit", id, "")
	})
}

// EraseVisit deletes one visit.
func (s *Service) EraseVisit(actor string, id int64) error {
	err := s.db.Update(func(tx *store.Tx) error {
		if err := s.visits.Delete(tx, id); err != nil {
			return err
		}
		return s.log.Add(tx, actor, "erased", "visit", id, "")
	})
	if err != nil {
		return err
	}
	return s.db.Purge()
}

// VisitRow is a visit with its store.
type VisitRow struct {
	Visit Visit
	Store Store
}

// VisitFilter picks visits. Empty fields match everything.
type VisitFilter struct {
	User, State, Q string
	StoreID        int64
	From, To       time.Time // days, To is included
}

// Visits lists visits, newest first.
func (s *Service) Visits(f VisitFilter) (out []VisitRow, err error) {
	err = s.db.View(func(tx *store.Tx) error {
		out, err = s.rows(tx, f)
		return err
	})
	return out, err
}

func (s *Service) rows(tx *store.Tx, f VisitFilter) (out []VisitRow, err error) {
	names := map[int64]Store{}
	for _, x := range s.stores.List(tx, nil) {
		names[x.ID] = x
	}
	for _, v := range s.visits.List(tx, func(v Visit) bool {
		return (f.User == "" || v.User == f.User) && (f.State == "" || v.State == f.State) && (f.StoreID == 0 || v.StoreID == f.StoreID) &&
			(f.From.IsZero() || !v.In.At.Before(f.From)) && (f.To.IsZero() || v.In.At.Before(f.To.AddDate(0, 0, 1)))
	}) {
		if x := names[v.StoreID]; has(f.Q, v.User, x.Code, x.Name) {
			out = append(out, VisitRow{v, x})
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Visit.In.At.After(out[j].Visit.In.At) })
	return out, nil
}

// Visit returns one visit with its store and plan.
func (s *Service) Visit(id int64) (r VisitRow, p *Plan, err error) {
	err = s.db.View(func(tx *store.Tx) error {
		if r.Visit, err = s.visits.Get(tx, id); err != nil {
			return err
		}
		if r.Visit.PlanID != 0 {
			if x, err := s.plans.Get(tx, r.Visit.PlanID); err == nil {
				p = &x
			}
		}
		r.Store, err = s.stores.Get(tx, r.Visit.StoreID)
		return err
	})
	return r, p, err
}

// PlanRow is a planned visit with what became of it.
type PlanRow struct {
	Plan  Plan
	Store Store
	Visit *Visit
}

// StateText is the state for people.
func (r PlanRow) StateText() string {
	switch {
	case r.Visit != nil && r.Visit.State == Running:
		return "At the store"
	case r.Visit != nil:
		return "Done"
	case r.Plan.Missed != "":
		return "Not possible"
	case r.Plan.Day.Before(Day(time.Now())):
		return "Missed"
	case r.Late():
		return "Late"
	}
	return "Planned"
}

// StateKind is the colour of the state.
func (r PlanRow) StateKind() string {
	switch r.StateText() {
	case "Done":
		return "good"
	case "At the store":
		return "info"
	case "Missed":
		return "bad"
	case "Planned":
		return "muted"
	}
	return "warn"
}

// Late reports whether the planned time passed 15 minutes ago without a
// check-in.
func (r PlanRow) Late() bool {
	if r.Visit != nil || r.Plan.Missed != "" || r.Plan.From == "" {
		return false
	}
	t, err := time.ParseInLocation("2006-01-02 15:04", r.Plan.Day.Local().Format("2006-01-02 ")+r.Plan.From, time.Local)
	return err == nil && time.Now().After(t.Add(15*time.Minute))
}

// Plans lists planned visits between two days, both included.
func (s *Service) Plans(user string, from, to time.Time) (out []PlanRow, err error) {
	err = s.db.View(func(tx *store.Tx) error {
		done := map[int64]Visit{}
		for _, v := range s.visits.List(tx, func(v Visit) bool { return v.PlanID != 0 && v.State != Rejected }) {
			done[v.PlanID] = v
		}
		for _, p := range s.plans.List(tx, func(p Plan) bool { return (user == "" || p.User == user) && !p.Day.Before(from) && !p.Day.After(to) }) {
			x, err := s.stores.Get(tx, p.StoreID)
			if err != nil {
				return err
			}
			r := PlanRow{Plan: p, Store: x}
			if v, ok := done[p.ID]; ok {
				r.Visit = &v
			}
			out = append(out, r)
		}
		return nil
	})
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i].Plan, out[j].Plan
		if !a.Day.Equal(b.Day) {
			return a.Day.Before(b.Day)
		}
		if a.User != b.User {
			return a.User < b.User
		}
		return a.From < b.From
	})
	return out, err
}

// Overview is the start page.
type Overview struct {
	Plans     []PlanRow
	Done      int
	Late      int
	Running   []VisitRow
	Forgotten int // running for too long
	Waiting   []VisitRow
	Due       []StoreRow
	NoPlace   int // active stores without a position
	Stores    int
	Month     int // visits in 30 days
	OpenHours int
}

// Overview collects what a field manager looks at every day.
func (s *Service) Overview() (o Overview, err error) {
	today := Day(time.Now())
	if o.Plans, err = s.Plans("", today, today); err != nil {
		return o, err
	}
	for _, p := range o.Plans {
		if p.Visit != nil {
			o.Done++
		}
		if p.Late() {
			o.Late++
		}
	}
	stores, err := s.Stores("", false)
	if err != nil {
		return o, err
	}
	o.Stores = len(stores)
	for _, x := range stores {
		o.Month += x.Count
		if !x.Store.Located {
			o.NoPlace++
		}
		if x.Late() {
			o.Due = append(o.Due, x)
		}
	}
	sort.SliceStable(o.Due, func(i, j int) bool { return o.Due[i].Due.Before(o.Due[j].Due) })
	err = s.db.View(func(tx *store.Tx) error {
		o.OpenHours = s.rules(tx).OpenHours
		if o.Running, err = s.rows(tx, VisitFilter{State: Running}); err != nil {
			return err
		}
		o.Waiting, err = s.rows(tx, VisitFilter{State: Waiting})
		return err
	})
	for _, r := range o.Running {
		if o.TooLong(r.Visit) {
			o.Forgotten++
		}
	}
	return o, err
}

// TooLong reports whether somebody probably forgot to check out.
func (o Overview) TooLong(v Visit) bool {
	return v.State == Running && time.Since(v.In.At) > time.Duration(o.OpenHours)*time.Hour
}
