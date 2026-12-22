// Command merchandiser-attendance-app confirms store visits by location: a
// merchandiser checks in and out at the store, and a field manager looks at
// the visits that could not be confirmed.
package main

import (
	"log"

	"zenvosoft.com/merchandiser-attendance-app/internal/domain"
	"zenvosoft.com/merchandiser-attendance-app/internal/handlers"
	"zenvosoft.com/merchandiser-attendance-app/internal/platform/auth"
	"zenvosoft.com/merchandiser-attendance-app/internal/platform/web"
	"zenvosoft.com/merchandiser-attendance-app/ui"
)

func main() {
	app, err := web.New(web.Config{
		Name:    "Merchandiser Attendance App",
		Tagline: "Store visits, confirmed by location",
		Accent:  "#0f766e",
		Port:    8141,
		RoleNames: map[string]string{
			auth.Viewer:     "Viewer",
			auth.Operator:   "Merchandiser",
			auth.Supervisor: "Field manager",
		},
		Nav: []web.NavItem{
			{Label: "Overview", Path: "/dashboard", Role: auth.Viewer},
			{Label: "My day", Path: "/today", Role: auth.Operator},
			{Label: "Plan", Path: "/plan", Role: auth.Operator},
			{Label: "Visits", Path: "/visits", Role: auth.Operator},
			{Label: "Working time", Path: "/times", Role: auth.Operator},
			{Label: "Stores", Path: "/stores", Role: auth.Viewer},
			{Label: "My data", Path: "/me", Role: auth.Operator},
			{Label: "Settings", Path: "/settings", Role: auth.Supervisor},
		},
		Templates: ui.Templates,
		Static:    ui.Static,
	})
	if err != nil {
		log.Fatal(err)
	}
	svc := domain.New(app.DB, app.Audit)
	app.OnStart(svc.KeepErasing(app.Log))
	handlers.Register(app, svc)
	if err := app.Run(); err != nil {
		log.Fatal(err)
	}
}
