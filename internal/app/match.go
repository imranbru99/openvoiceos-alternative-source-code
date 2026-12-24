package app

import (
	"cmp"
	"fmt"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/imranbru99/openvoiceos-alternative-source-code/internal/agent"
)

var (
	slotRe   = regexp.MustCompile(`\{([a-z][a-z0-9_]*)\}`)
	politeRe = regexp.MustCompile(`^(?:(?:hey|hi|ok|okay)\s+roomtone|roomtone|please|can you|could you|would you)[,\s]+`)
	spaceRe  = regexp.MustCompile(`\s+`)
	dayRe    = regexp.MustCompile(`^(.+?)\s+(?:on\s+)?(today|tomorrow|monday|tuesday|wednesday|thursday|friday|saturday|sunday)$`)
	inRe     = regexp.MustCompile(`^(?:in\s+)?(\d+|an?|one|two|three|five|ten|half an)\s*(seconds?|secs?|minutes?|mins?|hours?|hrs?|h|m|s|days?)$`)
	atRe     = regexp.MustCompile(`^(?:(today|tomorrow|monday|tuesday|wednesday|thursday|friday|saturday|sunday)\s*)?(?:at\s+)?(?:(\d{1,2})(?::(\d{2}))?\s*(am|pm)?|(noon|midnight))(?:\s+(today|tomorrow))?$`)
)

// threshold is the lowest confidence at which a skill runs.
const threshold = 0.6

// Clean prepares a phrase for matching.
func Clean(s string) string {
	s = strings.TrimRight(spaceRe.ReplaceAllString(strings.ToLower(strings.TrimSpace(s)), " "), " .?!,")
	s = strings.ReplaceAll(s, "’", "'")
	for {
		t := politeRe.ReplaceAllString(s, "")
		if t == s || t == "" {
			return s
		}
		s = t
	}
}

// Slots lists the blanks used in some phrases.
func Slots(s string) []string {
	out := []string{}
	for _, m := range slotRe.FindAllStringSubmatch(s, -1) {
		if !slices.Contains(out, m[1]) {
			out = append(out, m[1])
		}
	}
	return out
}

func pattern(ex string) (*regexp.Regexp, int) {
	var b strings.Builder
	at, fixed, seen := 0, 0, map[string]bool{}
	ex = Clean(ex)
	b.WriteString("^")
	for _, m := range slotRe.FindAllStringSubmatchIndex(ex, -1) {
		lit := ex[at:m[0]]
		fixed += len(strings.TrimSpace(lit))
		b.WriteString(regexp.QuoteMeta(lit))
		if n := ex[m[2]:m[3]]; seen[n] {
			b.WriteString(`.+?`)
		} else {
			seen[n] = true
			b.WriteString(`(?P<` + n + `>.+?)`)
		}
		at = m[1]
	}
	fixed += len(strings.TrimSpace(ex[at:]))
	b.WriteString(regexp.QuoteMeta(ex[at:]) + "$")
	re, err := regexp.Compile(b.String())
	if err != nil {
		return nil, 0
	}
	return re, fixed
}

// near reports whether two words are equal or differ by one typing error.
func near(a, b string) bool {
	if a == b {
		return true
	}
	x, y := []rune(a), []rune(b)
	if len(x) > len(y) {
		x, y = y, x
	}
	if len(x) < 4 || len(y)-len(x) > 1 {
		return false
	}
	i := 0
	for i < len(x) && x[i] == y[i] {
		i++
	}
	if len(x) == len(y) {
		if string(x[i+1:]) == string(y[i+1:]) {
			return true
		}
		return i+1 < len(x) && x[i] == y[i+1] && x[i+1] == y[i] && string(x[i+2:]) == string(y[i+2:])
	}
	return string(x[i:]) == string(y[i+1:])
}

// alike compares two phrases without blanks, from 0 to 1.
func alike(a, b string) float64 {
	x, y := strings.Fields(a), strings.Fields(b)
	hit, used := 0, make([]bool, len(y))
	for _, w := range x {
		for i, v := range y {
			if !used[i] && near(w, v) {
				used[i] = true
				hit++
				break
			}
		}
	}
	if len(x)+len(y) == 0 {
		return 0
	}
	return 2 * float64(hit) / float64(len(x)+len(y))
}

// Match is a possible reading of a phrase.
type Match struct {
	Skill   Row
	Example string
	Slots   map[string]string
	Score   float64
	fixed   int
}

// Percent is the confidence shown to people.
func (m Match) Percent() int { return int(math.Round(m.Score * 100)) }

