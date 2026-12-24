package app

import (
	"context"
	"fmt"
	"log/slog"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/imranbru99/openvoiceos-alternative-source-code/internal/platform"
)

type (
	// Row is a database record.
	Row = platform.Row
	ctx = platform.Ctx
)

const schema = `
CREATE TABLE IF NOT EXISTS deliveries(id INTEGER PRIMARY KEY, workspace_id INTEGER NOT NULL, device_id INTEGER NOT NULL, kind TEXT NOT NULL, text TEXT NOT NULL, silent INTEGER NOT NULL DEFAULT 0, origin TEXT NOT NULL, state TEXT NOT NULL DEFAULT 'queued', created_at INTEGER NOT NULL, delivered_at INTEGER);
CREATE INDEX IF NOT EXISTS ix_deliveries ON deliveries(device_id,state);
CREATE TABLE IF NOT EXISTS turns(id INTEGER PRIMARY KEY, workspace_id INTEGER NOT NULL, device_id INTEGER NOT NULL, said TEXT NOT NULL, skill TEXT NOT NULL DEFAULT '', confidence INTEGER NOT NULL DEFAULT 0, reply TEXT NOT NULL, status TEXT NOT NULL, created_at INTEGER NOT NULL);
CREATE INDEX IF NOT EXISTS ix_turns ON turns(workspace_id,id);
`

type service struct{ a *platform.App }

const (
	onlineFor = 90      // seconds after the last sign of life
	keepFor   = 30 * 60 // seconds an undelivered message stays useful
)

// Setup registers modules, pages, device routes and the clock.
func Setup(bg context.Context, a *platform.App) error {
	s := &service{a}
	for _, m := range s.modules() {
		if err := a.AddResource(m); err != nil {
			return err
		}
	}
	if _, err := a.DB.Exec(schema); err != nil {
		return err
	}
	for _, x := range [][2]string{{"devices", "last_seen INTEGER NOT NULL DEFAULT 0"}, {"devices", "token TEXT NOT NULL DEFAULT ''"}, {"devices", "code TEXT NOT NULL DEFAULT ''"}, {"devices", "code_until INTEGER NOT NULL DEFAULT 0"}, {"alarms", "fire_at INTEGER NOT NULL DEFAULT 0"}, {"alarms", "device_id INTEGER NOT NULL DEFAULT 0"}, {"routines", "last_run TEXT NOT NULL DEFAULT ''"}} {
		name, _, _ := strings.Cut(x[1], " ")
		if a.DB.Int("SELECT COUNT(*) FROM pragma_table_info(?) WHERE name=?", x[0], name) == 0 {
			if _, err := a.DB.Exec("ALTER TABLE " + x[0] + " ADD COLUMN " + x[1]); err != nil {
				return err
			}
		}
	}
	s.routes()
	s.deviceRoutes()
	a.Dashboard = s.house
	a.Starter = func(ws, owner int64) error {
		if err := s.basics(ws, owner); err != nil {
			return err
		}
		_, err := a.DB.Insert("rooms", Row{"workspace_id": ws, "created_by": owner, "created_at": platform.Now(), "name": "Living room", "quiet_from": "22:00", "quiet_to": "07:00"})
		return err
	}
	a.Every(bg, time.Second, func(context.Context) { s.ring() })
	a.Every(bg, 10*time.Second, func(c context.Context) { s.schedule(c, time.Now()) })
	return nil
}

var (
	actions = []string{"reply", "web_request", "clock", "calculate", "timer", "reminder", "announce", "room_message", "volume", "louder", "quieter", "weather", "lookup", "help"}
	needs   = map[string][]string{"calculate": {"sum"}, "timer": {"time"}, "reminder": {"task", "time"}, "announce": {"message"}, "room_message": {"room", "message"}, "volume": {"level"}, "weather": {"city"}, "lookup": {"topic"}}
)

func okTime(v string) error {
	if _, err := time.Parse("15:04", v); err != nil {
		return platform.UserError("Write the time as HH:MM, for example 22:00.")
	}
	return nil
}

