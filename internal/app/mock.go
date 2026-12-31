package app

import (
	"database/sql"
	"fmt"
	"sync"

	"github.com/imranbru99/interview-practice-app-source-code/internal/platform"
)

func roomTopic(id int64) string { return fmt.Sprintf("room:%d", id) }
func mockPath(id int64) string  { return fmt.Sprintf("/app/mock/%d", id) }

// presence counts the open pages of each live room: [0] coaches, [1] the candidate.
var presence = struct {
	sync.Mutex
	m map[int64][2]int
}{m: map[int64][2]int{}}

func enter(id int64, side, n int) {
	presence.Lock()
	defer presence.Unlock()
	p := presence.m[id]
	p[side] += n
	if p == [2]int{} {
		delete(presence.m, id)
	} else {
		presence.m[id] = p
	}
}

func here(id int64, side int) bool {
	presence.Lock()
	defer presence.Unlock()
	return presence.m[id][side] > 0
}

// live loads a live interview for one of its two sides.
func (s *service) live(c *ctx) (iv Row, coach bool, err error) {
	iv, err = s.a.DB.One("SELECT i.*,u.name AS person,k.name AS coach FROM interviews i JOIN users u ON u.id=i.user_id LEFT JOIN users k ON k.id=i.coach_id WHERE i.id=? AND i.workspace_id=? AND i.mode='live'", c.ID("id"), c.WSID())
	if err != nil {
		return nil, false, err
	}
	if iv == nil || !c.Can("editor") || iv.I("user_id") != c.UID() && !s.staff(c) {
		return nil, false, platform.ErrNotFound
	}
	return iv, iv.I("user_id") != c.UID(), nil
}

func (s *service) mockRoutes() {
	a := s.a
	a.Member("GET /app/mocks", "editor", func(c *ctx) error {
		w, arg := "i.user_id=?", c.UID()
		if c.Can("manager") {
			w, arg = "1=1 OR i.user_id=?", c.UID()
		}
		rs, err := a.DB.All("SELECT i.*,u.name AS person,k.name AS coach FROM interviews i JOIN users u ON u.id=i.user_id LEFT JOIN users k ON k.id=i.coach_id WHERE i.workspace_id=? AND i.mode='live' AND ("+w+") ORDER BY i.status='done',i.id DESC LIMIT 100", c.WSID(), arg)
		if err != nil {
			return err
		}
		d := Row{"Title": "Live mock interviews", "Rows": rs, "Coach": c.Can("manager")}
		if c.Can("manager") {
			d["People"], _ = a.DB.All("SELECT u.id,u.name FROM members m JOIN users u ON u.id=m.user_id WHERE m.workspace_id=? AND m.role='editor' ORDER BY u.name", c.WSID())
			d["Packs"], _ = a.DB.All("SELECT p.id,p.name FROM packs p WHERE p.workspace_id=? AND EXISTS(SELECT 1 FROM bank b WHERE b.pack_id=p.id AND b.off=0 AND b.kind NOT IN('choice','code')) ORDER BY p.name", c.WSID())
			d["Kinds"], d["Levels"], d["Languages"] = kinds, levels, languages
		}
		return c.Render("mocks", d)
	})
	a.Member("POST /app/mocks", "manager", func(c *ctx) error {
		who := num(c.F("person"))
		if a.DB.Int("SELECT COUNT(*) FROM members WHERE workspace_id=? AND user_id=? AND role='editor'", c.WSID(), who) == 0 {
			return oops("Choose a candidate of this workspace.")
		}
		sp := Spec{Role: cut(120, c.F("role")), Level: c.F("level"), Lang: c.F("lang"), Kind: c.F("kind"), Style: "balanced", Minutes: int(num(c.F("minutes")))}
		if err := sp.check(); err != nil {
			return err
		}
		pack := num(c.F("pack"))
		if pack > 0 {
			if _, err := a.Record("packs", c.WSID(), pack); err != nil {
				return err
			}
		}
		bank, err := s.questionsFor(c.WSID(), pack)
		if err != nil {
			return err
		}
		plan, note := makePlan(sp, bank, nil)
		if pack > 0 {
			plan, note = nil, ""
			for _, b := range bank {
				plan = append(plan, itemOf(b, "From the pack."))
			}
		}
		if len(plan) == 0 {
			return oops("There is no question for this choice yet.")
		}
		if err := a.Spend(c.WSID(), "interviews", 1); err != nil {
			return err
		}
		id, err := s.store(c.WSID(), who, sp, plan, note, Row{"mode": "live", "status": "lobby", "coach_id": c.UID(), "follow": 0})
		if err != nil {
			return err
		}
		a.Notify(who, c.User.S("name")+" invites you to a live mock interview", mockPath(id))
		c.Audit("mock.create", sp.Role)
		return c.Go(mockPath(id), "The room is open and the candidate was told.")
	})
	a.Member("GET /app/mock/{id}", "editor", func(c *ctx) error {
		iv, coach, err := s.live(c)
		if err != nil {
			return err
		}
		if iv.S("status") == "done" {
			return c.Go(at(iv.I("id")), "")
		}
		es := []Entry{}
		var now Row
		n := 0
		for _, e := range s.entries(iv, false) {
			if !coach && e.S("status") == "open" {
				continue // the candidate does not see what comes next
			}
			es = append(es, e)
		}
		for i := range es {
			if es[i].S("status") == "now" {
				now = es[i].Row
			}
			n += b2i(es[i].S("status") == "answered")
		}
		t := iv.S("person")
		if !coach {
			t = "Live interview with " + iv.S("coach")
		}
		return c.Render("mock", Row{"Title": t, "Iv": iv, "Es": view(es), "Now": now, "Coach": coach, "Answered": n, "Rubric": rubric, "CoachHere": here(iv.I("id"), 0), "PersonHere": here(iv.I("id"), 1), "Clock": platform.Now(), "Speech": speechCode(iv.S("lang"))})
	})
	a.Member("GET /app/mock/{id}/events", "editor", func(c *ctx) error {
		iv, coach, err := s.live(c)
		if err != nil {
			return err
		}
		id, side := iv.I("id"), b2i(!coach)
		enter(id, side, 1)
		a.Hub.Publish(roomTopic(id), "state", Row{"by": "door"})
		defer func() {
			enter(id, side, -1)
			a.Hub.Publish(roomTopic(id), "state", Row{"by": "door"})
		}()
		a.Hub.Stream(c.W, c.R, roomTopic(id))
		return nil
	})
	coach := func(pattern string, do func(c *ctx, iv Row) error) {
		a.Member(pattern, "manager", func(c *ctx) error {
			iv, side, err := s.live(c)
			if err != nil {
				return err
			}
			if !side {
				return platform.ErrForbidden
			}
			if err := do(c, iv); err != nil {
				return err
			}
			a.Hub.Publish(roomTopic(iv.I("id")), "state", Row{"by": "coach"})
			if c.F("quiet") == "1" {
				return c.JSON(200, Row{"ok": true})
			}
			return c.Go(mockPath(iv.I("id")), "")
		})
	}
	coach("POST /app/mock/{id}/ask", func(c *ctx, iv Row) error {
		return s.askLive(c.WSID(), iv, num(c.F("q")), cut(400, tidyText(c.F("own"))))
	})
	coach("POST /app/mock/{id}/back", func(c *ctx, iv Row) error {
		_, err := a.DB.Run("UPDATE asked SET status='open',draft='' WHERE interview_id=? AND status='now'", iv.I("id"))
		return err
	})
	coach("POST /app/mock/{id}/score", func(c *ctx, iv Row) error {
		m := map[string]int{}
		for _, r := range rubric {
			if v := c.F("s_" + r.Key); v != "" {
				n := num(v)
				if n < 0 || n > 4 {
					return oops("Scores run from 0 to 4.")
				}
				m[r.Key] = int(n)
			}
		}
		js := ""
		if len(m) > 0 {
			js = toJSON(m)
		}
		n, err := a.DB.Changed("UPDATE asked SET coach_score=?,coach_note=? WHERE id=? AND interview_id=? AND status='answered' AND EXISTS(SELECT 1 FROM interviews i WHERE i.id=asked.interview_id AND i.status='running')", js, cut(1000, c.F("note")), num(c.F("q")), iv.I("id"))
		if err == nil && n == 0 {
			return oops("Score a question after it was answered.")
		}
		return err
	})
	a.Member("POST /app/mock/{id}/end", "manager", func(c *ctx) error {
		iv, side, err := s.live(c)
		if err != nil {
			return err
		}
		if !side {
			return platform.ErrForbidden
		}
		id := iv.I("id")
		if s.a.DB.Int("SELECT COUNT(*) FROM asked WHERE interview_id=? AND status='answered'", id) == 0 && c.F("do") == "cancel" {
			if err := s.erase([]Row{iv}); err != nil {
				return err
			}
			a.Hub.Publish(roomTopic(id), "state", Row{"by": "coach"})
			return c.Go("/app/mocks", "The room is closed.")
		}
		if err := s.close(id); err != nil {
			return err
		}
		s.settle(id)
		a.Hub.Publish(roomTopic(id), "state", Row{"by": "coach"})
		return c.Go(at(id), "The interview is over. Your scores and notes are part of the report.")
	})
}