// Rank returns the best reading per skill, most likely first.
func Rank(said string, skills []Row, now time.Time) []Match {
	said = Clean(said)
	out := []Match{}
	for _, sk := range skills {
		best := Match{}
		for _, ex := range strings.Split(strings.ReplaceAll(sk.S("examples"), "\r", ""), "\n") {
			if ex = strings.TrimSpace(ex); ex == "" {
				continue
			}
			m := Match{Skill: sk, Example: ex, Slots: map[string]string{}}
			re, fixed := pattern(ex)
			if re == nil {
				continue
			}
			m.fixed = fixed
			if v := re.FindStringSubmatch(said); v != nil {
				for i, n := range re.SubexpNames() {
					if n != "" {
						m.Slots[n] = strings.TrimSpace(v[i])
					}
				}
				m.Score = 0.8 + 0.2*float64(fixed)/float64(max(len(said), 1))
			} else if len(Slots(ex)) == 0 {
				m.Score = alike(Clean(ex), said) * 0.95
			}
			if d := dayRe.FindStringSubmatch(m.Slots["task"]); d != nil && sk.S("action") == "reminder" {
				m.Slots["task"], m.Slots["time"] = d[1], d[2]+" at "+m.Slots["time"]
			}
			if sk.S("action") == "lookup" {
				m.Score -= 0.02 // open questions give way to a skill that fits
			}
			if !usable(sk.S("action"), m.Slots, now) {
				m.Score = 0
			}
			if m.Score > best.Score || (m.Score == best.Score && m.fixed > best.fixed) {
				best = m
			}
		}
		if best.Score >= 0.3 {
			out = append(out, best)
		}
	}
	slices.SortStableFunc(out, func(a, b Match) int {
		return cmp.Or(cmp.Compare(b.Score, a.Score), cmp.Compare(b.fixed, a.fixed))
	})
	return out
}

// usable rejects a reading whose blanks make no sense for the action.
func usable(action string, in map[string]string, now time.Time) bool {
	switch action {
	case "calculate":
		_, err := agent.Eval(sum(in["sum"]))
		return err == nil
	case "volume":
		n, err := strconv.Atoi(digits.FindString(in["level"]))
		return err == nil && n <= 100
	case "timer", "reminder":
		_, err := When(in["time"], now)
		return err == nil
	}
	return true
}

var digits = regexp.MustCompile(`\d+`)

var sumWords = strings.NewReplacer(" percent of ", "/100*", "% of ", "/100*", " times ", "*", " multiplied by ", "*", " x ", "*", " plus ", "+", " minus ", "-", " divided by ", "/", " over ", "/", " to the power of ", "^")

func sum(s string) string { return sumWords.Replace(s) }

// When reads a moment such as "10 minutes", "6pm" or "tomorrow at 9:30".
func When(s string, now time.Time) (time.Time, error) {
	s = Clean(s)
	bad := fmt.Errorf("unknown time %q", s)
	if m := inRe.FindStringSubmatch(s); m != nil {
		n, ok := map[string]int{"a": 1, "an": 1, "one": 1, "two": 2, "three": 3, "five": 5, "ten": 10}[m[1]]
		if !ok {
			n, _ = strconv.Atoi(m[1])
		}
		u := time.Second
		switch m[2][0] {
		case 'm':
			u = time.Minute
		case 'h':
			u = time.Hour
		case 'd':
			u = 24 * time.Hour
		}
		d := time.Duration(n) * u
		if m[1] == "half an" {
			d = u / 2
		}
		if n > 100000 || d <= 0 || d > 366*24*time.Hour {
			return now, bad
		}
		return now.Add(d), nil
	}
	m := atRe.FindStringSubmatch(s)
	if m == nil {
		return now, bad
	}
	h, _ := strconv.Atoi(m[2])
	mi, _ := strconv.Atoi(m[3])
	switch {
	case m[5] == "noon":
		h = 12
	case m[5] == "midnight":
		h = 0
	case m[4] != "" && (h < 1 || h > 12):
		return now, bad
	case m[4] == "pm" && h < 12:
		h += 12
	case m[4] == "am" && h == 12:
		h = 0
	}
	if h > 23 || mi > 59 {
		return now, bad
	}
	t := time.Date(now.Year(), now.Month(), now.Day(), h, mi, 0, 0, now.Location())
	switch day := cmp.Or(m[1], m[6]); day {
	case "":
		if !t.After(now) {
			if m[4] == "" && m[5] == "" && h < 12 && t.Add(12*time.Hour).After(now) {
				return t.Add(12 * time.Hour), nil // "at 6" in the afternoon means this evening
			}
			t = t.AddDate(0, 0, 1)
		}
	case "today":
		if !t.After(now) {
			return now, bad
		}
	case "tomorrow":
		t = t.AddDate(0, 0, 1)
	default:
		for i := 1; i <= 7; i++ {
			if d := t.AddDate(0, 0, i); strings.EqualFold(d.Weekday().String(), day) {
				return d, nil
			}
		}
	}
	return t, nil
}

// Dig reads a value from decoded JSON by a path such as "items.0.name".
func Dig(v any, path string) (string, bool) {
	for _, k := range strings.Split(path, ".") {
		if k == "" {
			continue
		}
		switch x := v.(type) {
		case map[string]any:
			n, ok := x[k]
			if !ok {
				return "", false
			}
			v = n
		case []any:
			i, err := strconv.Atoi(k)
			if err != nil || i < 0 || i >= len(x) {
				return "", false
			}
			v = x[i]
		default:
			return "", false
		}
	}
	switch x := v.(type) {
	case string:
		return x, true
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64), true
	case bool:
		return strconv.FormatBool(x), true
	}
	return "", false
}