func (s *service) modules() []*platform.Resource {
	return []*platform.Resource{
		{Key: "rooms", Title: "Rooms", Singular: "room", Order: "name", Desc: "Places with one or more devices.", Fields: []platform.Field{
			{Name: "name", Label: "Name", Type: "text", Required: true, List: true, Help: "People say this name, so keep it short."},
			{Name: "quiet_from", Label: "Quiet from", Type: "text", List: true, Help: "24-hour time such as 22:00. Leave both empty for no quiet hours."},
			{Name: "quiet_to", Label: "Quiet until", Type: "text", List: true},
		}, Check: func(c *ctx, r Row) error {
			if s.a.DB.Int("SELECT COUNT(*) FROM rooms WHERE workspace_id=? AND lower(name)=lower(?) AND id<>?", c.WSID(), r.S("name"), r.I("id")) > 0 {
				return platform.UserError("A room with this name exists.")
			}
			if r.S("quiet_from") == "" && r.S("quiet_to") == "" {
				return nil
			}
			if err := okTime(r.S("quiet_from")); err != nil {
				return err
			}
			return okTime(r.S("quiet_to"))
		}},
		{Key: "devices", Title: "Devices", Singular: "device", Write: "manager", Limit: "devices", Order: "name", Desc: "Screens and speakers that listen and talk.", Show: s.showDevice, Fields: []platform.Field{
			{Name: "name", Label: "Name", Type: "text", Required: true, List: true},
			{Name: "room_id", Label: "Room", Type: "ref", Ref: "rooms", List: true},
			{Name: "wake", Label: "Wake word", Type: "text", Default: "roomtone", Help: "One or two easy words. Leave empty to use the button only."},
			{Name: "lang", Label: "Speech language", Type: "select", Options: []string{"en-US", "en-GB", "en-IN", "de-DE", "es-ES", "fr-FR", "bn-BD"}, Default: "en-US"},
			{Name: "volume", Label: "Volume (0 to 100)", Type: "number", Default: "60", List: true},
			{Name: "status", Label: "Status", Type: "select", Options: []string{"active", "paused"}, Default: "active", List: true},
		}, Check: func(_ *ctx, r Row) error {
			if v := r.I("volume"); v < 0 || v > 100 {
				return platform.UserError("The volume is a number from 0 to 100.")
			}
			r["wake"] = strings.ToLower(r.S("wake"))
			return nil
		}, Saved: func(c *ctx, id int64, isNew bool) {
			if isNew {
				_, _ = s.a.DB.Run("UPDATE devices SET code=?,code_until=? WHERE id=?", newCode(), platform.Now()+900, id)
			}
			s.poke(id)
		}},
		{Key: "routines", Title: "Routines", Singular: "routine", Desc: "Several steps started by a phrase, a time or a button.", Fields: []platform.Field{
			{Name: "name", Label: "Name", Type: "text", Required: true, List: true},
			{Name: "phrases", Label: "Phrases, one per line", Type: "textarea", Help: "For example: good night"},
			{Name: "steps", Label: "Steps, one per line", Type: "textarea", Required: true, Help: "say Good night | announce Kitchen: Dinner is ready | announce everywhere: We are closing | volume Bedroom: 20 | run Name of a skill"},
			{Name: "room_id", Label: "Speaks in", Type: "ref", Ref: "rooms", List: true, Help: "Used by “say” when nobody asked in person. Empty means everywhere."},
			{Name: "days", Label: "Runs by itself", Type: "select", Options: []string{"never", "every_day", "weekdays", "weekends"}, Default: "never", List: true},
			{Name: "at", Label: "At", Type: "text", List: true, Help: "24-hour time in your time zone."},
			{Name: "status", Label: "Status", Type: "select", Options: []string{"active", "paused"}, Default: "active"},
		}, Check: func(c *ctx, r Row) error {
			if d := r.S("days"); d != "" && d != "never" {
				if err := okTime(r.S("at")); err != nil {
					return err
				}
			}
			for _, l := range lines(r.S("phrases")) {
				if len(Slots(l)) > 0 {
					return platform.UserError("Routine phrases cannot have blanks.")
				}
			}
			_, err := s.steps(c.WSID(), r.S("steps"))
			return err
		}, Actions: []platform.Action{{Name: "run", Label: "Run now", Min: "editor", Do: func(c *ctx, r Row) (string, error) {
			_, err := s.routine(c.R.Context(), c.WS, r, nil)
			return "/app/messages", err
		}}}},
		{Key: "skills", Title: "Skills", Singular: "skill", Order: "status='paused', id", Desc: "What people can ask for, and how they say it.", Fields: []platform.Field{
			{Name: "name", Label: "Name", Type: "text", Required: true, List: true},
			{Name: "examples", Label: "Example phrases, one per line", Type: "textarea", Required: true, Help: "Use blanks for the parts that change, such as: turn on the light in the {room}"},
			{Name: "action", Label: "Action", Type: "select", Options: actions, Default: "reply", List: true, Help: "Calculate needs {sum}, timer {time}, reminder {task} and {time}, announce {message}, room message {room} and {message}, volume {level}, weather {city}, lookup {topic}."},
			{Name: "reply", Label: "Answer", Type: "textarea", Help: "Blanks and {result} can be used. Leave empty for the standard answer."},
			{Name: "url", Label: "Web address", Type: "url", Help: "For web requests. Blanks may be used after the host name."},
			{Name: "method", Label: "Method", Type: "select", Options: []string{"GET", "POST"}, Default: "GET"},
			{Name: "body", Label: "JSON to send", Type: "textarea"},
			{Name: "auth", Label: "Authorization header", Type: "secret", Help: "For example: Bearer abc123. Stored encrypted."},
			{Name: "path", Label: "Value to read from the JSON answer", Type: "text", Help: "For example current.temperature"},
			{Name: "status", Label: "Status", Type: "select", Options: []string{"active", "paused"}, Default: "active", List: true},
		}, Check: func(_ *ctx, r Row) error { return checkSkill(r) }},
		{Key: "alarms", Title: "Timers", Singular: "timer", NoCreate: true, Order: "status='done', fire_at", Desc: "Timers and reminders. They ring where they were set.", Fields: []platform.Field{
			{Name: "label", Label: "About", Type: "text", Required: true, List: true},
			{Name: "kind", Label: "Kind", Type: "text", Internal: true, List: true},
			{Name: "place", Label: "Device", Type: "text", Internal: true, List: true},
			{Name: "due", Label: "Rings at", Type: "text", Internal: true, List: true},
			{Name: "status", Label: "Status", Type: "select", Options: []string{"waiting", "done"}, Default: "waiting", List: true},
		}},
	}
}

