package handlers

import (
	"fmt"
	"math"
	"strings"
	"time"

	"zenvosoft.com/merchandiser-attendance-app/internal/domain"
	"zenvosoft.com/merchandiser-attendance-app/internal/platform/fault"
	"zenvosoft.com/merchandiser-attendance-app/internal/platform/web"
)

func (h *handler) notice(c *web.Ctx) error {
	x, err := h.svc.Settings()
	if err != nil {
		return err
	}
	r, ok, err := h.svc.HasRead(c.Actor())
	if err != nil {
		return err
	}
	return c.Render("notice", "Your data", struct {
		S    domain.Settings
		Read bool
		At   time.Time
	}{x, ok, r.At})
}

func (h *handler) noticeRead(c *web.Ctx) error {
	if err := h.svc.MarkRead(c.Actor()); err != nil {
		return err
	}
	return c.Redirect("/today", "ok", "Thank you. You can check in now.")
}

func (h *handler) today(c *web.Ctx) error {
	_, ok, err := h.svc.HasRead(c.Actor())
	if err != nil {
		return err
	}
	if !ok {
		return c.Redirect("/notice", "ok", "Please read this first.")
	}
	now := domain.Day(time.Now())
	plans, err := h.svc.Plans(c.Actor(), now, now)
	if err != nil {
		return err
	}
	running, err := h.svc.Visits(domain.VisitFilter{User: c.Actor(), State: domain.Running})
	if err != nil {
		return err
	}
	done, err := h.svc.Visits(domain.VisitFilter{User: c.Actor(), From: now, To: now})
	if err != nil {
		return err
	}
	stores, err := h.storeOptions()
	if err != nil {
		return err
	}
	return c.Render("today", "My day", struct {
		Plans         []domain.PlanRow
		Running, Done []domain.VisitRow
		F             *web.Form
		Stores        []web.Option
	}{plans, running, done, web.NewForm(nil), stores})
}

// position reads the position that the phone gave when the button was
// pressed. It is rounded to about one metre.
func position(f *web.Form) *domain.Point {
	if f.Bool("without") || f.Get("lat") == "" || f.Get("lon") == "" {
		return nil
	}
	round := func(v float64) float64 { return math.Round(v*1e5) / 1e5 }
	return &domain.Point{
		Lat: round(f.Float("lat", "Latitude", -90, 90, true)),
		Lon: round(f.Float("lon", "Longitude", -180, 180, true)),
		Acc: math.Ceil(f.Float("acc", "Accuracy", 0, 1e7, true)),
	}
}

type stampPage struct {
	F     *web.Form
	Store domain.Store
	Visit *domain.Visit // set for a check-out
	Plan  string
}

func (h *handler) checkInForm(c *web.Ctx) error {
	return h.checkInPage(c, web.NewForm(map[string]string{"store": c.Query("store"), "plan": c.Query("plan")}), false)
}

func (h *handler) checkInPage(c *web.Ctx, f *web.Form, bad bool) error {
	x, err := h.svc.Store(f.ID("store", "Store", true))
	if err != nil {
		if f.Get("store") == "" {
			return fault.Invalid("", "Choose a store first.")
		}
		return err
	}
	d := stampPage{F: f, Store: x, Plan: f.Get("plan")}
	if bad {
		return c.RenderInvalid("stamp", "Check in", d)
	}
	return c.Render("stamp", "Check in", d)
}

func (h *handler) checkIn(c *web.Ctx) error {
	f := c.Form()
	storeID, planID := f.ID("store", "Store", true), f.ID("plan", "Plan", false)
	p, why := position(f), f.Text("why", "Reason", 300, false)
	if f.OK() {
		v, err := h.svc.CheckIn(c.Actor(), storeID, planID, p, why)
		if err == nil {
			return c.Redirect("/today", "ok", "You are checked in since "+v.In.At.Local().Format("15:04")+". "+v.In.ResultText()+".")
		}
		if !f.Absorb(err) {
			return err
		}
	}
	return h.checkInPage(c, f, true)
}

func (h *handler) checkOutForm(c *web.Ctx) error {
	return h.checkOutPage(c, web.NewForm(map[string]string{"break": "0"}), false)
}

