// Package domain holds stores, plans and visits, and the rules that confirm a
// visit by its location.
package domain

import (
	"fmt"
	"math"
	"strings"
	"time"

	"zenvosoft.com/merchandiser-attendance-app/internal/platform/store"
)

// Settings are the rules of the team. Working-time law differs by country, so
// every limit can be changed.
type Settings struct {
	store.Meta
	Owner        string  `json:"owner"`         // who is responsible for the data, with a contact
	Notice       string  `json:"notice"`        // text that every person confirms to have read
	NoticeNo     int     `json:"notice_no"`     // goes up when the text changes
	PositionDays int     `json:"position_days"` // positions are erased after this many days
	VisitDays    int     `json:"visit_days"`    // visits are erased after this many days
	MaxAccuracy  int     `json:"max_accuracy"`  // metres; worse positions decide nothing
	OpenHours    int     `json:"open_hours"`    // a longer open visit was probably forgotten
	LongDay      float64 `json:"long_day"`      // hours of work a day
	BreakAfter   float64 `json:"break_after"`   // hours of work
	BreakMinutes int     `json:"break_minutes"` // that need a break of this length
}

// DefaultNotice is the text before somebody writes a better one.
const DefaultNotice = "When you press the button to check in or out, this page asks your phone for its position once. " +
	"The position is compared with the place of the store. It is not read at any other time, not on the way and not after work. " +
	"Your field manager sees the times, the distance and the position. You can check in without a position if you write why."

func defaults() Settings {
	return Settings{Notice: DefaultNotice, NoticeNo: 1, PositionDays: 30, VisitDays: 730, MaxAccuracy: 150, OpenHours: 12, LongDay: 10, BreakAfter: 6, BreakMinutes: 30}
}

// Read records that somebody has read the notice.
type Read struct {
	store.Meta
	User     string    `json:"user"`
	NoticeNo int       `json:"notice_no"`
	At       time.Time `json:"at"`
}

// Store is a place that merchandisers visit.
type Store struct {
	store.Meta
	Code    string  `json:"code"`
	Name    string  `json:"name"`
	Address string  `json:"address"`
	Located bool    `json:"located"`
	Lat     float64 `json:"lat"`
	Lon     float64 `json:"lon"`
	Radius  int     `json:"radius"` // metres around the point that belong to the store
	Every   int     `json:"every"`  // a visit is due after this many days, 0 = no rule
	Active  bool    `json:"active"`
}

// Plan is a visit that somebody should do.
type Plan struct {
	store.Meta
	User    string    `json:"user"`
	StoreID int64     `json:"store_id"`
	Day     time.Time `json:"day"`
	From    string    `json:"from"` // 08:30 or empty
	Minutes int       `json:"minutes"`
	Task    string    `json:"task"`
	Missed  string    `json:"missed"` // why the visit was not possible
}

// Point is a position with its accuracy in metres, as the phone reports it.
type Point struct {
	Lat float64 `json:"lat"`
	Lon float64 `json:"lon"`
	Acc float64 `json:"acc"`
}

// Results of comparing a position with a store.
const (
	AtStore  = "store"
	Away     = "away"
	Vague    = "vague"    // the position was not precise enough
	Missing  = "missing"  // no position was given
	NoTarget = "notarget" // the store has no position
	Typed    = "typed"    // the time was entered by hand
)

// Stamp is one check-in or check-out.
type Stamp struct {
	At       time.Time `json:"at"`
	Result   string    `json:"result"`
	Position *Point    `json:"position,omitempty"` // erased after some days
	Distance int       `json:"distance"`           // metres, erased with the position
	Why      string    `json:"why"`
}

// ResultText is the result for people.
func (s Stamp) ResultText() string {
	switch s.Result {
	case AtStore:
		return "At the store"
	case Away:
		return "Not at the store"
	case Vague:
		return "Position not precise"
	case Missing:
		return "No position"
	case NoTarget:
		return "Store has no position"
	case Typed:
		return "Entered by hand"
	}
	return ""
}

// ResultKind is the colour of the result.
func (s Stamp) ResultKind() string {
	switch s.Result {
	case AtStore:
		return "good"
	case Away:
		return "bad"
	}
	return "warn"
}