func lines(s string) []string {
	out := []string{}
	for _, l := range strings.Split(strings.ReplaceAll(s, "\r", ""), "\n") {
		if l = strings.TrimSpace(l); l != "" {
			out = append(out, l)
		}
	}
	return out
}

func checkSkill(r Row) error {
	ls, slots := lines(r.S("examples")), Slots(strings.ToLower(r.S("examples")))
	for _, l := range ls {
		if re, fixed := pattern(l); re == nil || fixed < 2 {
			return platform.UserError("The phrase “" + platform.Trunc(60, l) + "” needs some words outside the blanks.")
		}
		for _, k := range needs[r.S("action")] {
			if !slices.Contains(Slots(strings.ToLower(l)), k) {
				return platform.UserError("The phrase “" + platform.Trunc(60, l) + "” needs the blank {" + k + "}.")
			}
		}
	}
	if len(ls) == 0 || len(ls) > 100 {
		return platform.UserError("Add between 1 and 100 example phrases.")
	}
	if a := r.S("action"); (a == "reply" || a == "") && r.S("reply") == "" {
		return platform.UserError("Write the answer.")
	} else if a == "web_request" {
		u, err := url.Parse(slotRe.ReplaceAllString(r.S("url"), "x"))
		if err != nil || u.Host == "" || strings.Contains(strings.SplitN(strings.SplitN(r.S("url"), "://", 2)[1], "/", 2)[0], "{") {
			return platform.UserError("Enter a web address. Blanks cannot be used in the host name.")
		}
	}
	for _, k := range Slots(r.S("reply") + r.S("url") + r.S("body")) {
		if k != "result" && !slices.Contains(slots, k) {
			return platform.UserError("The blank {" + k + "} is not used in any example phrase.")
		}
	}
	return nil
}

// step is one line of a routine.
type step struct {
	do, text string
	room     int64 // 0 means everywhere
	level    int64
	skill    Row
}