// askLive puts a question to the candidate: one of the plan, or a new one.
func (s *service) askLive(ws int64, iv Row, q int64, own string) error {
	id := iv.I("id")
	return s.tx(func(t *sql.Tx) error {
		now := platform.Now()
		if txInt(t, "SELECT COUNT(*) FROM asked WHERE interview_id=? AND status='now'", id) > 0 {
			return oops("The candidate is still answering. Take the question back first.")
		}
		if txInt(t, "SELECT COUNT(*) FROM interviews WHERE id=? AND status IN('lobby','running')", id) == 0 {
			return oops("This interview is over.")
		}
		if own != "" {
			k := iv.S("kind")
			if k == "mixed" {
				k = "hr"
			}
			pos := txInt(t, "SELECT COALESCE(MAX(pos),0) FROM asked WHERE interview_id=?", id) + 100
			var err error
			if q, err = txInsert(t, "asked", Row{"workspace_id": ws, "interview_id": id, "pos": pos, "text": own, "kind": k, "by": "coach", "why": "Asked by the coach.", "secs": 120}); err != nil {
				return err
			}
		}
		pos := txInt(t, "SELECT COALESCE(MAX(pos),0) FROM asked WHERE interview_id=? AND status IN('answered','skipped')", id)
		n, err := changed(t, "UPDATE asked SET status='now',asked_at=?,pos=CASE WHEN pos<=? THEN ?+1 ELSE pos END WHERE id=? AND interview_id=? AND status='open'", now, pos, pos, q, id)
		if err != nil {
			return err
		}
		if n == 0 {
			return oops("Choose a question that was not asked yet.")
		}
		_, err = t.Exec("UPDATE interviews SET started_at=CASE WHEN status='lobby' THEN ? ELSE started_at END,seen=CASE WHEN status='lobby' THEN ? ELSE seen END,status='running' WHERE id=?", now, now, id)
		return err
	})
}
