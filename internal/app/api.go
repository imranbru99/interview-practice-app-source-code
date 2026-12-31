package app

import (
	"encoding/json"
	"strings"

	"github.com/imranbru99/interview-practice-app-source-code/internal/platform"
)

// body reads a JSON object and returns a function that gives its values as text.
func body(c *ctx) (func(string) string, error) {
	var in map[string]any
	if json.NewDecoder(c.R.Body).Decode(&in) != nil {
		return nil, oops("Send a JSON object.")
	}
	return func(k string) string {
		switch v := in[k].(type) {
		case []any: // a list of lines
			l := []string{}
			for _, x := range v {
				l = append(l, Row{"v": x}.S("v"))
			}
			return strings.Join(l, "\n")
		default:
			return strings.TrimSpace(Row{"v": v}.S("v"))
		}
	}, nil
}

func pick2(r Row, keys ...string) Row {
	out := Row{}
	for _, k := range keys {
		out[k] = r[k]
	}
	return out
}

func (s *service) apiRoutes() {
	a := s.a
	coach := func(pattern, min string, h platform.Handler) {
		a.API(pattern, min, func(c *ctx) error {
			if min == "editor" && !s.staff(c) {
				return c.JSON(403, Row{"error": "this needs a key made by a coach or an owner"})
			}
			return h(c)
		})
	}
	a.API("GET /api/v1/classes", "viewer", func(c *ctx) error {
		if s.candidate(c) {
			return c.JSON(403, Row{"error": "candidates have no access to class reports"})
		}
		rs, err := s.classRows(c.WSID(), true)
		if err != nil {
			return err
		}
		out := []Row{}
		for _, r := range rs {
			out = append(out, pick2(r, "id", "name", "about", "closed", "people", "tasks", "done", "expected", "late", "average"))
		}
		return c.JSON(200, Row{"data": out})
	})
	a.API("GET /api/v1/classes/{id}/report", "viewer", func(c *ctx) error {
		if s.candidate(c) {
			return c.JSON(403, Row{"error": "candidates have no access to class reports"})
		}
		r, err := s.classReport(c.WSID(), c.ID("id"))
		if err != nil {
			return err
		}
		tasks, people := []Row{}, []Row{}
		for _, t := range r.Tasks {
			tasks = append(tasks, pick2(t, "id", "title", "due", "kind", "minutes"))
		}
		for _, p := range r.People {
			cells := []Row{}
			for i, x := range p.Cells {
				cells = append(cells, Row{"assignment_id": r.Tasks[i]["id"], "state": x.State, "score": x.Score, "attempts": x.Tries})
			}
			people = append(people, Row{"name": p.Name, "average": p.Average, "finished": p.Done, "minutes": p.Minutes, "work_on": p.Weak, "assignments": cells})
		}
		return c.JSON(200, Row{"class": r.Class.S("name"), "average": r.Average, "assignments": tasks, "people": people})
	})
	coach("POST /api/v1/classes/{id}/assignments", "editor", func(c *ctx) error {
		get, err := body(c)
		if err != nil {
			return err
		}
		id, err := s.assign(c, c.ID("id"), func(k string) string {
			if v := get(k); v != "" {
				return v
			}
			return map[string]string{"level": "mid", "lang": "en", "style": "balanced", "minutes": "15", "kind": "mixed"}[k]
		})
		if err != nil {
			return err
		}
		return c.JSON(201, Row{"id": id})
	})
	coach("GET /api/v1/packs", "editor", func(c *ctx) error {
		rs, err := a.DB.All("SELECT p.id,p.name,p.about,(SELECT COUNT(*) FROM bank b WHERE b.pack_id=p.id) AS questions FROM packs p WHERE p.workspace_id=? ORDER BY p.id", c.WSID())
		if err != nil {
			return err
		}
		return c.JSON(200, Row{"data": rs})
	})
	coach("GET /api/v1/packs/{id}/questions", "editor", func(c *ctx) error {
		p, err := a.Record("packs", c.WSID(), c.ID("id"))
		if err != nil {
			return err
		}
		rs, err := a.DB.All("SELECT * FROM bank WHERE pack_id=? AND workspace_id=? ORDER BY id", p.I("id"), c.WSID())
		if err != nil {
			return err
		}
		out := []Row{}
		for _, q := range rs {
			r := pick2(q, "id", "kind", "text", "level", "lang", "secs", "follow", "tip")
			r["points"], r["on"] = pointsOf(q.S("points")), !q.B("off")
			out = append(out, r)
		}
		return c.JSON(200, Row{"data": out})
	})
	coach("POST /api/v1/packs/{id}/questions", "editor", func(c *ctx) error {
		p, err := a.Record("packs", c.WSID(), c.ID("id"))
		if err != nil {
			return err
		}
		get, err := body(c)
		if err != nil {
			return err
		}
		q, err := questionFrom(get)
		if err != nil {
			return err
		}
		if err := s.saveQuestion(c.WSID(), p.I("id"), 0, q); err != nil {
			return err
		}
		return c.JSON(201, Row{"saved": true})
	})
	coach("GET /api/v1/interviews", "editor", func(c *ctx) error {
		rs, err := a.DB.All("SELECT i.id,u.name AS person,i.role,i.kind,i.lang,i.mode,i.score,i.clock AS seconds,i.finished_at,i.assignment_id FROM interviews i JOIN users u ON u.id=i.user_id WHERE i.workspace_id=? AND i.status='done' AND (i.user_id=? OR i.assignment_id>0 OR i.mode='live' OR i.coaches=1) ORDER BY i.id DESC LIMIT 200", c.WSID(), c.UID())
		if err != nil {
			return err
		}
		return c.JSON(200, Row{"data": rs})
	})
	coach("GET /api/v1/interviews/{id}", "editor", func(c *ctx) error {
		iv, _, err := s.open(c, c.ID("id"))
		if err != nil {
			return err
		}
		out := pick2(iv, "id", "person", "role", "kind", "lang", "mode", "status", "score", "finished_at")
		qs := []Row{}
		for _, e := range s.entries(iv, false) {
			r := pick2(e.Row, "id", "text", "status", "answer", "score")
			if e.Has {
				r["feedback"] = e.V
			}
			qs = append(qs, r)
		}
		out["questions"] = qs
		return c.JSON(200, out)
	})
	a.API("POST /api/v1/evaluate", "editor", func(c *ctx) error { // rules only, nothing is stored
		get, err := body(c)
		if err != nil {
			return err
		}
		q, err := questionFrom(func(k string) string {
			if k == "text" {
				return get("question")
			}
			if k == "kind" && get(k) == "" {
				return "hr"
			}
			return get(k)
		})
		if err != nil {
			return err
		}
		if len(q.Options) > 0 {
			return oops("Only open questions can be evaluated.")
		}
		sec := int(num(get("spoken_seconds")))
		return c.JSON(200, judge(Ask{Text: q.Text, Kind: q.Kind, Lang: q.Lang, Points: q.Points, Seconds: q.Secs}, Said{Text: cut(12000, tidyText(get("answer"))), Secs: max(0, sec), Spoken: sec > 0}))
	})
}

// candidate reports whether the person behind a key only practises. The key alone does not tell.
func (s *service) candidate(c *ctx) bool {
	return s.a.DB.Int("SELECT COUNT(*) FROM members WHERE workspace_id=? AND user_id=? AND role IN('viewer','manager','owner')", c.WSID(), c.UID()) == 0
}