func (h *handler) checkOutPage(c *web.Ctx, f *web.Form, bad bool) error {
	r, _, err := h.visible(c)
	if err != nil {
		return err
	}
	if r.Visit.User != c.Actor() {
		return fault.Denied("Only the person can check out. Correct the times instead.")
	}
	if r.Visit.State != domain.Running {
		return fault.Invalid("", "This visit has already ended.")
	}
	d := stampPage{F: f, Store: r.Store, Visit: &r.Visit}
	if bad {
		return c.RenderInvalid("stamp", "Check out", d)
	}
	return c.Render("stamp", "Check out", d)
}

func (h *handler) checkOut(c *web.Ctx) error {
	id, err := c.PathID()
	if err != nil {
		return err
	}
	f := c.Form()
	p, why := position(f), f.Text("why", "Reason", 300, false)
	pause, note := int(f.Int("break", "Break", 0, 600, false)), f.Text("note", "Note", 1000, false)
	if f.OK() {
		v, err := h.svc.CheckOut(c.Actor(), id, p, why, pause, note)
		if err == nil {
			msg := "You are checked out. The visit is confirmed by location."
			if v.State == domain.Waiting {
				msg = "You are checked out. Your field manager will look at this visit."
			}
			return c.Redirect("/today", "ok", msg)
		}
		if !f.Absorb(err) {
			return err
		}
	}
	return h.checkOutPage(c, f, true)
}

func (h *handler) planList(c *web.Ctx) error {
	monday := domain.Monday(day(c, "week", time.Now()))
	list, err := h.svc.Plans(whose(c), monday, monday.AddDate(0, 0, 6))
	if err != nil {
		return err
	}
	names, err := people(c, true)
	if err != nil {
		return err
	}
	return c.Render("plan", "Plan", struct {
		week
		F      *web.Form
		People []web.Option
		Rows   []domain.PlanRow
	}{weekOf(c, monday), web.NewForm(map[string]string{"user": c.Query("user"), "week": web.FormatDate(monday)}), names, list})
}

// week is a week with links to the ones before and after.
type week struct {
	Monday, Sunday time.Time
	Prev, Next     string
}

func weekOf(c *web.Ctx, monday time.Time) week {
	link := func(t time.Time) string {
		q := "?week=" + web.FormatDate(t)
		if u := c.Query("user"); u != "" && strings.Trim(u, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789._-") == "" {
			q += "&user=" + u
		}
		return q
	}
	return week{monday, monday.AddDate(0, 0, 6), link(monday.AddDate(0, 0, -7)), link(monday.AddDate(0, 0, 7))}
}

type planForm struct {
	F              *web.Form
	People, Stores []web.Option
}

func (h *handler) planForm(c *web.Ctx, f *web.Form) (d planForm, err error) {
	d.F = f
	if boss(c) {
		if d.People, err = people(c, false); err != nil {
			return d, err
		}
	}
	d.Stores, err = h.storeOptions()
	return d, err
}

func (h *handler) planNew(c *web.Ctx) error {
	d, err := h.planForm(c, web.NewForm(map[string]string{"day": web.FormatDate(day(c, "day", time.Now())), "store_id": c.Query("store"), "minutes": "60", "weeks": "1"}))
	if err != nil {
		return err
	}
	return c.Render("plan_form", "Plan a visit", d)
}

func (h *handler) planSave(c *web.Ctx) error {
	f := c.Form()
	d, err := h.planForm(c, f)
	if err != nil {
		return err
	}
	p := domain.Plan{
		User: c.Actor(), StoreID: f.ID("store_id", "Store", true), Day: f.Date("day", "Day", true), From: f.Text("from", "Time", 5, false),
		Minutes: int(f.Int("minutes", "Minutes", 0, 1440, false)), Task: f.Text("task", "Task", 500, false),
	}
	if boss(c) {
		p.User = f.Choice("user", "Person", d.People, true)
	}
	if p.From != "" {
		t, err := time.Parse("15:04", p.From)
		if err != nil {
			f.Fail("from", "Time must look like 08:30.")
		}
		p.From = t.Format("15:04")
	}
	weeks := int(f.Int("weeks", "Weeks", 1, 26, true))
	if f.OK() {
		err := h.svc.AddPlan(c.Actor(), p, weeks)
		if err == nil {
			return c.Redirect("/plan?week="+web.FormatDate(domain.Monday(p.Day)), "ok", "Visit planned.")
		}
		if !f.Absorb(err) {
			return err
		}
	}
	return c.RenderInvalid("plan_form", "Plan a visit", d)
}

