package app

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"slices"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/imranbru99/interview-practice-app-source-code/internal/platform"
)

// Piece is a part of an answer. N is the number of the remark that quotes it.
type Piece struct {
	Text string
	N    int
	Good bool
	Note bool // a coach's comment points here
}

// Entry is one question in the report.
type Entry struct {
	Row
	V        Verdict
	Pieces   []Piece
	Takes    []Row
	Comments []Row
	Coach    []Mark
	CoachAvg int
	Has      bool
}

// view adds the prepared parts to the record, because templates read records by name.
func view(es []Entry) []Row {
	out := []Row{}
	for _, e := range es {
		e.Row["V"], e.Row["Has"], e.Row["Pieces"], e.Row["Takes"], e.Row["Comments"], e.Row["Coach"], e.Row["CoachAvg"] = e.V, e.Has, e.Pieces, e.Takes, e.Comments, e.Coach, e.CoachAvg
		out = append(out, e.Row)
	}
	return out
}

// pieces cuts an answer at the quotes of the feedback, so that the page can mark them.
func pieces(answer string, v Verdict, quotes []string) []Piece {
	type span struct {
		from, to, n int
		good, note  bool
	}
	ss := []span{}
	free := func(a, b int) bool {
		for _, s := range ss {
			if a < s.to && b > s.from {
				return false
			}
		}
		return true
	}
	for _, q := range quotes {
		if i := strings.Index(answer, q); q != "" && i >= 0 && free(i, i+len(q)) {
			ss = append(ss, span{i, i + len(q), 0, true, true})
		}
	}
	for n, m := range v.Marks {
		if i := strings.Index(answer, m.Quote); m.Quote != "" && i >= 0 && free(i, i+len(m.Quote)) {
			ss = append(ss, span{i, i + len(m.Quote), n + 1, m.Score >= 3, false})
		}
	}
	sort.Slice(ss, func(i, j int) bool { return ss[i].from < ss[j].from })
	out, at := []Piece{}, 0
	for _, s := range ss {
		if s.from > at {
			out = append(out, Piece{Text: answer[at:s.from]})
		}
		out = append(out, Piece{Text: answer[s.from:s.to], N: s.n, Good: s.good, Note: s.note})
		at = s.to
	}
	if at < len(answer) {
		out = append(out, Piece{Text: answer[at:]})
	}
	return out
}

// rubric is what a coach scores in a live interview.
var rubric = []Choice{{"answer", "Answers the question", ""}, {"structure", "Structure", ""}, {"detail", "Concrete detail", ""}, {"clear", "Clear wording", ""}}

func coachMarks(js string) (ms []Mark, avg int) {
	m := map[string]int{}
	if json.Unmarshal([]byte(js), &m) != nil || len(m) == 0 {
		return nil, -1
	}
	sum := 0
	for _, r := range rubric {
		if v, ok := m[r.Key]; ok {
			ms = append(ms, Mark{Key: r.Key, Label: r.Name, Score: v})
			sum += v
		}
	}
	if len(ms) == 0 {
		return nil, -1
	}
	return ms, (sum*25 + len(ms)/2) / len(ms)
}

// entries prepares the questions of an interview for a page. Private parts are left out for a shared page.
func (s *service) entries(iv Row, private bool) []Entry {
	id := iv.I("id")
	takes, _ := s.a.DB.All("SELECT * FROM takes WHERE interview_id=? AND parts>0 ORDER BY id", id)
	notes, _ := s.a.DB.All("SELECT m.*,u.name AS who FROM comments m JOIN users u ON u.id=m.user_id WHERE m.interview_id=? ORDER BY m.id", id)
	out := []Entry{}
	for _, q := range s.asked(id) {
		e := Entry{Row: q}
		if q.S("verdict") != "" && json.Unmarshal([]byte(q.S("verdict")), &e.V) == nil {
			e.Has = true
		}
		e.Coach, e.CoachAvg = coachMarks(q.S("coach_score"))
		quotes := []string{}
		if private {
			for _, t := range takes {
				if t.I("asked_id") == q.I("id") {
					e.Takes = append(e.Takes, t)
				}
			}
			for _, n := range notes {
				if n.I("asked_id") == q.I("id") {
					n["clock"] = fmt.Sprintf("%d:%02d", n.I("at")/60, n.I("at")%60)
					e.Comments = append(e.Comments, n)
					quotes = append(quotes, n.S("quote"))
				}
			}
		}
		e.Pieces = pieces(q.S("answer"), e.V, quotes)
		out = append(out, e)
	}
	return out
}

