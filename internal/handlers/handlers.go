// Package handlers connects HTTP routes to the attendance service.
package handlers

import (
	"fmt"
	"math"
	"net/http"
	"sort"
	"strings"
	"time"

	"zenvosoft.com/merchandiser-attendance-app/internal/domain"
	"zenvosoft.com/merchandiser-attendance-app/internal/platform/auth"
	"zenvosoft.com/merchandiser-attendance-app/internal/platform/fault"
	"zenvosoft.com/merchandiser-attendance-app/internal/platform/web"
)

type handler struct{ svc *domain.Service }

// Register adds every route of the application.
func Register(app *web.App, svc *domain.Service) {
	h := &handler{svc}

	app.Page("GET /dashboard", auth.Viewer, h.overview)
	app.Page("GET /notice", auth.Operator, h.notice)
	app.Page("POST /notice", auth.Operator, h.noticeRead)
	app.Page("GET /today", auth.Operator, h.today)
	app.Page("GET /checkin", auth.Operator, h.checkInForm)
	app.Page("POST /checkin", auth.Operator, h.checkIn)
	app.Page("GET /visits/{id}/checkout", auth.Operator, h.checkOutForm)
	app.Page("POST /visits/{id}/checkout", auth.Operator, h.checkOut)

	app.Page("GET /plan", auth.Operator, h.planList)
	app.Page("GET /plan/new", auth.Operator, h.planNew)
	app.Page("POST /plan/new", auth.Operator, h.planSave)
	app.Page("POST /plan/{id}/delete", auth.Operator, h.planDelete)
	app.Page("POST /plan/{id}/miss", auth.Operator, h.planMiss)

	app.Page("GET /visits", auth.Operator, h.visitList)
	app.Page("GET /visits.csv", auth.Supervisor, h.visitCSV)
	app.Page("GET /visits/new", auth.Operator, h.visitNew)
	app.Page("POST /visits/new", auth.Operator, h.visitAdd)
	app.Page("GET /visits/{id}", auth.Operator, h.visitShow)
	app.Page("GET /visits/{id}/correct", auth.Operator, h.correctForm)
	app.Page("POST /visits/{id}/correct", auth.Operator, h.correct)
	app.Page("POST /visits/{id}/decide", auth.Supervisor, h.decide)
	app.Page("POST /visits/{id}/place", auth.Supervisor, h.place)
	app.Page("POST /visits/{id}/erase", auth.Supervisor, h.visitErase)

	app.Page("GET /times", auth.Operator, h.times)
	app.Page("GET /times.csv", auth.Operator, h.timesCSV)
	app.Page("GET /me", auth.Operator, h.me)
	app.Page("GET /me.csv", auth.Operator, h.meCSV)

	app.Page("GET /stores", auth.Viewer, h.storeList)
	app.Page("GET /stores/new", auth.Supervisor, h.storeNew)
	app.Page("POST /stores/new", auth.Supervisor, h.storeSave)
	app.Page("GET /stores/import", auth.Supervisor, h.importForm)
	app.Page("POST /stores/import", auth.Supervisor, h.importSave)
	app.Page("GET /stores/{id}", auth.Viewer, h.storeShow)
	app.Page("GET /stores/{id}/edit", auth.Supervisor, h.storeEdit)
	app.Page("POST /stores/{id}/edit", auth.Supervisor, h.storeSave)

	app.Page("GET /settings", auth.Supervisor, h.settingsForm)
	app.Page("POST /settings", auth.Supervisor, h.settingsSave)
	app.Page("POST /settings/erase", auth.Supervisor, h.erasePerson)

	app.API("GET /api/v1/stores", auth.Viewer, h.apiStores)
	app.API("POST /api/v1/stores", auth.Supervisor, h.apiStoreSave)
	app.API("GET /api/v1/visits", auth.Supervisor, h.apiVisits)
	app.API("GET /api/v1/times", auth.Supervisor, h.apiTimes)
}

func formFault(f *web.Form) error {
	msgs := make([]string, 0, len(f.Errors))
	for _, m := range f.Errors {
		msgs = append(msgs, m)
	}
	sort.Strings(msgs)
	return fault.Invalid("", "%s", strings.Join(msgs, " "))
}

func visitPath(id int64) string { return fmt.Sprintf("/visits/%d", id) }

// act runs an action of a small form and goes to the page that do returns.
func act(c *web.Ctx, message string, do func(id int64) (string, error)) error {
	id, err := c.PathID()
	if err != nil {
		return err
	}
	to, err := do(id)
	if err != nil {
		return err
	}
	return c.Redirect(to, "ok", message)
}

// boss reports whether the user may see the data of other people.
func boss(c *web.Ctx) bool { return c.User.Can(auth.Supervisor) }

