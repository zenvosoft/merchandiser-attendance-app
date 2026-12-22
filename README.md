# Merchandiser Attendance App

Confirms store visits by location. Merchandisers check in and out with one button on their phone, and field managers see which visits took place and look only at those that the location did not confirm. For consumer brands and agencies with people in the shops.

**Status:** compiled with Go 1.27.5 and checked on Windows on 22 December 2026 by an automated run
through its pages, forms and API with test data; the button was tried in a desktop browser with simulated positions, not yet on real phones in real stores. It has not been used in production: try it with a few stores first.

## Features

- **Check-in and check-out** with one button. The position is read once, at that moment.
- **Confirmation by distance** to the store, with the accuracy of the phone counted in favour of the person.
- **Reasons** when the position is missing, not precise or too far away. A field manager then accepts or rejects the visit.
- **Plan** of visits by person, day and time, also weekly, with a task for the store.
- **Forgotten check-outs and empty phones**: enter or correct times afterwards. The old times stay visible.
- **Working time** by day and week: in stores, between stores, breaks, and notes on long days or missing breaks.
- **Stores** with a radius, a visit rhythm and a list of overdue visits. Import from a spreadsheet.
- **My data**: every person sees and downloads the own visits and positions.
- **Automatic erasure** of positions and visits after the number of days that you set.
- **CSV export** and a JSON API.

## How it works

1. A field manager enters the person responsible for the data, reads the information text, and changes it if needed.
2. Stores get a position: typed in, imported, or taken from the check-in of a person who is there.
3. Every merchandiser reads the information once and confirms it. Without that, nobody can check in.
4. At the store: open "My day", press "Check in", and "Check out" at the end.
5. If both positions are at the store, the visit is confirmed. All others wait for a field manager.

<!-- included -->
## Included in the application

- Setup page that creates the first administrator with a one-time code from the console
- Users with four roles, password change and an administrator page to manage them
- API tokens with their own role, which can be revoked at any time
- Audit trail of changes, with who, when and what
- Download of a backup of all records from the browser
- Pages that adapt to phones, tablets and wide screens, and a print layout
- One program file with all pages inside: no database server, no Node.js, no Docker, no third-party packages
<!-- /included -->

## Run

Needs Go 1.24 or later and nothing else.

    go run .

Open http://127.0.0.1:8141 and enter the setup code printed in the terminal.

| Variable | Default | Meaning |
|---|---|---|
| `ADDR` | `127.0.0.1:8141` | listen address |
| `DATA_DIR` | `data` | data folder; one running copy per folder |
| `TLS_CERT`, `TLS_KEY` | – | serve HTTPS |
| `COOKIE_SECURE` | – | set to `true` behind an HTTPS proxy |

**Phones need HTTPS.** Browsers give a position only to a page with HTTPS (or on the same computer). The times come from the clock of the server, and days follow its time zone.

## Rules and formulas

- **Distance**: haversine formula on a sphere with a radius of 6,371 km.
- **At the store** when distance ≤ radius of the store + accuracy that the phone reports.
- **Not precise** when the accuracy is worse than the limit in the settings, 150 m at the start. Then the position decides nothing.
- **Confirmed by location** needs a check-in and a check-out at the store. A changed time loses its position and is no longer confirmed.
- **Work** = first check-in to last check-out of a day, minus breaks. **Between** = time from a check-out to the next check-in. A visit belongs to the day of its check-in. Running and rejected visits do not count.
- The way to the first store and home, and work at home, are not known to the application. It is not a complete record of working time.
- Notes on long days and breaks use the limits in the settings: 10 hours, and 30 minutes after 6 hours at the start. These are examples. Enter the rules of your country.
- Nobody decides about the own visit, also not a field manager.

## Personal data

Location and working time are personal data, and the application was built to collect little of them:

- The page asks the phone for a position only when somebody presses the button. There is no tracking, no background service and no map of people.
- A person can check in without a position and write a reason.
- Position and distance are erased after 30 days, visits and plans after 730 days. Both numbers can be changed. The clean-up runs at the start, every hour and when the settings are saved. The result, such as "At the store", stays with the visit.
- When the text or the numbers change, everybody has to read them again before the next check-in.
- Field managers see the visits of all people. Merchandisers see only their own. Viewers see stores and states without names.
- A field manager can erase one visit, or all data of a person up to a day.
- The audit trail cannot be erased. It shows decisions, corrections and plans by managers, without the times and places of merchandisers. It also shows who planned an own visit. User names stay in it.
- Older backups still contain erased data. Delete them in time.

You are responsible for the legal basis, the information to your staff and, where it exists, the agreement with the works council. Many countries have a rule how long working time must be kept. The texts here are a start, not legal advice.

<!-- pages -->
## Pages