func (s *service) steps(ws int64, text string) ([]step, error) {
	out := []step{}
	for _, l := range lines(text) {
		do, rest, _ := strings.Cut(l, " ")
		x, rest := step{do: strings.ToLower(do)}, strings.TrimSpace(rest)
		bad := platform.UserError("The step “" + platform.Trunc(80, l) + "” is not complete.")
		switch x.do {
		case "say":
			x.text = rest
		case "announce", "volume":
			name, v, ok := strings.Cut(rest, ":")
			if !ok {
				return nil, platform.UserError("Write “" + x.do + " Room: …” in the step “" + platform.Trunc(80, l) + "”.")
			}
			if name = strings.TrimSpace(name); !strings.EqualFold(name, "everywhere") {
				r, _ := s.a.DB.One("SELECT id FROM rooms WHERE workspace_id=? AND lower(name)=lower(?)", ws, name)
				if r == nil {
					return nil, platform.UserError("There is no room called " + platform.Trunc(60, name) + ".")
				}
				x.room = r.I("id")
			}
			x.text = strings.TrimSpace(v)
			if x.do == "volume" {
				n, err := strconv.ParseInt(x.text, 10, 64)
				if err != nil || n < 0 || n > 100 {
					return nil, platform.UserError("The volume is a number from 0 to 100.")
				}
				x.level = n
			}
		case "run":
			k, _ := s.a.DB.One("SELECT * FROM skills WHERE workspace_id=? AND lower(name)=lower(?) AND status='active'", ws, rest)
			if k == nil {
				return nil, platform.UserError("There is no active skill called " + platform.Trunc(60, rest) + ".")
			}
			if len(needs[k.S("action")]) > 0 {
				return nil, platform.UserError(k.S("name") + " needs blanks, so a routine cannot run it.")
			}
			x.skill, x.text = k, rest
		default:
			return nil, platform.UserError("A step starts with say, announce, volume or run.")
		}
		if x.text == "" {
			return nil, bad
		}
		out = append(out, x)
	}
	if len(out) == 0 || len(out) > 30 {
		return nil, platform.UserError("Add between 1 and 30 steps.")
	}
	return out, nil
}

func (s *service) zone(uid int64) *time.Location {
	u, _ := s.a.DB.One("SELECT timezone FROM users WHERE id=?", uid)
	if l, err := time.LoadLocation(u.S("timezone")); err == nil {
		return l
	}
	return time.UTC
}

// Quiet reports whether a clock time lies in quiet hours, which may pass midnight.
func Quiet(from, to, now string) bool {
	if from == "" || to == "" || from == to {
		return false
	}
	if from < to {
		return now >= from && now < to
	}
	return now >= from || now < to
}

func (s *service) poke(device int64) {
	s.a.Hub.Publish(fmt.Sprintf("dev:%d", device), "wake", Row{"device": device})
}

// send queues a message for the active devices of a room, or of all rooms.
func (s *service) send(ws, room, except int64, kind, text, origin string, urgent bool) (int, error) {
	q, args := "SELECT d.*,r.quiet_from,r.quiet_to FROM devices d LEFT JOIN rooms r ON r.id=d.room_id WHERE d.workspace_id=? AND d.status='active' AND d.token<>'' AND d.id<>?", []any{ws, except}
	if room > 0 {
		q, args = q+" AND d.room_id=?", append(args, room)
	}
	ds, err := s.a.DB.All(q, args...)
	if err != nil {
		return 0, err
	}
	for _, d := range ds {
		quiet := !urgent && Quiet(d.S("quiet_from"), d.S("quiet_to"), time.Now().In(s.zone(d.I("created_by"))).Format("15:04"))
		if err := s.queue(d, kind, text, origin, quiet); err != nil {
			return 0, err
		}
	}
	return len(ds), nil
}

func (s *service) queue(d Row, kind, text, origin string, silent bool) error {
	_, err := s.a.DB.Insert("deliveries", Row{"workspace_id": d.I("workspace_id"), "device_id": d.I("id"), "kind": kind, "text": platform.Trunc(1000, text), "silent": silent, "origin": origin, "created_at": platform.Now()})
	s.poke(d.I("id"))
	return err
}

