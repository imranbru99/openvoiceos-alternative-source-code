package app

import (
	"crypto/rand"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"github.com/imranbru99/openvoiceos-alternative-source-code/internal/platform"
)

const letters = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"

// newCode returns a pairing code such as K7QD-M2XA.
func newCode() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	for i := range b {
		b[i] = letters[int(b[i])%len(letters)]
	}
	return string(b[:4]) + "-" + string(b[4:])
}

// device returns the paired device that sent the request and its workspace.
func (s *service) device(c *ctx) (Row, Row) {
	tok, ok := strings.CutPrefix(c.R.Header.Get("Authorization"), "Bearer ")
	if !ok {
		if ck, err := c.R.Cookie("device"); err == nil {
			tok = ck.Value
		}
	}
	if tok == "" {
		return nil, nil
	}
	d, _ := s.a.DB.One("SELECT * FROM devices WHERE token=? AND status='active'", platform.Hash(tok))
	if d == nil {
		return nil, nil
	}
	ws, _ := s.a.DB.One("SELECT * FROM workspaces WHERE id=? AND status='active'", d.I("workspace_id"))
	if ws == nil {
		return nil, nil
	}
	return d, ws
}

func (s *service) pending(d Row) Row {
	_, _ = s.a.DB.Run("UPDATE devices SET last_seen=? WHERE id=?", platform.Now(), d.I("id"))
	ms, _ := s.a.DB.All("SELECT id,kind,text,silent,origin,created_at FROM deliveries WHERE device_id=? AND workspace_id=? AND state='queued' AND created_at>=? ORDER BY id LIMIT 20", d.I("id"), d.I("workspace_id"), platform.Now()-keepFor)
	r, _ := s.a.DB.One("SELECT name FROM rooms WHERE id=?", d.I("room_id"))
	return Row{"name": d.S("name"), "room": r.S("name"), "volume": d.I("volume"), "wake": d.S("wake"), "lang": d.S("lang"), "messages": ms}
}

func (s *service) deviceRoutes() {
	a := s.a
	on := func(pattern string, h func(c *ctx, d, ws Row) error) {
		a.Public(pattern, func(c *ctx) error {
			d, ws := s.device(c)
			if d == nil {
				return c.JSON(401, Row{"error": "this device is not paired"})
			}
			return h(c, d, ws)
		})
	}
	a.Public("GET /device", func(c *ctx) error {
		d, _ := s.device(c)
		if d == nil {
			return c.Render("pair", Row{"Title": "Pair this device"})
		}
		return c.Render("speaker", Row{"Title": d.S("name"), "State": s.pending(d)})
	})
	a.Public("POST /device/pair", func(c *ctx) error {
		code, asJSON := c.F("code"), strings.HasPrefix(c.R.Header.Get("Content-Type"), "application/json")
		if asJSON {
			var in struct{ Code string }
			_ = json.NewDecoder(c.R.Body).Decode(&in)
			code = in.Code
		}
		code = strings.ToUpper(strings.TrimSpace(code))
		if len(code) == 8 {
			code = code[:4] + "-" + code[4:]
		}
		tok := platform.Token(24)
		d, err := a.DB.One("UPDATE devices SET token=?,code='',last_seen=? WHERE code=? AND code<>'' AND code_until>? AND status='active' RETURNING *", platform.Hash(tok), platform.Now(), code, platform.Now())
		if err != nil {
			return err
		}
		if d == nil {
			if asJSON {
				return c.JSON(422, Row{"error": "this code is not valid"})
			}
			return c.Fail("/device", "This code is not valid. Create a new one on the device page.")
		}
		s.a.NotifyWorkspace(d.I("workspace_id"), "manager", d.S("name")+" is paired", "/app/devices/"+d.S("id"))
		if asJSON {
			return c.JSON(200, Row{"token": tok, "name": d.S("name")})
		}
		http.SetCookie(c.W, &http.Cookie{Name: "device", Value: tok, Path: "/device", MaxAge: 5 * 365 * 86400, HttpOnly: true, SameSite: http.SameSiteLaxMode, Secure: strings.HasPrefix(a.Cfg.BaseURL, "https://")})
		http.Redirect(c.W, c.R, "/device", http.StatusSeeOther)
		return nil
	})
	on("GET /device/pending", func(c *ctx, d, _ Row) error { return c.JSON(200, s.pending(d)) })
	on("GET /device/stream", func(c *ctx, d, _ Row) error {
		a.Hub.Stream(c.W, c.R, fmt.Sprintf("dev:%d", d.I("id")))
		return nil
	})
	on("POST /device/ack", func(c *ctx, d, _ Row) error {
		var in struct{ IDs []int64 }
		if json.NewDecoder(c.R.Body).Decode(&in) != nil || len(in.IDs) > 100 {
			return c.JSON(422, Row{"error": "send a list of ids"})
		}
		for _, id := range in.IDs {
			if _, err := a.DB.Run("UPDATE deliveries SET state='delivered',delivered_at=? WHERE id=? AND device_id=? AND state='queued'", platform.Now(), id, d.I("id")); err != nil {
				return err
			}
		}
		a.Hub.Publish(fmt.Sprintf("ws:%d", d.I("workspace_id")), "house", Row{"device": d.I("id")})
		return c.JSON(200, Row{"ok": true})
	})
	on("POST /device/say", func(c *ctx, d, ws Row) error {
		var in struct{ Text string }
		if json.NewDecoder(c.R.Body).Decode(&in) != nil {
			return c.JSON(422, Row{"error": "send a JSON object with text"})
		}
		t, err := s.say(c.R.Context(), ws, d, in.Text)
		if err != nil {
			if ue, ok := err.(platform.UserError); ok {
				return c.JSON(422, Row{"error": ue.Error()})
			}
			return err
		}
		return c.JSON(200, Row{"reply": t["reply"], "skill": t["skill"], "status": t["status"], "volume": d.I("volume")})
	})
}