// whose is the person whose data a page shows: everybody for a manager, only
// oneself for a merchandiser.
func whose(c *web.Ctx) string {
	if boss(c) {
		return c.Query("user")
	}
	return c.Actor()
}

// people lists the users. Without all, only those who can check in now.
func people(c *web.Ctx, all bool) ([]web.Option, error) {
	list, err := c.App.Auth.Users()
	var out []web.Option
	for _, u := range list {
		if all || (u.Active && u.Can(auth.Operator)) {
			label := u.Username
			if u.Name != "" {
				label = u.Name + " (" + u.Username + ")"
			}
			out = append(out, web.Option{Value: u.Username, Label: label})
		}
	}
	return out, err
}

func (h *handler) storeOptions() ([]web.Option, error) {
	list, err := h.svc.Stores("", false)
	out := make([]web.Option, 0, len(list))
	for _, x := range list {
		out = append(out, web.Option{Value: web.IDString(x.Store.ID), Label: x.Store.Name + " (" + x.Store.Code + ")"})
	}
	return out, err
}

// day reads a date from the address, or returns the fallback.
func day(c *web.Ctx, name string, fallback time.Time) time.Time {
	if t, err := time.ParseInLocation("2006-01-02", c.Query(name), time.Local); err == nil {
		return t
	}
	return fallback
}

func (h *handler) overview(c *web.Ctx) error {
	o, err := h.svc.Overview()
	if err != nil {
		return err
	}
	return c.Render("overview", "Overview", o)
}

func (h *handler) settingsPage(c *web.Ctx, f *web.Form, bad bool) error {
	names, err := people(c, true)
	if err != nil {
		return err
	}
	d := struct {
		F, E   *web.Form
		People []web.Option
	}{f, web.NewForm(nil), names}
	if bad {
		return c.RenderInvalid("settings", "Settings", d)
	}
	return c.Render("settings", "Settings", d)
}

func (h *handler) settingsForm(c *web.Ctx) error {
	x, err := h.svc.Settings()
	if err != nil {
		return err
	}
	return h.settingsPage(c, web.NewForm(map[string]string{
		"owner": x.Owner, "notice": x.Notice, "position_days": fmt.Sprint(x.PositionDays), "visit_days": fmt.Sprint(x.VisitDays),
		"max_accuracy": fmt.Sprint(x.MaxAccuracy), "open_hours": fmt.Sprint(x.OpenHours), "long_day": web.FormatFloat(x.LongDay),
		"break_after": web.FormatFloat(x.BreakAfter), "break_minutes": fmt.Sprint(x.BreakMinutes),
	}), false)
}

func (h *handler) settingsSave(c *web.Ctx) error {
	f := c.Form()
	x := domain.Settings{
		Owner: f.Text("owner", "Responsible", 300, true), Notice: f.Text("notice", "Information", 4000, true),
		PositionDays: int(f.Int("position_days", "Days to keep positions", 1, 365, true)),
		VisitDays:    int(f.Int("visit_days", "Days to keep visits", 1, 4000, true)),
		MaxAccuracy:  int(f.Int("max_accuracy", "Accuracy", 20, 2000, true)),
		OpenHours:    int(f.Int("open_hours", "Hours of an open visit", 1, 24, true)),
		LongDay:      f.Float("long_day", "Hours of a long day", 1, 24, true),
		BreakAfter:   f.Float("break_after", "Hours before a break", 0, 24, true),
		BreakMinutes: int(f.Int("break_minutes", "Minutes of break", 0, 240, true)),
	}
	if f.OK() {
		err := h.svc.SaveSettings(c.Actor(), x)
		if err == nil {
			_, err = h.svc.EraseOld(time.Now()) // shorter times work at once
		}
		if err == nil {
			return c.Redirect("/settings", "ok", "Settings saved.")
		}
		if !f.Absorb(err) {
			return err
		}
	}
	return h.settingsPage(c, f, true)
}

func (h *handler) erasePerson(c *web.Ctx) error {
	f := c.Form()
	names, err := people(c, true)
	if err != nil {
		return err
	}
	user, until := f.Choice("user", "Person", names, true), f.Date("until", "Up to", true)
	if !f.OK() {
		return formFault(f)
	}
	n, err := h.svc.ErasePerson(c.Actor(), user, until)
	if err != nil {
		return err
	}
	return c.Redirect("/settings", "ok", fmt.Sprintf("%d records erased.", n))
}

type apiStore struct {
	Code    string   `json:"code"`
	Name    string   `json:"name"`
	Address string   `json:"address"`
	Lat     *float64 `json:"lat"`
	Lon     *float64 `json:"lon"`
	Radius  int      `json:"radius_m"`
	Every   int      `json:"visit_every_days"`
	Last    string   `json:"last_visit"`
	Late    bool     `json:"overdue"`
}

