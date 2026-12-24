package app

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"math/rand/v2"
	"strconv"
	"strings"
	"time"

	"github.com/imranbru99/openvoiceos-alternative-source-code/internal/agent"
	"github.com/imranbru99/openvoiceos-alternative-source-code/internal/platform"
)

// say answers a phrase heard by a device and stores the exchange.
func (s *service) say(c context.Context, ws, dev Row, said string) (Row, error) {
	said, wid := strings.TrimSpace(said), ws.I("id")
	if said == "" || len(said) > 1000 {
		return nil, platform.UserError("Say something, up to 1,000 characters.")
	}
	if err := s.a.CheckQuota(wid, "requests"); err != nil {
		return nil, err
	}
	s.a.Meter(wid, "requests", 1)
	now := time.Now().In(s.zone(dev.I("created_by")))
	t := Row{"workspace_id": wid, "device_id": dev.I("id"), "said": said, "status": "missed", "reply": "Sorry, I do not know that yet.", "created_at": platform.Now()}
	sks := s.skills(wid)
	rs, _ := s.a.DB.All("SELECT * FROM routines WHERE workspace_id=? AND status='active' AND phrases<>''", wid)
	all := append([]Row{}, sks...)
	for _, r := range rs {
		all = append(all, Row{"id": r.I("id"), "name": r.S("name"), "examples": r.S("phrases"), "action": "routine", "row": r})
	}
	done := func(name string, score int, out string, err error) {
		t["skill"], t["confidence"], t["status"] = name, score, "answered"
		if err != nil {
			slog.Warn("skill failed", "skill", name, "err", err)
			t["status"], out = "failed", "That did not work: "+platform.Trunc(200, err.Error())
		}
		t["reply"] = platform.Trunc(2000, out)
	}
	if r := Rank(said, all, now); len(r) > 0 && r[0].Score >= threshold {
		m := r[0]
		if x, ok := m.Skill["row"].(Row); ok {
			out, err := s.routine(c, ws, x, dev)
			done(m.Skill.S("name"), m.Percent(), out, err)
		} else {
			out, err := s.act(c, ws, dev, m, sks, now)
			done(m.Skill.S("name"), m.Percent(), out, err)
		}
	} else if m := s.model(ws); m.Ready() {
		x, cancel := context.WithTimeout(c, 45*time.Second)
		defer cancel()
		r, _, err := m.Chat(x, []agent.Message{{Role: "system", Content: "You are a voice assistant in a room. It is " + now.Format("Monday, 2 January 2006 15:04") + ". Answer in one or two short spoken sentences without formatting. You cannot control anything."}, {Role: "user", Content: said}}, nil)
		if err == nil && strings.TrimSpace(r.Content) != "" {
			done(m.Name, 0, strings.TrimSpace(r.Content), nil)
		} else {
			slog.Warn("model failed", "err", err)
		}
	}
	id, err := s.a.DB.Insert("turns", t)
	t["id"] = id
	s.a.Hub.Publish(fmt.Sprintf("ws:%d", wid), "house", Row{"device": dev.I("id")})
	return t, err
}

// room finds a room at the start of a text and returns the rest.
func (s *service) room(ws int64, text string) (Row, string) {
	rs, _ := s.a.DB.All("SELECT * FROM rooms WHERE workspace_id=? ORDER BY length(name) DESC", ws)
	for _, r := range rs {
		if rest, ok := strings.CutPrefix(strings.ToLower(text), strings.ToLower(r.S("name"))); ok && (rest == "" || strings.HasPrefix(rest, " ")) {
			return r, strings.TrimSpace(rest)
		}
	}
	return nil, text
}