| Page | Address | Lowest role |
|---|---|---|
| Overview | `/dashboard` | Viewer |
| My day | `/today` | Merchandiser |
| Plan | `/plan` | Merchandiser |
| Visits | `/visits` | Merchandiser |
| Working time | `/times` | Merchandiser |
| Stores | `/stores` | Viewer |
| My data | `/me` | Merchandiser |
| Settings | `/settings` | Field manager |
| Users | `/admin/users` | Administrator |
| API tokens | `/admin/tokens` | Administrator |
| Audit trail | `/admin/audit` | Administrator |
| Download backup | `/admin/backup` | Administrator |
| Public start page | `/` | none |
| Health check | `/healthz` | none |
<!-- /pages -->

## Roles

| Role | Can do |
|---|---|
| Viewer | see stores, overdue visits and numbers without names |
| Merchandiser | also check in and out, plan and correct own visits, see own times and data |
| Field manager | also see all visits, decide, correct, plan for others, stores, settings, erase |
| Administrator | also users, API tokens, audit trail, backup |

## API

Create a token under API tokens. The list of stores needs a viewer token, everything else a field manager token.

    TOKEN=...
    BASE=http://127.0.0.1:8141/api/v1

    curl $BASE/stores -H "Authorization: Bearer $TOKEN"

    # add a store, or change the one with the same code
    curl $BASE/stores -H "Authorization: Bearer $TOKEN" -H "Content-Type: application/json" \
      -d '{"code":"HH01","name":"Market Hamburg","address":"Harbour Street 1","lat":53.5503,"lon":9.9937,"radius_m":150,"visit_every_days":14}'

    # visits of some days, with the result of the location but without positions
    curl "$BASE/visits?from=2026-03-01&to=2026-03-31&state=confirmed" -H "Authorization: Bearer $TOKEN"

    # hours of a week
    curl "$BASE/times?week=2026-03-02" -H "Authorization: Bearer $TOKEN"

<!-- endpoints -->
### All API endpoints

| Method | Address | Lowest role |
|---|---|---|
| GET | `/api/v1/stores` | Viewer |
| POST | `/api/v1/stores` | Field manager |
| GET | `/api/v1/visits` | Field manager |
| GET | `/api/v1/times` | Field manager |
<!-- /endpoints -->

## Limits

- A phone can be made to report a wrong position. The location is a good sign, not proof.
- Indoors a position can be wrong by 50 m and more. Choose the radius with care.
- A check-in needs a connection. Without one, enter the visit afterwards.
- No map, no route planning, no payroll, no photos and no messages to the phone.
- A user is switched off, not deleted. The user name stays.

<!-- zenvosoft -->
## Data and security

- Data is stored in the data folder. Every change is written to disk before it is confirmed, and replayed after a crash.
- Passwords are stored as salted PBKDF2-SHA256 hashes with 600,000 rounds. API tokens are stored as hashes only.
- Sign-in is blocked for a few minutes after repeated wrong passwords, and sessions end after 12 hours.
- Forms are protected against cross-site requests, and pages are sent with a content security policy.
- The server listens on this computer only until you change `ADDR`. Turn on HTTPS before you use it over a network.
- To restore the records, save the backup as `snapshot.json` in an empty data folder and start the application. Files that the application keeps outside its records, where it has any, must be copied separately.

## Project layout

    main.go                 settings and start
    internal/domain/        records, business rules and calculations
    internal/handlers/      pages, forms, CSV exports and JSON API
    internal/platform/      storage, sign-in, audit trail and web server
    ui/templates/           HTML pages
    ui/static/              styles

Build one program file with `go build -trimpath -o bin/ .`

## About Zenvosoft

[Zenvosoft](https://www.zenvosoft.com) provides engineering and technology services for small and medium
businesses, with 20+ years of experience in software, automation and IT projects. We start with the work
your team does today, agree on a measurable result, and hand over code and documentation your team can maintain.

**What we do**

- [AI engineering](https://www.zenvosoft.com/services/ai-solutions)
- [Factory automation](https://www.zenvosoft.com/services/factory-automation)
- [Custom software](https://www.zenvosoft.com/services/custom-software-development)
- [Business automation](https://www.zenvosoft.com/services/business-process-automation)
- [Cloud and DevOps](https://www.zenvosoft.com/services/cloud-devops)
- [Data and analytics](https://www.zenvosoft.com/services/data-engineering-analytics)
- [Managed IT and security](https://www.zenvosoft.com/services/managed-it-cybersecurity)
- [Digital platforms](https://www.zenvosoft.com/services/commerce-digital-platforms)
- [SEO, technical SEO and AEO](https://www.zenvosoft.com/services/seo-technical-seo-aeo)

## Contact

Do you want this application adapted to your site, connected to your machines or ERP, or installed for you?

- Contact page: https://www.zenvosoft.com/contact
- Email: [hello@zenvosoft.com](mailto:hello@zenvosoft.com)
- Website: https://www.zenvosoft.com

## Contributors

Designed, written and maintained by **Zenvosoft**.

Copyright 2026 Zenvosoft.
<!-- /zenvosoft -->