func (h *handler) planDelete(c *web.Ctx) error {
	return act(c, "Planned visit deleted.", func(id int64) (string, error) {
		user := c.Actor()
		if boss(c) {
			user = ""
		}
		p, err := h.svc.DeletePlan(user, id)
		return "/plan?week=" + web.FormatDate(domain.Monday(p.Day)), err
	})
}

func (h *handler) planMiss(c *web.Ctx) error {
	f := c.Form()
	why := f.Text("why", "Reason", 300, false)
	if !f.OK() {
		return formFault(f)
	}
	return act(c, "Saved.", func(id int64) (string, error) { return "/today", h.svc.MissPlan(c.Actor(), id, why) })
}

var states = []web.Option{
	{Value: domain.Running, Label: "Running"}, {Value: domain.Waiting, Label: "To check"}, {Value: domain.Confirmed, Label: "Confirmed by location"},
	{Value: domain.Accepted, Label: "Accepted"}, {Value: domain.Rejected, Label: "Rejected"},
}

func (h *handler) visitFilter(c *web.Ctx) (domain.VisitFilter, *web.Form) {
	f := web.NewForm(nil)
	for _, k := range []string{"q", "user", "state", "from", "to"} {
		f.Values.Set(k, c.Query(k))
	}
	return domain.VisitFilter{User: whose(c), State: f.Get("state"), Q: f.Get("q"), From: day(c, "from", time.Time{}), To: day(c, "to", time.Time{})}, f
}

func (h *handler) visitList(c *web.Ctx) error {
	filter, f := h.visitFilter(c)
	list, err := h.svc.Visits(filter)
	if err != nil {
		return err
	}
	names, err := people(c, true)
	if err != nil {
		return err
	}
	rows, pager := web.Paginate(c, list, 25)
	return c.Render("visits", "Visits", struct {
		F              *web.Form
		People, States []web.Option
		Rows           []domain.VisitRow
		Pager          web.Pager
		Export         string
	}{f, names, states, rows, pager, "/visits.csv?" + c.R.URL.RawQuery})
}

func visitLine(r domain.VisitRow) []string {
	v := r.Visit
	return []string{
		fmt.Sprint(v.ID), v.User, r.Store.Code, r.Store.Name, web.FormatDateTime(v.In.At), web.FormatDateTime(v.Out.At), fmt.Sprint(v.Break), fmt.Sprint(v.Minutes()),
		v.StateText(), v.In.ResultText(), v.Out.ResultText(), v.In.Why, v.Out.Why, v.Note, v.Comment,
	}
}

var visitHead = []string{"visit", "person", "store", "store name", "in", "out", "break minutes", "minutes", "state", "check-in", "check-out", "reason in", "reason out", "note", "comment"}

func (h *handler) visitCSV(c *web.Ctx) error {
	filter, _ := h.visitFilter(c)
	list, err := h.svc.Visits(filter)
	if err != nil {
		return err
	}
	rows := make([][]string, 0, len(list))
	for _, r := range list {
		rows = append(rows, visitLine(r))
	}
	return c.CSV("visits.csv", visitHead, rows)
}

// visible loads a visit that the user may see.
func (h *handler) visible(c *web.Ctx) (r domain.VisitRow, p *domain.Plan, err error) {
	id, err := c.PathID()
	if err != nil {
		return r, nil, err
	}
	if r, p, err = h.svc.Visit(id); err != nil {
		return r, nil, err
	}
	if r.Visit.User != c.Actor() && !boss(c) {
		return domain.VisitRow{}, nil, fault.Denied("This is the visit of another person.")
	}
	return r, p, nil
}