func (s *service) setVolume(ws, room, device, level int64) error {
	_, err := s.a.DB.Run("UPDATE devices SET volume=?1 WHERE workspace_id=?2 AND (?3=0 OR room_id=?3) AND (?4=0 OR id=?4)", level, ws, room, device)
	ds, _ := s.a.DB.All("SELECT id FROM devices WHERE workspace_id=?", ws)
	for _, d := range ds {
		s.poke(d.I("id"))
	}
	return err
}

// routine runs the steps. With a device, "say" answers that device; otherwise it is sent to the room.
func (s *service) routine(c context.Context, ws, r, dev Row) (string, error) {
	st, err := s.steps(ws.I("id"), r.S("steps"))
	if err != nil {
		return "", err
	}
	said := []string{}
	for _, x := range st {
		switch x.do {
		case "say":
			said = append(said, x.text)
		case "announce":
			if _, err := s.send(ws.I("id"), x.room, dev.I("id"), "say", x.text, r.S("name"), false); err != nil {
				return "", err
			}
		case "volume":
			if err := s.setVolume(ws.I("id"), x.room, 0, x.level); err != nil {
				return "", err
			}
		case "run":
			out, err := s.act(c, ws, dev, Match{Skill: x.skill, Slots: map[string]string{}}, nil, time.Now().In(s.zone(r.I("created_by"))))
			if err != nil {
				slog.Warn("routine step failed", "routine", r.S("name"), "err", err)
				out = x.text + " did not work."
			}
			said = append(said, out)
		}
	}
	out := strings.Join(said, " ")
	if dev == nil && out != "" {
		_, err = s.send(ws.I("id"), r.I("room_id"), 0, "say", out, r.S("name"), false)
	}
	if out == "" {
		out = "Done."
	}
	return out, err
}

// schedule starts routines whose time has come.
func (s *service) schedule(c context.Context, now time.Time) {
	rs, err := s.a.DB.All("SELECT * FROM routines WHERE status='active' AND days NOT IN('','never')")
	if err != nil {
		slog.Error("routines", "err", err)
	}
	for _, r := range rs {
		t := now.In(s.zone(r.I("created_by")))
		weekend := t.Weekday() == time.Saturday || t.Weekday() == time.Sunday
		if t.Format("15:04") != r.S("at") || (r.S("days") == "weekdays" && weekend) || (r.S("days") == "weekends" && !weekend) {
			continue
		}
		mark := t.Format("2006-01-02 15:04")
		if n, err := s.a.DB.Changed("UPDATE routines SET last_run=? WHERE id=? AND last_run<>?", mark, r.I("id"), mark); err != nil || n == 0 {
			continue
		}
		ws, _ := s.a.DB.One("SELECT * FROM workspaces WHERE id=? AND status='active'", r.I("workspace_id"))
		if ws == nil {
			continue
		}
		if _, err := s.routine(c, ws, r, nil); err != nil {
			slog.Warn("routine", "id", r.I("id"), "err", err)
		}
	}
	_, _ = s.a.DB.Run("UPDATE deliveries SET state='expired' WHERE state='queued' AND created_at<?", platform.Now()-keepFor)
}

// ring announces timers and reminders that are due.
func (s *service) ring() {
	rs, err := s.a.DB.All("UPDATE alarms SET status='done' WHERE status='waiting' AND fire_at>0 AND fire_at<=? RETURNING *", platform.Now())
	if err != nil {
		slog.Error("alarms", "err", err)
	}
	for _, r := range rs {
		t := "Reminder: " + r.S("label")
		if r.S("kind") == "timer" {
			t = "Time is up: " + r.S("label")
		}
		if d, _ := s.a.DB.One("SELECT * FROM devices WHERE id=? AND token<>''", r.I("device_id")); d != nil {
			if err := s.queue(d, "ring", t, "Timer", false); err != nil {
				slog.Error("ring", "err", err)
			}
		} else {
			s.a.Notify(r.I("created_by"), t, "/app/alarms")
		}
	}
}

