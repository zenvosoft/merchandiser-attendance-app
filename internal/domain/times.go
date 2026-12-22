package domain

import (
	"fmt"
	"slices"
	"sort"
	"time"
)

// DayTime is the working time of one person on one day.
type DayTime struct {
	User    string
	Day     time.Time
	Visits  int
	Start   time.Time
	End     time.Time
	Store   int // minutes in stores, without breaks
	Between int // minutes between two visits, mostly the way
	Break   int
	Work    int
	Open    bool // a visit still waits for a decision
	Alerts  []string
}

// WorkDays adds up the visits of each person and day. The working time goes
// from the first check-in to the last check-out, without the breaks.
func WorkDays(list []Visit, x Settings) (out []DayTime) {
	type key struct {
		user string
		day  time.Time
	}
	groups := map[key][]Visit{}
	for _, v := range list {
		if v.Counts() {
			k := key{v.User, Day(v.In.At)}
			groups[k] = append(groups[k], v)
		}
	}
	for k, part := range groups {
		slices.SortFunc(part, func(a, b Visit) int { return a.In.At.Compare(b.In.At) })
		d := DayTime{User: k.user, Day: k.day, Visits: len(part), Start: part[0].In.At}
		for _, v := range part {
			if !d.End.IsZero() && v.In.At.After(d.End) {
				d.Between += int(v.In.At.Sub(d.End).Minutes())
			}
			if v.Out.At.After(d.End) {
				d.End = v.Out.At
			}
			d.Store += v.Minutes()
			d.Break += v.Break
			d.Open = d.Open || v.State == Waiting
		}
		d.Work = int(d.End.Sub(d.Start).Minutes()) - d.Break
		if float64(d.Work) > x.LongDay*60 {
			d.Alerts = append(d.Alerts, "More than "+Hours(int(x.LongDay*60))+" hours of work")
		}
		if x.BreakMinutes > 0 && float64(d.Work) > x.BreakAfter*60 && d.Break < x.BreakMinutes {
			d.Alerts = append(d.Alerts, fmt.Sprintf("Less than %d minutes of break", x.BreakMinutes))
		}
		out = append(out, d)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].User != out[j].User {
			return out[i].User < out[j].User
		}
		return out[i].Day.Before(out[j].Day)
	})
	return out
}

// The methods below write the times for people.

// StoreText is the time in stores.
func (d DayTime) StoreText() string { return Hours(d.Store) }

// BetweenText is the time between stores.
func (d DayTime) BetweenText() string { return Hours(d.Between) }

// BreakText is the time of breaks.
func (d DayTime) BreakText() string { return Hours(d.Break) }

// WorkText is the working time.
func (d DayTime) WorkText() string { return Hours(d.Work) }

// StoreText is the time in stores in the week.
func (p PersonTime) StoreText() string { return Hours(p.Store) }

// BetweenText is the time between stores in the week.
func (p PersonTime) BetweenText() string { return Hours(p.Between) }

// WorkText is the working time of the week.
func (p PersonTime) WorkText() string { return Hours(p.Work) }

// PersonTime is the week of one person.
type PersonTime struct {
	User                         string
	Days                         []DayTime
	Visits, Store, Between, Work int
	Planned, Kept                int // planned visits, and how many were done
}

// Week returns the working time from Monday to Sunday.
func (s *Service) Week(user string, monday time.Time) (out []PersonTime, err error) {
	sunday := monday.AddDate(0, 0, 6)
	rows, err := s.Visits(VisitFilter{User: user, From: monday, To: sunday})
	if err != nil {
		return nil, err
	}
	x, err := s.Settings()
	if err != nil {
		return nil, err
	}
	plans, err := s.Plans(user, monday, sunday)
	if err != nil {
		return nil, err
	}
	at := map[string]int{}
	person := func(name string) *PersonTime {
		if _, ok := at[name]; !ok {
			at[name] = len(out)
			out = append(out, PersonTime{User: name})
		}
		return &out[at[name]]
	}
	var list []Visit
	for _, r := range rows {
		list = append(list, r.Visit)
	}
	for _, d := range WorkDays(list, x) {
		p := person(d.User)
		p.Days = append(p.Days, d)
		p.Visits += d.Visits
		p.Store += d.Store
		p.Between += d.Between
		p.Work += d.Work
	}
	for _, r := range plans {
		p := person(r.Plan.User)
		p.Planned++
		if r.Visit != nil {
			p.Kept++
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].User < out[j].User })
	return out, nil
}
