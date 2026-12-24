package app

import (
	"regexp"
	"testing"
)

func TestQuiet(t *testing.T) {
	for _, x := range []struct {
		from, to, now string
		want          bool
	}{{"22:00", "07:00", "23:10", true}, {"22:00", "07:00", "06:59", true}, {"22:00", "07:00", "07:00", false}, {"13:00", "15:00", "14:00", true}, {"13:00", "15:00", "15:00", false}, {"", "", "03:00", false}, {"08:00", "08:00", "08:00", false}} {
		if Quiet(x.from, x.to, x.now) != x.want {
			t.Error(x)
		}
	}
}

func TestCode(t *testing.T) {
	if c := newCode(); !regexp.MustCompile(`^[A-HJ-NP-Z2-9]{4}-[A-HJ-NP-Z2-9]{4}$`).MatchString(c) {
		t.Error(c)
	}
}

func TestCheckSkill(t *testing.T) {
	ok := Row{"name": "a", "action": "web_request", "examples": "light {state}", "url": "https://x.test/{state}", "reply": "{result}"}
	if err := checkSkill(ok); err != nil {
		t.Error(err)
	}
	for _, bad := range []Row{{"action": "reply", "examples": "hi"}, {"action": "volume", "examples": "volume up", "reply": "x"}, {"action": "web_request", "examples": "go {a}", "url": "https://{a}.test/"}, {"action": "reply", "examples": "{a}", "reply": "x"}, {"action": "reply", "examples": "go", "reply": "{b}"}} {
		if checkSkill(bad) == nil {
			t.Error(bad)
		}
	}
}