func (s *service) basics(ws, owner int64) error {
	for _, k := range [][4]string{
		{"Clock", "clock", "what time is it\nwhat is the time\nwhat day is it"},
		{"Calculator", "calculate", "what is {sum}\nhow much is {sum}"},
		{"Timer", "timer", "set a timer for {time}\nstart a timer for {time}"},
		{"Reminder", "reminder", "remind me to {task} at {time}\nremind me to {task} in {time}\nremind me to {task} {time}"},
		{"Announce everywhere", "announce", "announce {message}\ntell everyone {message}"},
		{"Message to a room", "room_message", "tell the {room} {message}\nannounce in the {room} {message}"},
		{"Volume", "volume", "set the volume to {level}\nvolume {level}"},
		{"Louder", "louder", "louder\nturn it up\nspeak up"},
		{"Quieter", "quieter", "quieter\nturn it down\nnot so loud"},
		{"Weather", "weather", "what is the weather in {city}\nhow is the weather in {city}"},
		{"Lookup", "lookup", "who is {topic}\nwhat is {topic}\ntell me about {topic}"},
		{"Help", "help", "what can you do\nhelp"},
	} {
		if _, err := s.a.DB.Insert("skills", Row{"workspace_id": ws, "created_by": owner, "created_at": platform.Now(), "name": k[0], "action": k[1], "examples": k[2], "method": "GET", "status": "active"}); err != nil {
			return err
		}
	}
	return nil
}

// Seed adds sample records for the demo.
func Seed(a *platform.App, ws, owner int64) error {
	s, now := &service{a}, platform.Now()
	if err := s.basics(ws, owner); err != nil {
		return err
	}
	var fail error
	add := func(t string, r Row) int64 {
		r["workspace_id"] = ws
		if t != "deliveries" {
			r["created_by"] = owner
		}
		r["created_at"] = now
		id, err := a.DB.Insert(t, r)
		if err != nil && fail == nil {
			fail = fmt.Errorf("%s: %w", t, err)
		}
		return id
	}
	room := map[string]int64{}
	for _, r := range [][3]string{{"Kitchen", "", ""}, {"Living room", "22:30", "07:00"}, {"Workshop", "", ""}, {"Bedroom", "21:00", "07:30"}} {
		room[r[0]] = add("rooms", Row{"name": r[0], "quiet_from": r[1], "quiet_to": r[2]})
	}
	dev := func(name, rm string, vol int, seen int64) int64 {
		return add("devices", Row{"name": name, "room_id": room[rm], "wake": "roomtone", "lang": "en-US", "volume": vol, "status": "active", "last_seen": seen, "token": "demo-" + platform.Token(20)})
	}
	d1 := dev("Fridge tablet", "Kitchen", 70, now)
	dev("Shelf speaker", "Living room", 45, now)
	dev("Workbench Pi", "Workshop", 90, now-7200)
	dev("Old phone", "Bedroom", 25, now)
	add("routines", Row{"name": "Good night", "phrases": "good night\ntime for bed", "steps": "say Good night. The volume is down.\nvolume everywhere: 20\nannounce Workshop: Please switch off the tools", "days": "never", "status": "active"})
	add("routines", Row{"name": "Dinner bell", "phrases": "dinner is ready", "steps": "say I will tell everyone.\nannounce everywhere: Dinner is ready", "days": "never", "status": "active"})
	add("routines", Row{"name": "Morning time check", "steps": "run Clock\nsay Have a good day.", "room_id": room["Kitchen"], "days": "weekdays", "at": "07:15", "status": "active"})
	add("skills", Row{"name": "Bin day", "action": "reply", "examples": "when is bin day\nwhich bin is it this week", "reply": "Paper goes out on Tuesday, everything else on Friday.", "method": "GET", "status": "active"})
	if fail != nil {
		return fail
	}
	w, err := a.DB.One("SELECT * FROM workspaces WHERE id=?", ws)
	if err != nil {
		return err
	}
	d, err := a.DB.One("SELECT * FROM devices WHERE id=?", d1)
	if err != nil {
		return err
	}
	for _, t := range []string{"when is bin day", "set a timer for 25 minutes", "tell the living room the tea is ready", "what is 3 times 175", "dinner is ready"} {
		if _, err := s.say(context.Background(), w, d, t); err != nil {
			return err
		}
	}
	if _, err := s.send(ws, room["Kitchen"], 0, "say", "The parcel is at the front door", "Olivia Owner", false); err != nil {
		return err
	}
	_, err = a.DB.Run("UPDATE deliveries SET state='delivered',delivered_at=? WHERE device_id IN(SELECT id FROM devices WHERE last_seen=?)", now, now)
	return err
}