// States of a visit.
const (
	Running   = "running"
	Confirmed = "confirmed" // by location
	Waiting   = "waiting"   // a field manager has to look at it
	Accepted  = "accepted"  // by a field manager
	Rejected  = "rejected"
)

// Change is a correction. It is part of the visit, so it is erased with it.
type Change struct {
	At   time.Time `json:"at"`
	By   string    `json:"by"`
	What string    `json:"what"`
	Why  string    `json:"why"`
}

// Visit is the attendance of one person at one store.
type Visit struct {
	store.Meta
	User    string   `json:"user"`
	StoreID int64    `json:"store_id"`
	PlanID  int64    `json:"plan_id"`
	In      Stamp    `json:"in"`
	Out     Stamp    `json:"out"`
	Break   int      `json:"break"` // minutes without work
	Note    string   `json:"note"`
	State   string   `json:"state"`
	Decided string   `json:"decided"` // who decided
	Comment string   `json:"comment"`
	Changes []Change `json:"changes"`
}

// StateText is the state for people.
func (v Visit) StateText() string {
	return map[string]string{Running: "Running", Confirmed: "Confirmed by location", Waiting: "To check", Accepted: "Accepted", Rejected: "Rejected"}[v.State]
}

// StateKind is the colour of the state.
func (v Visit) StateKind() string {
	return map[string]string{Running: "info", Confirmed: "good", Waiting: "warn", Accepted: "good", Rejected: "bad"}[v.State]
}

// Minutes is the time at the store without the break.
func (v Visit) Minutes() int {
	if v.Out.At.IsZero() {
		return 0
	}
	return max(0, int(v.Out.At.Sub(v.In.At).Minutes())-v.Break)
}

// Counts reports whether the visit is part of the working time.
func (v Visit) Counts() bool { return v.State != Running && v.State != Rejected }

// Metres is the distance between two points on the earth, by the haversine
// formula with a radius of 6,371 km.
func Metres(lat1, lon1, lat2, lon2 float64) float64 {
	rad := func(d float64) float64 { return d * math.Pi / 180 }
	a := math.Pow(math.Sin(rad(lat2-lat1)/2), 2) + math.Cos(rad(lat1))*math.Cos(rad(lat2))*math.Pow(math.Sin(rad(lon2-lon1)/2), 2)
	return 2 * 6371000 * math.Asin(math.Min(1, math.Sqrt(a)))
}

// Judge compares a position with a store. The accuracy counts in favour of
// the person: somebody is away only when the whole circle of the position is
// outside the circle of the store.
func Judge(p *Point, x Store, maxAccuracy int) (result string, distance int) {
	switch {
	case p == nil:
		return Missing, 0
	case !x.Located:
		return NoTarget, 0
	}
	d := Metres(p.Lat, p.Lon, x.Lat, x.Lon)
	distance = int(math.Round(d))
	switch {
	case p.Acc > float64(maxAccuracy):
		return Vague, distance
	case d > float64(x.Radius)+p.Acc:
		return Away, distance
	}
	return AtStore, distance
}

// Day is the start of a day in local time.
func Day(t time.Time) time.Time {
	y, m, d := t.Local().Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.Local)
}

// Monday is the first day of the week.
func Monday(t time.Time) time.Time {
	d := Day(t)
	return d.AddDate(0, 0, -(int(d.Weekday())+6)%7)
}

// Hours writes minutes as 7:45.
func Hours(minutes int) string {
	sign := ""
	if minutes < 0 {
		sign, minutes = "-", -minutes
	}
	return fmt.Sprintf("%s%d:%02d", sign, minutes/60, minutes%60)
}

func same(a, b string) bool { return strings.EqualFold(strings.TrimSpace(a), strings.TrimSpace(b)) }

func has(q string, fields ...string) bool {
	all := strings.ToLower(strings.Join(fields, " "))
	for _, w := range strings.Fields(strings.ToLower(q)) {
		if !strings.Contains(all, w) {
			return false
		}
	}
	return true
}

func plural(n int, word string) string {
	if n == 1 {
		return "1 " + word
	}
	return fmt.Sprintf("%d %ss", n, word)
}
