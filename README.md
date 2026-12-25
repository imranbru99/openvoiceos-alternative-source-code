<p align="center"><img src="web/static/icon.svg" width="72" alt="Roomtone logo"></p>
<h1 align="center">Roomtone: OpenVoiceOS alternative in Go</h1>
<p align="center">A self-hosted voice system for every room: smart speakers from old tablets, announcements, routines and skills.<br>Full source code: public site, user panel, team roles, billing, support desk and admin.</p>

![Rooms, devices and announcements](docs/screenshots/house.jpg)

## What it does

Open one page on an old tablet, a phone or a Raspberry Pi, type a pairing code, and that room has a speaker. People can talk to it, and you can talk to all rooms from the panel.

- **Room speakers**: big clock, microphone button, wake word per device, spoken answers, volume from the panel
- **Announcements** to one room or everywhere, with confirmed delivery and a log
- **Quiet hours** per room: messages are shown without sound, urgent ones are still spoken
- **Routines**: several steps in plain text, started by a phrase, a button or a time of day
- **Skills from examples**: clock, calculator, timers, reminders, room messages, volume, weather, lookups and calls to your own services
- **Timers ring where they were set**
- **Safe pairing**: codes work once for 15 minutes, and pairing again signs the old device out
- **Your own hardware**: a device needs four small web requests, described in the built-in docs

Roomtone is a server and a browser page, not an operating system image. The built-in skills listen for English phrases; you can add phrases in other languages. Speech recognition runs in the device's browser and needs Chrome, Edge or Safari. Some browsers send the sound to their maker's servers. Roomtone itself only receives text.

## Screenshots

| Speaker page | On a phone |
| --- | --- |
| ![Speaker page with an announcement](docs/screenshots/speaker.jpg) | <img src="docs/screenshots/speakerm.jpg" width="260" alt="Speaker page on a phone"> |

| One device | Messages |
| --- | --- |
| ![Device conversation](docs/screenshots/device.jpg) | ![Message log](docs/screenshots/messages.jpg) |

| Routines | Heard |
| --- | --- |
| ![Routines](docs/screenshots/routines.jpg) | ![What was heard](docs/screenshots/heard.jpg) |

| Public site | Panel on a phone |
| --- | --- |
| ![Home page](docs/screenshots/home.jpg) | <img src="docs/screenshots/mobile.jpg" width="260" alt="House page on a phone"> |

## A routine

```text
say Good night. The volume is down.
volume everywhere: 20
announce Workshop: Please switch off the tools
run Clock
```

## API example

```bash
curl -X POST http://127.0.0.1:8080/api/v1/announce \
  -H "Authorization: Bearer $API_KEY" \
  -d '{"text": "Dinner is ready", "room": "Kitchen"}'
```

Browsers only allow the microphone on `https://` addresses and on `localhost`, so put the server behind HTTPS for room devices. Services on your own network need `ALLOW_PRIVATE_NETWORK=true`. Weather data comes from [Open-Meteo](https://open-meteo.com) and lookups from Wikipedia. Check their terms before commercial use.

## Business features in every workspace

| Area | What is included |
| --- | --- |
| Public site | Home, features, pricing, about, FAQ, blog, contact, status, API docs, terms, privacy, sitemap |
| Accounts | Sign-up, sign-in, password reset, device list, rate limits |
| Teams | Several workspaces per user, email invitations, seat limits |
| Billing | Plans with enforced limits, invoices, manual payment approval, Stripe Checkout with signed webhooks |
| Support | Ticket threads between customers and staff |
| API | REST API, scoped keys (read-only or read and write), 120 requests a minute per key |
| Data | Search, filters and CSV export in every module |
| Administration | Users, workspaces, invoices, support desk, messages, blog, email log, audit log, settings |
| Live updates | Notifications over server-sent events |

## Roles

| Role | Access |
| --- | --- |
| Owner | Everything in the workspace, including plan and payments |
| Manager | Team, API keys, model connection, activity log, all modules |
| Editor | Create and change records, start work |
| Viewer | Read and export |
| Support (platform) | Users and workspaces (read), tickets, contact messages |
| Administrator (platform) | The whole installation |

## Quick start

You need Go 1.27 or newer, or Docker.

```bash
git clone https://github.com/imranbru99/openvoiceos-alternative-source-code.git
cd openvoiceos-alternative-source-code
go run . -demo
```

Open http://127.0.0.1:8080 and sign in with `owner@demo.test` and `demo-pass-2026`. The same password works for `admin@`, `support@`, `manager@`, `editor@` and `viewer@demo.test`. The `-demo` flag is for local testing only.

### Production

```bash
cp .env.example .env
# set BASE_URL, ADMIN_EMAIL and ADMIN_PASSWORD in .env
docker compose up -d --build
```

Put a reverse proxy with HTTPS in front of port 8080 and set `TRUST_PROXY=true` in `.env`, so that limits count each visitor and not the proxy. The proxy has to add the visitor's address to `X-Forwarded-For`, and port 8080 should be reachable only through it. Back up the `data` volume: it holds the database and the encryption key.

## Connecting a language model

Skills and routines work without a model. When nothing matches, Roomtone can ask any endpoint that follows the OpenAI chat completions format (OpenAI, OpenRouter, Groq, vLLM, Ollama and others) for a short spoken answer. The model cannot control devices.

Set it for the whole server with `LLM_BASE_URL`, `LLM_API_KEY` and `LLM_MODEL`, or per workspace under **Settings**. Keys are stored encrypted with AES-GCM.

To let workspaces use a model on a private address, set `ALLOW_PRIVATE_NETWORK=true`. It is off by default so that users cannot reach your internal network.

## Technology

- Go with the standard library HTTP server, router and templates
- SQLite in WAL mode through a pure Go driver, so there is no CGO and no separate database
- Server-rendered pages with a small amount of plain JavaScript, no front-end build step
- One binary with every template and asset embedded
- PBKDF2 password hashing, cross-origin request protection, content security policy, private-address blocking for outgoing requests

```
main.go              start-up and shutdown
internal/platform    accounts, roles, billing, support, administration, module engine
internal/agent       model client and network safety
internal/app         product modules
web                  templates, styles, scripts
```

Run the checks with `go vet ./... && go test ./...`.

## Known limits

- One server process per database. SQLite suits small and medium teams, not multi-server clusters.
- Paid plans last one month and are renewed by a new payment. There is no automatic card renewal.
- The Docker files are provided as a starting point and were not run in the release checks.
- Stripe and email need your own accounts and keys. Test them with your credentials before launch.
- The terms and privacy pages are templates and need legal review.

## License

[MIT](LICENSE)

## Notice

Roomtone is an independent project with its own code and design. It is not affiliated with, endorsed by or derived from OpenVoiceOS or its authors. That name is used only to describe the kind of software this is an alternative to.

## Contact

Built and maintained by **Imran Ahmed**. For custom development, installation, integrations or a tailored version of this project:

- Contact: https://imrandev.bd/contact
- Website: https://imrandev.bd
- GitHub: https://github.com/imranbru99