func (h *handler) apiStores(c *web.Ctx) error {
	list, err := h.svc.Stores(c.Query("q"), false)
	if err != nil {
		return err
	}
	out := make([]apiStore, 0, len(list))
	for _, r := range list {
		x := apiStore{Code: r.Store.Code, Name: r.Store.Name, Address: r.Store.Address, Radius: r.Store.Radius, Every: r.Store.Every, Last: web.FormatDate(r.Last), Late: r.Late()}
		if r.Store.Located {
			x.Lat, x.Lon = &r.Store.Lat, &r.Store.Lon
		}
		out = append(out, x)
	}
	return c.JSON(http.StatusOK, out)
}

func (h *handler) apiStoreSave(c *web.Ctx) error {
	in := struct {
		Code    string   `json:"code"`
		Name    string   `json:"name"`
		Address string   `json:"address"`
		Lat     *float64 `json:"lat"`
		Lon     *float64 `json:"lon"`
		Radius  int      `json:"radius_m"`
		Every   int      `json:"visit_every_days"`
	}{Radius: 150}
	if err := c.ReadJSON(&in); err != nil {
		return err
	}
	in.Code, in.Name = strings.TrimSpace(in.Code), strings.TrimSpace(in.Name)
	switch {
	case in.Code == "" || len(in.Code) > 20 || in.Name == "" || len(in.Name) > 120 || len(in.Address) > 200:
		return fault.Invalid("code", "A store needs a code of at most 20 and a name of at most 120 characters.")
	case (in.Lat == nil) != (in.Lon == nil):
		return fault.Invalid("lat", "Send lat and lon together.")
	case in.Every < 0 || in.Every > 365:
		return fault.Invalid("visit_every_days", "visit_every_days must be between 0 and 365.")
	}
	x := domain.Store{Code: in.Code, Name: in.Name, Address: strings.TrimSpace(in.Address), Radius: in.Radius, Every: in.Every, Active: true}
	if in.Lat != nil {
		x.Located, x.Lat, x.Lon = true, *in.Lat, *in.Lon
	}
	list, err := h.svc.Stores("", true)
	if err != nil {
		return err
	}
	status := http.StatusCreated
	for _, r := range list {
		if strings.EqualFold(r.Store.Code, x.Code) {
			x.Meta, x.Active, status = r.Store.Meta, r.Store.Active, http.StatusOK
		}
	}
	id, err := h.svc.SaveStore(c.Actor(), x)
	if err != nil {
		return err
	}
	return c.JSON(status, map[string]any{"id": id, "code": x.Code})
}

func (h *handler) apiVisits(c *web.Ctx) error {
	today := domain.Day(time.Now())
	list, err := h.svc.Visits(domain.VisitFilter{From: day(c, "from", today.AddDate(0, 0, -7)), To: day(c, "to", today), State: c.Query("state"), User: c.Query("user")})
	if err != nil {
		return err
	}
	type visit struct {
		ID      int64  `json:"id"`
		User    string `json:"user"`
		Store   string `json:"store"`
		In      string `json:"in"`
		Out     string `json:"out"`
		Break   int    `json:"break_minutes"`
		Minutes int    `json:"minutes"`
		State   string `json:"state"`
		InAt    string `json:"in_location"`
		OutAt   string `json:"out_location"`
	}
	out := make([]visit, 0, len(list))
	for _, r := range list {
		v := r.Visit
		out = append(out, visit{v.ID, v.User, r.Store.Code, web.FormatDateTime(v.In.At), web.FormatDateTime(v.Out.At), v.Break, v.Minutes(), v.State, v.In.Result, v.Out.Result})
	}
	return c.JSON(http.StatusOK, out)
}

func hours(minutes int) float64 { return math.Round(float64(minutes)/60*100) / 100 }

func (h *handler) apiTimes(c *web.Ctx) error {
	monday := domain.Monday(day(c, "week", time.Now()))
	list, err := h.svc.Week(c.Query("user"), monday)
	if err != nil {
		return err
	}
	type person struct {
		User    string  `json:"user"`
		Visits  int     `json:"visits"`
		Hours   float64 `json:"hours"`
		Stores  float64 `json:"hours_in_stores"`
		Planned int     `json:"planned"`
		Kept    int     `json:"planned_done"`
	}
	out := make([]person, 0, len(list))
	for _, p := range list {
		out = append(out, person{p.User, p.Visits, hours(p.Work), hours(p.Store), p.Planned, p.Kept})
	}
	return c.JSON(http.StatusOK, map[string]any{"week": web.FormatDate(monday), "people": out})
}