// average gives the mean of each feedback line over the answers of an interview.
func average(es []Entry) []Mark {
	sum, n, by := map[string]int{}, map[string]int{}, map[string]bool{}
	for _, e := range es {
		if e.I("parent_id") > 0 || !e.Has {
			continue
		}
		for _, m := range e.V.Marks {
			sum[m.Key] += m.Score
			n[m.Key]++
			by[m.Key] = by[m.Key] || m.By == "model"
		}
	}
	out := []Mark{}
	for _, k := range []string{"answer", "structure", "detail", "own", "length", "clear", "linking", "vocabulary", "pace"} {
		if n[k] > 0 {
			out = append(out, Mark{Key: k, Label: markNames[k], Score: (sum[k]*25 + n[k]/2) / n[k], Weight: n[k]})
		}
	}
	return out
}

func (s *service) report(c *ctx, iv Row, rel string) error {
	es := s.entries(iv, true)
	waiting, answered, skipped := 0, 0, 0
	for _, e := range es {
		waiting += b2i(e.S("state") == "queued")
		if e.I("parent_id") == 0 {
			answered += b2i(e.S("status") == "answered")
			skipped += b2i(e.S("status") == "skipped")
		}
	}
	jobs, _ := s.a.DB.All("SELECT asked_id,kind,status,tries,note FROM jobs WHERE interview_id=? AND status IN('queued','running') ORDER BY id", iv.I("id"))
	busy := map[int64]Row{}
	for _, j := range jobs {
		busy[j.I("asked_id")] = j
	}
	task, _ := s.a.DB.One("SELECT a.title,a.due,k.name AS class FROM assignments a JOIN classes k ON k.id=a.class_id WHERE a.id=?", iv.I("assignment_id"))
	title := iv.S("role")
	if rel == "coach" {
		title = iv.S("person") + ": " + title
	}
	coach := ""
	if iv.I("coach_id") > 0 {
		u, _ := s.a.DB.One("SELECT name FROM users WHERE id=?", iv.I("coach_id"))
		coach = u.S("name")
	}
	return c.Render("report", Row{"Title": title, "Iv": iv, "Es": view(es), "Own": rel == "own", "Waiting": waiting, "Answered": answered, "Skipped": skipped, "Avg": average(es), "Busy": busy, "Task": task, "Coach": coach, "Base": s.a.Cfg.BaseURL, "Minutes": (iv.I("clock") + 30) / 60, "Name": nameOf(kinds, iv.S("kind")), "Lang": langName(iv.S("lang"))})
}

func (s *service) reportRoutes() {
	a := s.a
	a.Member("POST /app/interviews/{id}/transcript", "editor", func(c *ctx) error {
		iv, err := s.mine(c, c.ID("id"))
		if err != nil {
			return err
		}
		text, q := cut(12000, tidyText(c.F("text"))), num(c.F("q"))
		if iv.S("status") != "done" {
			return oops("Finish the interview first.")
		}
		if text == "" {
			return oops("The answer cannot be empty.")
		}
		err = s.tx(func(t *sql.Tx) error {
			n, err := changed(t, "UPDATE asked SET answer=?,state='queued',edited=1,model_note='' WHERE id=? AND interview_id=? AND status='answered' AND answer<>?", text, q, iv.I("id"), text)
			if err != nil || n == 0 {
				return err
			}
			return enqueue(t, c.WSID(), iv.I("id"), q, "judge")
		})
		if err != nil {
			return err
		}
		s.poke()
		return c.Go(fmt.Sprintf("%s#q%d", at(iv.I("id")), q), "Saved. The feedback is worked out again.")
	})
	a.Member("POST /app/interviews/{id}/comments", "editor", s.comment)
	a.Member("POST /app/interviews/{id}/comments/{cid}/delete", "editor", func(c *ctx) error {
		iv, _, err := s.open(c, c.ID("id"))
		if err != nil {
			return err
		}
		n, err := a.DB.Changed("DELETE FROM comments WHERE id=? AND interview_id=? AND user_id=?", c.ID("cid"), iv.I("id"), c.UID())
		if err != nil {
			return err
		}
		if n == 0 {
			return platform.ErrForbidden
		}
		s.changed(c.WSID(), iv.I("id"))
		return c.Go(at(iv.I("id")), "Comment deleted.")
	})
	a.Member("POST /app/interviews/{id}/coaches", "editor", func(c *ctx) error {
		iv, err := s.mine(c, c.ID("id"))
		if err != nil {
			return err
		}
		on := b2i(c.F("on") == "1")
		if _, err := a.DB.Run("UPDATE interviews SET coaches=? WHERE id=?", on, iv.I("id")); err != nil {
			return err
		}
		if on == 1 {
			a.NotifyWorkspace(c.WSID(), "manager", c.User.S("name")+" shows you an interview: "+iv.S("role"), at(iv.I("id")))
			return c.Go(at(iv.I("id")), "Your coaches can now read this report and hear the recordings.")
		}
		return c.Go(at(iv.I("id")), "Your coaches can no longer open this report.")
	})
	a.Member("POST /app/interviews/{id}/share", "editor", func(c *ctx) error {
		iv, err := s.mine(c, c.ID("id"))
		if err != nil {
			return err
		}
		if iv.S("status") != "done" {
			return oops("Finish the interview first.")
		}
		if c.F("on") != "1" {
			if _, err := a.DB.Run("UPDATE interviews SET share_token='' WHERE id=?", iv.I("id")); err != nil {
				return err
			}
			c.Audit("report.unshare", iv.S("id"))
			return c.Go(at(iv.I("id")), "The link no longer works.")
		}
		tok := iv.S("share_token")
		if tok == "" {
			tok = platform.Token(18)
		}
		if _, err := a.DB.Run("UPDATE interviews SET share_token=?,share_text=? WHERE id=?", tok, b2i(c.F("text") == "1"), iv.I("id")); err != nil {
			return err
		}
		c.Audit("report.share", iv.S("id"))
		return c.Go(at(iv.I("id")), "The link is ready. Everybody who has it can read the report until you switch it off.")
	})
	a.Public("GET /r/{token}", func(c *ctx) error {
		if !a.Allow("share:"+c.IP(), 120, 60e9) {
			return oops("Too many requests. Try again in a minute.")
		}
		tok := c.R.PathValue("token")
		if len(tok) != 36 {
			return platform.ErrNotFound
		}
		iv, err := a.DB.One("SELECT i.*,u.name AS person,w.name AS centre FROM interviews i JOIN users u ON u.id=i.user_id JOIN workspaces w ON w.id=i.workspace_id WHERE i.share_token=? AND i.status='done'", tok)
		if err != nil {
			return err
		}
		if iv == nil {
			return platform.ErrNotFound
		}
		es := s.entries(iv, false)
		c.W.Header().Set("X-Robots-Tag", "noindex")
		c.W.Header().Set("Referrer-Policy", "no-referrer")
		return c.Render("shared", Row{"Title": "Practice report", "Iv": iv, "Es": view(es), "Avg": average(es), "Minutes": (iv.I("clock") + 30) / 60, "Name": nameOf(kinds, iv.S("kind"))})
	})
}

