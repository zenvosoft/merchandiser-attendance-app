package handlers

import (
	"fmt"

	"zenvosoft.com/merchandiser-attendance-app/internal/domain"
	"zenvosoft.com/merchandiser-attendance-app/internal/platform/web"
)

func (h *handler) storeList(c *web.Ctx) error {
	list, err := h.svc.Stores(c.Query("q"), c.Query("all") != "")
	if err != nil {
		return err
	}
	rows, pager := web.Paginate(c, list, 50)
	return c.Render("stores", "Stores", struct {
		Q, All string
		Rows   []domain.StoreRow
		Pager  web.Pager
	}{c.Query("q"), c.Query("all"), rows, pager})
}

func (h *handler) storeShow(c *web.Ctx) error {
	id, err := c.PathID()
	if err != nil {
		return err
	}
	x, err := h.svc.Store(id)
	if err != nil {
		return err
	}
	list, err := h.svc.Visits(domain.VisitFilter{StoreID: id})
	if err != nil {
		return err
	}
	// Viewers see that somebody was there, but not who.
	rows, pager := web.Paginate(c, list, 25)
	return c.Render("store", x.Name, struct {
		Store domain.Store
		Rows  []domain.VisitRow
		Pager web.Pager
		Me    string
	}{x, rows, pager, c.Actor()})
}

type storeForm struct {
	F    *web.Form
	New  bool
	Back string
}

func (h *handler) storeNew(c *web.Ctx) error {
	return c.Render("store_form", "New store", storeForm{web.NewForm(map[string]string{"radius": "150", "every": "0"}), true, "/stores"})
}

func (h *handler) storeEdit(c *web.Ctx) error {
	id, err := c.PathID()
	if err != nil {
		return err
	}
	x, err := h.svc.Store(id)
	if err != nil {
		return err
	}
	f := web.NewForm(map[string]string{"code": x.Code, "name": x.Name, "address": x.Address, "radius": fmt.Sprint(x.Radius), "every": fmt.Sprint(x.Every), "active": web.Checked(x.Active)})
	if x.Located {
		f.Values.Set("lat", fmt.Sprint(x.Lat))
		f.Values.Set("lon", fmt.Sprint(x.Lon))
	}
	return c.Render("store_form", "Edit store", storeForm{f, false, fmt.Sprintf("/stores/%d", id)})
}

func (h *handler) storeSave(c *web.Ctx) error {
	d, title := storeForm{F: c.Form(), New: true, Back: "/stores"}, "New store"
	x := domain.Store{Active: true}
	if c.R.PathValue("id") != "" {
		id, err := c.PathID()
		if err != nil {
			return err
		}
		x.ID, x.Active = id, d.F.Bool("active")
		d.New, d.Back, title = false, fmt.Sprintf("/stores/%d", id), "Edit store"
	}
	f := d.F
	x.Code, x.Name, x.Address = f.Text("code", "Code", 20, true), f.Text("name", "Name", 120, true), f.Text("address", "Address", 200, false)
	x.Radius, x.Every = int(f.Int("radius", "Radius", 20, 5000, true)), int(f.Int("every", "Days between visits", 0, 365, false))
	if f.Get("lat") != "" || f.Get("lon") != "" {
		x.Located = true
		x.Lat, x.Lon = f.Float("lat", "Latitude", -90, 90, true), f.Float("lon", "Longitude", -180, 180, true)
	}
	if f.OK() {
		id, err := h.svc.SaveStore(c.Actor(), x)
		if err == nil {
			return c.Redirect(fmt.Sprintf("/stores/%d", id), "ok", "Store saved.")
		}
		if !f.Absorb(err) {
			return err
		}
	}
	return c.RenderInvalid("store_form", title, d)
}

func (h *handler) importForm(c *web.Ctx) error {
	return c.Render("import", "Import stores", web.NewForm(nil))
}

func (h *handler) importSave(c *web.Ctx) error {
	f := c.Form()
	text := f.Text("text", "List", 1000000, true)
	if f.OK() {
		added, changed, err := h.svc.ImportStores(c.Actor(), text)
		if err == nil {
			return c.Redirect("/stores", "ok", fmt.Sprintf("%d stores added, %d changed.", added, changed))
		}
		if !f.Absorb(err) {
			return err
		}
	}
	return c.RenderInvalid("import", "Import stores", f)
}