func (h *handler) visitShow(c *web.Ctx) error {
	r, p, err := h.visible(c)
	if err != nil {
		return err
	}
	x, err := h.svc.Settings()
	if err != nil {
		return err
	}
	// The store may have moved since the check-in, so the distance is new.
	shift, move := 0, false
	if p := r.Visit.In.Position; p != nil {
		shift = int(domain.Metres(p.Lat, p.Lon, r.Store.Lat, r.Store.Lon))
		move = r.Visit.In.Result != domain.AtStore && (!r.Store.Located || shift > 20)
	}
	return c.Render("visit", "Visit "+r.Store.Name, struct {
		domain.VisitRow
		Plan    *domain.Plan
		Own     bool
		Hours   string
		EraseOn time.Time
		Days    int
		Shift   int
		Move    bool
	}{r, p, r.Visit.User == c.Actor(), domain.Hours(r.Visit.Minutes()), r.Visit.In.At.AddDate(0, 0, x.PositionDays), x.PositionDays, shift, move})
}

type timesForm struct {
	F      *web.Form
	Visit  *domain.VisitRow // nil for a new visit
	Stores []web.Option
}

func (h *handler) visitNew(c *web.Ctx) error {
	stores, err := h.storeOptions()
	if err != nil {
		return err
	}
	return c.Render("times_form", "Enter a visit", timesForm{web.NewForm(map[string]string{"break": "0", "store_id": c.Query("store")}), nil, stores})
}

func readTimes(f *web.Form) (in, out time.Time, pause int, why string) {
	return f.DateTime("in", "Start", true), f.DateTime("out", "End", true), int(f.Int("break", "Break", 0, 600, false)), f.Text("why", "Reason", 300, true)
}

func (h *handler) visitAdd(c *web.Ctx) error {
	f := c.Form()
	storeID := f.ID("store_id", "Store", true)
	in, out, pause, why := readTimes(f)
	if f.OK() {
		v, err := h.svc.AddVisit(c.Actor(), storeID, in, out, pause, why)
		if err == nil {
			return c.Redirect(visitPath(v.ID), "ok", "Visit entered. Your field manager will look at it.")
		}
		if !f.Absorb(err) {
			return err
		}
	}
	stores, err := h.storeOptions()
	if err != nil {
		return err
	}
	return c.RenderInvalid("times_form", "Enter a visit", timesForm{f, nil, stores})
}

func (h *handler) correctForm(c *web.Ctx) error {
	r, _, err := h.visible(c)
	if err != nil {
		return err
	}
	f := web.NewForm(map[string]string{"in": web.FormatDateTime(r.Visit.In.At), "out": web.FormatDateTime(r.Visit.Out.At), "break": fmt.Sprint(r.Visit.Break)})
	return c.Render("times_form", "Correct the times", timesForm{f, &r, nil})
}

func (h *handler) correct(c *web.Ctx) error {
	r, _, err := h.visible(c)
	if err != nil {
		return err
	}
	f := c.Form()
	in, out, pause, why := readTimes(f)
	if f.OK() {
		err := h.svc.Correct(c.Actor(), boss(c), r.Visit.ID, in, out, pause, why)
		if err == nil {
			return c.Redirect(visitPath(r.Visit.ID), "ok", "Times corrected.")
		}
		if !f.Absorb(err) {
			return err
		}
	}
	return c.RenderInvalid("times_form", "Correct the times", timesForm{f, &r, nil})
}

func (h *handler) decide(c *web.Ctx) error {
	f := c.Form()
	comment := f.Text("comment", "Comment", 500, false)
	yes := f.Get("decision") == "yes"
	if !yes && f.Get("decision") != "no" {
		f.Fail("decision", "Choose accept or reject.")
	}
	if !f.OK() {
		return formFault(f)
	}
	return act(c, "Decision saved.", func(id int64) (string, error) {
		return visitPath(id), h.svc.Decide(c.Actor(), id, yes, comment)
	})
}