// act runs a skill and returns the sentence to say.
func (s *service) act(c context.Context, ws, dev Row, m Match, all []Row, now time.Time) (string, error) {
	k, in, wid, res := m.Skill, map[string]string{}, ws.I("id"), ""
	for n, v := range m.Slots {
		in[n] = v
	}
	volume := func(v int64) error {
		v = max(0, min(100, v))
		res = fmt.Sprintf("The volume is now %d.", v)
		if dev == nil {
			return s.setVolume(wid, 0, 0, v)
		}
		dev["volume"] = v
		return s.setVolume(wid, 0, dev.I("id"), v)
	}
	switch k.S("action") {
	case "clock":
		res = now.Format("It is 15:04 on Monday, 2 January.")
	case "calculate":
		v, err := agent.Eval(sum(in["sum"]))
		if err != nil {
			return "", err
		}
		res = in["sum"] + " is " + strconv.FormatFloat(v, 'g', 12, 64) + "."
	case "timer", "reminder":
		t, err := When(in["time"], now)
		if err != nil {
			return "", err
		}
		label, day := in["task"], ""
		if t.Format("2006-01-02") != now.Format("2006-01-02") {
			day = t.Format(" on Monday, 2 January")
		}
		res = "I will remind you to " + label + " at " + t.Format("15:04") + day + "."
		if k.S("action") == "timer" {
			label = in["time"]
			res = "Timer set for " + label + "."
		}
		if _, err := s.a.DB.Insert("alarms", Row{"workspace_id": wid, "created_by": dev.I("created_by"), "created_at": platform.Now(), "label": platform.Trunc(300, label), "kind": k.S("action"), "place": dev.S("name"), "due": t.Format("2 Jan 2006 15:04"), "status": "waiting", "fire_at": t.Unix(), "device_id": dev.I("id")}); err != nil {
			return "", err
		}
	case "announce":
		n, err := s.send(wid, 0, dev.I("id"), "say", sentence(in["message"]), cmpOr(dev.S("name"), "Panel"), false)
		if err != nil {
			return "", err
		}
		res = "Sent to " + count(n, "device") + "."
	case "room_message":
		r, msg := s.room(wid, in["room"])
		if r != nil && msg == "" {
			msg = in["message"]
		} else {
			r, msg = s.room(wid, in["room"]+" "+in["message"])
		}
		if r == nil || msg == "" {
			return "I do not know that room.", nil
		}
		n, err := s.send(wid, r.I("id"), dev.I("id"), "say", sentence(msg), cmpOr(dev.S("name"), "Panel"), false)
		if err != nil {
			return "", err
		}
		if res = "Told the " + strings.ToLower(r.S("name")) + "."; n == 0 {
			res = "There is no device in the " + strings.ToLower(r.S("name")) + "."
		}
	case "volume":
		n, _ := strconv.ParseInt(digits.FindString(in["level"]), 10, 64)
		if err := volume(n); err != nil {
			return "", err
		}
	case "louder", "quieter":
		by := int64(15)
		if k.S("action") == "quieter" {
			by = -15
		}
		cur := int64(50)
		if dev != nil {
			cur = dev.I("volume")
		}
		if err := volume(cur + by); err != nil {
			return "", err
		}
	case "help":
		xs := []string{}
		for _, x := range all {
			if ex := lines(x.S("examples")); len(ex) > 0 && x.I("id") != k.I("id") && len(xs) < 8 {
				xs = append(xs, "“"+slotRe.ReplaceAllString(ex[0], "…")+"”")
			}
		}
		res = "You can say " + strings.Join(xs, ", ") + "."
	case "weather":
		v, err := s.weather(c, in["city"])
		if err != nil {
			return "", err
		}
		res = v
	case "lookup":
		v, err := agent.Encyclopedia().Run(c, map[string]string{"query": in["topic"]})
		if err != nil {
			return "", err
		}
		p := strings.Split(strings.SplitN(v, "\n\n", 2)[0], "\n")
		if len(p) < 3 {
			return "I found nothing about " + in["topic"] + ".", nil
		}
		res = platform.Trunc(350, strings.Join(p[1:len(p)-1], " "))
	case "web_request":
		v, err := s.fetch(c, k, in)
		if err != nil {
			return "", err
		}
		res = v
	}
	in["result"] = res
	if ls := lines(k.S("reply")); len(ls) > 0 {
		return fill(ls[rand.IntN(len(ls))], in, plain), nil
	}
	return cmpOr(res, "Done."), nil
}