func (s *service) comment(c *ctx) error {
	iv, rel, err := s.open(c, c.ID("id"))
	if err != nil {
		return err
	}
	q, _ := s.a.DB.One("SELECT * FROM asked WHERE id=? AND interview_id=?", num(c.F("q")), iv.I("id"))
	if q == nil || iv.S("status") != "done" {
		return platform.ErrNotFound
	}
	body := cut(2000, c.F("body"))
	if body == "" {
		return oops("Write a comment first.")
	}
	r := Row{"workspace_id": c.WSID(), "interview_id": iv.I("id"), "asked_id": q.I("id"), "body": body, "user_id": c.UID(), "created_at": platform.Now()}
	if v := c.F("quote"); v != "" {
		quote := findQuote(q.S("answer"), v)
		if quote == "" || utf8.RuneCountInString(quote) > 600 {
			return oops("Mark a passage that stands in the answer.")
		}
		r["quote"] = quote
	}
	if v := c.F("at"); v != "" {
		t, _ := s.a.DB.One("SELECT id,secs FROM takes WHERE id=? AND asked_id=? AND gone=0", num(c.F("take")), q.I("id"))
		sec, ok := parseClock(v)
		if t == nil || !ok || sec > t.I("secs")+5 {
			return oops("The time must lie inside the recording, for example 0:42.")
		}
		r["take_id"], r["at"] = t.I("id"), sec
	}
	if _, err := s.a.DB.Insert("comments", r); err != nil {
		return err
	}
	link := fmt.Sprintf("%s#q%d", at(iv.I("id")), q.I("id"))
	if rel == "coach" {
		s.a.Notify(iv.I("user_id"), c.User.S("name")+" commented on your answer", link)
	} else {
		rs, _ := s.a.DB.All("SELECT DISTINCT user_id FROM comments WHERE interview_id=? AND user_id<>?", iv.I("id"), c.UID())
		for _, u := range rs {
			s.a.Notify(u.I("user_id"), c.User.S("name")+" replied to your comment", link)
		}
	}
	s.changed(c.WSID(), iv.I("id"))
	return c.Go(link, "Comment saved.")
}

// parseClock reads 42 or 1:05 as seconds.
func parseClock(v string) (int64, bool) {
	p := strings.Split(strings.TrimSpace(v), ":")
	if len(p) > 2 || slices.ContainsFunc(p, func(x string) bool { return x == "" || strings.Trim(x, "0123456789") != "" || len(x) > 4 }) {
		return 0, false
	}
	if len(p) == 1 {
		return num(p[0]), true
	}
	return num(p[0])*60 + num(p[1]), num(p[1]) < 60
}