func (h *handler) place(c *web.Ctx) error {
	return act(c, "The store is now at this position.", func(id int64) (string, error) {
		storeID, err := h.svc.PlaceFromVisit(c.Actor(), id)
		return fmt.Sprintf("/stores/%d", storeID), err
	})
}

func (h *handler) visitErase(c *web.Ctx) error {
	return act(c, "Visit erased.", func(id int64) (string, error) { return "/visits", h.svc.EraseVisit(c.Actor(), id) })
}

func (h *handler) times(c *web.Ctx) error {
	monday := domain.Monday(day(c, "week", time.Now()))
	list, err := h.svc.Week(whose(c), monday)
	if err != nil {
		return err
	}
	names, err := people(c, true)
	if err != nil {
		return err
	}
	x, err := h.svc.Settings()
	if err != nil {
		return err
	}
	return c.Render("times", "Working time", struct {
		week
		F      *web.Form
		People []web.Option
		List   []domain.PersonTime
		S      domain.Settings
	}{weekOf(c, monday), web.NewForm(map[string]string{"user": c.Query("user"), "week": web.FormatDate(monday)}), names, list, x})
}

func (h *handler) timesCSV(c *web.Ctx) error {
	monday := domain.Monday(day(c, "week", time.Now()))
	list, err := h.svc.Week(whose(c), monday)
	if err != nil {
		return err
	}
	var rows [][]string
	for _, p := range list {
		for _, d := range p.Days {
			rows = append(rows, []string{d.User, web.FormatDate(d.Day), d.Start.Local().Format("15:04"), d.End.Local().Format("15:04"), fmt.Sprint(d.Visits), fmt.Sprint(d.Store), fmt.Sprint(d.Between), fmt.Sprint(d.Break), fmt.Sprint(d.Work), strings.Join(d.Alerts, "; ")})
		}
	}
	return c.CSV("working-time-"+web.FormatDate(monday)+".csv", []string{"person", "day", "first check-in", "last check-out", "visits", "minutes in stores", "minutes between", "break minutes", "work minutes", "notes"}, rows)
}

func (h *handler) me(c *web.Ctx) error {
	list, err := h.svc.Visits(domain.VisitFilter{User: c.Actor()})
	if err != nil {
		return err
	}
	x, err := h.svc.Settings()
	if err != nil {
		return err
	}
	r, ok, err := h.svc.HasRead(c.Actor())
	if err != nil {
		return err
	}
	positions := 0
	for _, v := range list {
		if v.Visit.In.Position != nil {
			positions++
		}
		if v.Visit.Out.Position != nil {
			positions++
		}
	}
	total := len(list)
	rows, pager := web.Paginate(c, list, 25)
	return c.Render("me", "My data", struct {
		S                 domain.Settings
		Read              bool
		At                time.Time
		Positions, Visits int
		Rows              []domain.VisitRow
		Pager             web.Pager
	}{x, ok, r.At, positions, total, rows, pager})
}

func (h *handler) meCSV(c *web.Ctx) error {
	list, err := h.svc.Visits(domain.VisitFilter{User: c.Actor()})
	if err != nil {
		return err
	}
	point := func(s domain.Stamp) []string {
		if s.Position == nil {
			return []string{"", "", "", ""}
		}
		return []string{fmt.Sprint(s.Position.Lat), fmt.Sprint(s.Position.Lon), fmt.Sprint(s.Position.Acc), fmt.Sprint(s.Distance)}
	}
	rows := make([][]string, 0, len(list))
	for _, r := range list {
		changes := make([]string, 0, len(r.Visit.Changes))
		for _, x := range r.Visit.Changes {
			changes = append(changes, fmt.Sprintf("%s %s: %s (%s)", web.FormatDateTime(x.At), x.By, x.What, x.Why))
		}
		row := append(visitLine(r), point(r.Visit.In)...)
		row = append(row, point(r.Visit.Out)...)
		rows = append(rows, append(row, strings.Join(changes, "; ")))
	}
	head := append(append([]string{}, visitHead...), "in latitude", "in longitude", "in accuracy m", "in distance m", "out latitude", "out longitude", "out accuracy m", "out distance m", "corrections")
	return c.CSV("my-data.csv", head, rows)
}