func cmpOr(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

func count(n int, word string) string {
	if n == 1 {
		return "1 " + word
	}
	return fmt.Sprintf("%d %ss", n, word)
}

func sentence(s string) string {
	r := []rune(s)
	if len(r) == 0 {
		return s
	}
	return strings.ToUpper(string(r[:1])) + string(r[1:])
}

func (s *service) house(c *ctx) (string, Row, error) {
	rs, err := s.a.DB.All("SELECT * FROM rooms WHERE workspace_id=? ORDER BY id", c.WSID())
	if err != nil {
		return "", nil, err
	}
	ds, err := s.a.DB.All("SELECT * FROM devices WHERE workspace_id=? ORDER BY id", c.WSID())
	if err != nil {
		return "", nil, err
	}
	now, on, loose := platform.Now(), 0, []Row{}
	by := map[int64][]Row{}
	for _, d := range ds {
		if d["online"] = d.I("last_seen") > now-onlineFor && d.S("status") == "active"; d["online"] == true {
			on++
		}
		d["paired"] = d.S("token") != ""
		if t, _ := s.a.DB.One("SELECT text,created_at FROM deliveries WHERE device_id=? AND workspace_id=? ORDER BY id DESC LIMIT 1", d.I("id"), c.WSID()); t != nil {
			d["last"] = t
		}
		by[d.I("room_id")] = append(by[d.I("room_id")], d)
	}
	for _, r := range rs {
		r["Devices"] = by[r.I("id")]
		r["quiet"] = Quiet(r.S("quiet_from"), r.S("quiet_to"), time.Now().In(s.zone(c.UID())).Format("15:04"))
		delete(by, r.I("id"))
	}
	for _, l := range by {
		loose = append(loose, l...)
	}
	al, _ := s.a.DB.All("SELECT * FROM alarms WHERE workspace_id=? AND status='waiting' ORDER BY fire_at LIMIT 5", c.WSID())
	ro, _ := s.a.DB.All("SELECT * FROM routines WHERE workspace_id=? AND status='active' ORDER BY id LIMIT 8", c.WSID())
	return "dash", Row{"Title": "House", "Rooms": rs, "Loose": loose, "Online": on, "All": len(ds), "Alarms": al, "Routines": ro}, nil
}

func (s *service) showDevice(c *ctx, d Row) error {
	ts, err := s.a.DB.All("SELECT * FROM turns WHERE device_id=? AND workspace_id=? ORDER BY id DESC LIMIT 6", d.I("id"), c.WSID())
	if err != nil {
		return err
	}
	ms, _ := s.a.DB.All("SELECT * FROM deliveries WHERE device_id=? AND workspace_id=? ORDER BY id DESC LIMIT 8", d.I("id"), c.WSID())
	return c.Render("device", Row{"Title": d.S("name"), "D": d, "Turns": ts, "Messages": ms, "Online": d.I("last_seen") > platform.Now()-onlineFor, "Paired": d.S("token") != "", "CodeOK": d.S("code") != "" && d.I("code_until") > platform.Now(), "Base": s.a.Cfg.BaseURL})
}

func (s *service) routes() {
	a := s.a
	a.Member("POST /app/announce", "editor", func(c *ctx) error {
		n, err := s.announce(c, c.F("text"), Row{"n": c.F("room")}.I("n"), c.F("urgent") != "")
		if err != nil {
			return err
		}
		return c.Go("/app", "Sent to "+count(n, "device")+".")
	})
	a.Member("POST /app/devices/{id}/pair", "manager", func(c *ctx) error {
		d, err := a.Record("devices", c.WSID(), c.ID("id"))
		if err != nil {
			return err
		}
		if _, err := a.DB.Run("UPDATE devices SET code=?,code_until=?,token='',last_seen=0 WHERE id=?", newCode(), platform.Now()+900, d.I("id")); err != nil {
			return err
		}
		s.poke(d.I("id"))
		c.Audit("device.pair", d.S("name"))
		return c.Go("/app/devices/"+d.S("id"), "")
	})
	a.Member("POST /app/devices/{id}/try", "editor", func(c *ctx) error {
		d, err := a.Record("devices", c.WSID(), c.ID("id"))
		if err != nil {
			return err
		}
		if v := c.F("volume"); v != "" {
			n, err := strconv.ParseInt(v, 10, 64)
			if err != nil || n < 0 || n > 100 {
				return platform.UserError("The volume is a number from 0 to 100.")
			}
			if err := s.setVolume(c.WSID(), 0, d.I("id"), n); err != nil {
				return err
			}
			return c.Go("/app", "")
		}
		if _, err := s.say(c.R.Context(), c.WS, d, c.F("text")); err != nil {
			return err
		}
		return c.Go("/app/devices/"+d.S("id"), "")
	})
	a.Member("GET /app/messages", "viewer", func(c *ctx) error {
		rs, err := a.DB.All("SELECT m.*,d.name,r.name AS room FROM deliveries m LEFT JOIN devices d ON d.id=m.device_id LEFT JOIN rooms r ON r.id=d.room_id WHERE m.workspace_id=? ORDER BY m.id DESC LIMIT 100", c.WSID())
		if err != nil {
			return err
		}
		return c.Render("messages", Row{"Title": "Messages", "Rows": rs})
	})
	a.Member("GET /app/heard", "manager", func(c *ctx) error {
		rs, err := a.DB.All("SELECT t.*,d.name FROM turns t LEFT JOIN devices d ON d.id=t.device_id WHERE t.workspace_id=? AND (?2='' OR t.status=?2) ORDER BY t.id DESC LIMIT 100", c.WSID(), c.F("status"))
		if err != nil {
			return err
		}
		return c.Render("heard", Row{"Title": "Heard", "Rows": rs, "Status": c.F("status"), "Statuses": []string{"answered", "missed", "failed"}, "Chart": a.Daily("turns", "workspace_id=? AND created_at>?", 14, c.WSID(), platform.Now()-14*86400)})
	})
	a.Member("POST /app/heard/clear", "manager", func(c *ctx) error {
		if _, err := a.DB.Run("DELETE FROM turns WHERE workspace_id=?", c.WSID()); err != nil {
			return err
		}
		c.Audit("heard.clear", "")
		return c.Go("/app/heard", "The log is empty.")
	})
	a.API("POST /api/v1/announce", "editor", func(c *ctx) error {
		var in struct {
			Text, Room string
			Urgent     bool
		}
		if json.NewDecoder(c.R.Body).Decode(&in) != nil {
			return platform.UserError("Send a JSON object with text.")
		}
		id := int64(0)
		if in.Room != "" {
			r, _ := a.DB.One("SELECT id FROM rooms WHERE workspace_id=? AND lower(name)=lower(?)", c.WSID(), in.Room)
			if r == nil {
				return platform.UserError("There is no room with this name.")
			}
			id = r.I("id")
		}
		n, err := s.announce(c, in.Text, id, in.Urgent)
		if err != nil {
			return err
		}
		return c.JSON(200, Row{"devices": n})
	})
}

func (s *service) announce(c *ctx, text string, room int64, urgent bool) (int, error) {
	if text = strings.TrimSpace(text); text == "" || len(text) > 1000 {
		return 0, platform.UserError("Write a message of up to 1,000 characters.")
	}
	if room > 0 {
		if _, err := s.a.Record("rooms", c.WSID(), room); err != nil {
			return 0, platform.UserError("Choose a room.")
		}
	}
	n, err := s.send(c.WSID(), room, 0, "say", text, c.User.S("name"), urgent)
	if err == nil && n == 0 {
		err = platform.UserError("No paired device is active there.")
	}
	return n, err
}
