package app

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"hash/fnv"
	"html/template"
	"math"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/imranbru99/interview-practice-app-source-code/internal/platform"
)

const weakBelow = 65 // a question scored lower than this comes back for practice

// Card is the memory of one weak question: how often it went well and when it is due again.
type Card struct{ Reps, Lapses, Days, Ease int }

// Next moves a card after an answer. A good answer stretches the pause, a weak one starts again.
func (c Card) Next(score int) Card {
	if c.Ease == 0 {
		c.Ease = 230
	}
	switch {
	case score < 50:
		c.Reps, c.Lapses, c.Days, c.Ease = 0, c.Lapses+1, 1, max(130, c.Ease-20)
	case score < weakBelow:
		c.Days, c.Ease = min(max(2, c.Days), 7), max(130, c.Ease-10)
	default:
		c.Reps++
		switch c.Reps {
		case 1:
			c.Days = 3
		case 2:
			c.Days = 7
		default:
			c.Days = min(180, max(c.Days+1, c.Days*c.Ease/100))
		}
		if score >= 85 {
			c.Ease = min(300, c.Ease+10)
		}
	}
	return c
}

func (s *service) practiceRoutes() {
	a := s.a
	a.Member("GET /app/practice", "editor", s.practice)
	a.Member("POST /app/practice/start", "editor", s.startDrill)
	a.Member("POST /app/practice/pick", "editor", s.pickAnswer)
	a.Member("POST /app/practice/{id}/forget", "editor", func(c *ctx) error {
		if _, err := a.DB.Run("DELETE FROM cards WHERE id=? AND workspace_id=? AND user_id=?", c.ID("id"), c.WSID(), c.UID()); err != nil {
			return err
		}
		return c.Go("/app/practice", "The question will not come back.")
	})
	a.Member("GET /app/progress", "editor", s.progress)
	a.Member("GET /app/stories", "editor", s.stories)
	a.Member("GET /app/stories/new", "editor", func(c *ctx) error { return s.storyForm(c, Row{}) })
	a.Member("GET /app/stories/{id}", "editor", func(c *ctx) error {
		r, err := s.story(c)
		if err != nil {
			return err
		}
		return s.storyForm(c, r)
	})
	a.Member("POST /app/stories", "editor", s.saveStory)
	a.Member("POST /app/stories/{id}", "editor", s.saveStory)
	a.Member("POST /app/stories/{id}/delete", "editor", func(c *ctx) error {
		r, err := s.story(c)
		if err != nil {
			return err
		}
		if _, err := a.DB.Run("DELETE FROM stories WHERE id=?", r.I("id")); err != nil {
			return err
		}
		return c.Go("/app/stories", "Story deleted.")
	})
}

// Quiz is a choice question as the drill shows it.
type Quiz struct {
	Row
	Options []string
	Pick    int
	Done    bool
	OK      bool
}

const drillSize = 5

// drill returns today's choice questions. They are fixed once a day: wrong ones first, then the
// subjects of the person's own interviews, then the rest in an order that differs from day to day.
func (s *service) drill(ws int64, u Row) ([]Quiz, error) {
	uid, day := u.I("id"), today(u)
	d, err := s.a.DB.One("SELECT ids FROM drills WHERE workspace_id=? AND user_id=? AND day=?", ws, uid, day)
	if err != nil {
		return nil, err
	}
	if d == nil {
		bank, err := s.a.DB.All("SELECT id,tags,kind FROM bank WHERE kind IN('choice','code') AND off=0 AND (workspace_id=0 OR workspace_id=?)", ws)
		if err != nil || len(bank) == 0 {
			return nil, err
		}
		last := map[int64]Row{}
		ps, _ := s.a.DB.All("SELECT bank_id,ok,day FROM picks WHERE workspace_id=? AND user_id=? ORDER BY day", ws, uid)
		for _, p := range ps {
			last[p.I("bank_id")] = p
		}
		text := ""
		is, _ := s.a.DB.All("SELECT role,job FROM interviews WHERE workspace_id=? AND user_id=? ORDER BY id DESC LIMIT 5", ws, uid)
		for _, i := range is {
			text += i.S("role") + " . " + i.S("job") + " . "
		}
		near := map[string]bool{}
		for _, k := range readSkills("", text, "") {
			near[k.Tag] = true
		}
		val := func(b Row) int {
			h := fnv.New32a()
			fmt.Fprintf(h, "%s/%d/%d", day, uid, b.I("id"))
			v := int(h.Sum32() % 100)
			for _, t := range strings.Split(b.S("tags"), ",") {
				if near[t] {
					v += 200
					break
				}
			}
			if p := last[b.I("id")]; p != nil {
				if p.B("ok") {
					v -= 400
				} else {
					v += 500
				}
			}
			return v
		}
		sort.SliceStable(bank, func(i, j int) bool { return val(bank[i]) > val(bank[j]) })
		ids := []int64{}
		for _, b := range bank[:min(drillSize, len(bank))] {
			ids = append(ids, b.I("id"))
		}
		if _, err := s.a.DB.Run("INSERT INTO drills(workspace_id,user_id,day,ids) VALUES(?,?,?,?) ON CONFLICT DO NOTHING", ws, uid, day, toJSON(ids)); err != nil {
			return nil, err
		}
		if d, err = s.a.DB.One("SELECT ids FROM drills WHERE workspace_id=? AND user_id=? AND day=?", ws, uid, day); err != nil || d == nil {
			return nil, err
		}
	}
	ids, out := []int64{}, []Quiz{}
	_ = json.Unmarshal([]byte(d.S("ids")), &ids)
	for _, id := range ids {
		b, _ := s.a.DB.One("SELECT * FROM bank WHERE id=? AND (workspace_id=0 OR workspace_id=?)", id, ws)
		if b == nil {
			continue
		}
		q := Quiz{Row: b, Pick: -1}
		_ = json.Unmarshal([]byte(b.S("options")), &q.Options)
		if p, _ := s.a.DB.One("SELECT * FROM picks WHERE workspace_id=? AND user_id=? AND day=? AND bank_id=?", ws, uid, day, id); p != nil {
			q.Pick, q.Done, q.OK = int(p.I("pick")), true, p.B("ok")
		}
		out = append(out, q)
	}
	return out, nil
}

func (s *service) practice(c *ctx) error {
	qs, err := s.drill(c.WSID(), c.User)
	if err != nil {
		return err
	}
	day := today(c.User)
	cards, err := s.a.DB.All("SELECT * FROM cards WHERE workspace_id=? AND user_id=? ORDER BY due,last_score", c.WSID(), c.UID())
	if err != nil {
		return err
	}
	due, later := []Row{}, []Row{}
	for _, k := range cards {
		if k.S("due") <= day {
			due = append(due, k)
		} else {
			later = append(later, k)
		}
	}
	var now *Quiz
	done, right := 0, 0
	for i := range qs {
		if qs[i].Done {
			done++
			right += b2i(qs[i].OK)
		} else if now == nil {
			now = &qs[i]
		}
	}
	d := Row{"Title": "Practice", "Done": done, "Right": right, "Due": due, "Later": later, "Streak": s.streak(c.WSID(), c.User), "Today": day}
	if id := num(c.F("shown")); id > 0 { // the explanation of the question that was just answered
		for i := range qs {
			if qs[i].I("id") == id && qs[i].Done {
				d["Shown"] = qs[i].Row
			}
		}
	}
	show := func(q *Quiz) Row {
		if q == nil {
			return nil
		}
		r := q.Row
		r["Options"], r["Pick"], r["Done"], r["OK"], r["Correct"] = q.Options, q.Pick, q.Done, q.OK, int(q.I("correct"))
		return r
	}
	qv := []Row{}
	for i := range qs {
		qv = append(qv, show(&qs[i]))
	}
	d["Quiz"], d["Now"] = qv, show(now)
	return c.Render("practice", d)
}

func (s *service) pickAnswer(c *ctx) error {
	id, pick := num(c.F("q")), num(c.F("pick"))
	qs, err := s.drill(c.WSID(), c.User)
	if err != nil {
		return err
	}
	i := slices.IndexFunc(qs, func(q Quiz) bool { return q.I("id") == id })
	if i < 0 {
		return c.Go("/app/practice", "A new day has begun, here are new questions.")
	}
	if c.F("pick") == "" || pick < 0 || int(pick) >= len(qs[i].Options) {
		return oops("Choose an answer.")
	}
	if _, err := s.a.DB.Run("INSERT INTO picks(workspace_id,user_id,day,bank_id,pick,ok,created_at) VALUES(?,?,?,?,?,?,?) ON CONFLICT DO NOTHING", c.WSID(), c.UID(), today(c.User), id, pick, b2i(pick == qs[i].I("correct")), platform.Now()); err != nil {
		return err
	}
	return c.Go(fmt.Sprintf("/app/practice?shown=%d", id), "")
}

// startDrill makes a short interview of the questions that are due.
func (s *service) startDrill(c *ctx) error {
	open, _ := s.a.DB.One("SELECT id FROM interviews WHERE workspace_id=? AND user_id=? AND mode='drill' AND status IN('running','paused','plan') ORDER BY id DESC LIMIT 1", c.WSID(), c.UID())
	if open != nil {
		return c.Go(at(open.I("id")), "You have already begun this practice round.")
	}
	q, args := "SELECT * FROM cards WHERE workspace_id=? AND user_id=? AND due<=? ORDER BY due,last_score LIMIT 3", []any{c.WSID(), c.UID(), today(c.User)}
	if id := num(c.F("card")); id > 0 {
		q, args = "SELECT * FROM cards WHERE workspace_id=? AND user_id=? AND id=?", []any{c.WSID(), c.UID(), id}
	}
	cards, err := s.a.DB.All(q, args...)
	if err != nil {
		return err
	}
	if len(cards) == 0 {
		return oops("Nothing is due today.")
	}
	plan, secs := []Item{}, 0
	for _, k := range cards {
		if k.S("lang") != cards[0].S("lang") {
			continue // one round, one language
		}
		it := itemOf(k, fmt.Sprintf("Your last answer had %d points.", k.I("last_score")))
		it.BankID = k.I("bank_id")
		plan, secs = append(plan, it), secs+it.Secs
	}
	l, _ := s.a.DB.One("SELECT cv FROM last_input WHERE workspace_id=? AND user_id=?", c.WSID(), c.UID())
	id, err := s.store(c.WSID(), c.UID(), Spec{Role: "Weak questions", Level: "mid", Lang: cards[0].S("lang"), Kind: "mixed", Style: "balanced", Minutes: max(1, secs/60), CV: l.S("cv")}, plan, "", Row{"mode": "drill", "follow": 0})
	if err != nil {
		return err
	}
	now := platform.Now()
	if err := s.tx(func(t *sql.Tx) error {
		if _, err := t.Exec("UPDATE interviews SET status='running',started_at=?,seen=? WHERE id=?", now, now, id); err != nil {
			return err
		}
		return advance(t, id, now)
	}); err != nil {
		return err
	}
	return c.Go(at(id)+"/room", "")
}

// streak counts the days in a row with an answer or a drill, ending today or yesterday.
func (s *service) streak(ws int64, u Row) int {
	z, days := zone(u), map[string]bool{}
	rs, _ := s.a.DB.All("SELECT answered_at AS t FROM asked q JOIN interviews i ON i.id=q.interview_id WHERE i.workspace_id=?1 AND i.user_id=?2 AND answered_at>0 UNION ALL SELECT created_at FROM picks WHERE workspace_id=?1 AND user_id=?2", ws, u.I("id"))
	for _, r := range rs {
		days[time.Unix(r.I("t"), 0).In(z).Format("2006-01-02")] = true
	}
	d, n := time.Now().In(z), 0
	if !days[d.Format("2006-01-02")] {
		d = d.AddDate(0, 0, -1)
	}
	for days[d.Format("2006-01-02")] {
		n++
		d = d.AddDate(0, 0, -1)
	}
	return n
}

// competencies that a story can stand for, with the names people see.
var fits = []Choice{{"teamwork", "Teamwork", ""}, {"organisation", "Planning and deadlines", ""}, {"ownership", "Mistakes and ownership", ""}, {"results", "Something you are proud of", ""}, {"resilience", "Pressure and setbacks", ""}, {"learning", "Learning and feedback", ""}, {"leadership", "Leading others", ""}, {"service", "Customers", ""}, {"initiative", "Own ideas", ""}, {"adaptability", "Change", ""}, {"analysis", "Decisions with numbers", ""}, {"integrity", "Right and wrong", ""}}

// Story is an example from the person's own life.
type Story struct {
	Row
	Fits    []string
	Missing []string
	Qs      []Row
}

func (s *service) story(c *ctx) (Row, error) {
	r, err := s.a.DB.One("SELECT * FROM stories WHERE id=? AND workspace_id=? AND user_id=?", c.ID("id"), c.WSID(), c.UID())
	if err == nil && r == nil {
		err = platform.ErrNotFound
	}
	return r, err
}

func (s *service) stories(c *ctx) error {
	rs, err := s.a.DB.All("SELECT * FROM stories WHERE workspace_id=? AND user_id=? ORDER BY updated_at DESC", c.WSID(), c.UID())
	if err != nil {
		return err
	}
	out, covered := []Row{}, map[string]int{}
	for _, r := range rs {
		st := Story{Row: r}
		for _, f := range fits {
			if slices.Contains(strings.Split(r.S("fits"), ","), f.Key) {
				st.Fits = append(st.Fits, f.Name)
				covered[f.Key]++
			}
		}
		for i, k := range []string{"situation", "task", "action", "result"} {
			if r.S(k) == "" {
				st.Missing = append(st.Missing, strings.ToLower(partNames[i]))
			}
		}
		if r.S("result") != "" && !anyDigit(r.S("result")) {
			st.Missing = append(st.Missing, "a number in the result")
		}
		st.Qs, _ = s.a.DB.All("SELECT b.text FROM story_links l JOIN bank b ON b.id=l.bank_id WHERE l.story_id=?", r.I("id"))
		r["Fits"], r["Missing"], r["Qs"] = st.Fits, st.Missing, st.Qs
		out = append(out, r)
	}
	open := []Choice{}
	for _, f := range fits {
		if covered[f.Key] == 0 {
			open = append(open, f)
		}
	}
	return c.Render("stories", Row{"Title": "Stories", "Rows": out, "Open": open, "Covered": len(fits) - len(open), "All": len(fits)})
}

func (s *service) storyForm(c *ctx, r Row) error {
	linked := map[int64]bool{}
	ls, _ := s.a.DB.All("SELECT bank_id FROM story_links WHERE story_id=?", r.I("id"))
	for _, l := range ls {
		linked[l.I("bank_id")] = true
	}
	qs, err := s.a.DB.All("SELECT id,text,competency FROM bank WHERE kind='behavioural' AND off=0 AND (workspace_id=0 OR workspace_id=?) ORDER BY lang='en' DESC,competency,id", c.WSID())
	if err != nil {
		return err
	}
	title := "New story"
	if r.I("id") > 0 {
		title = r.S("title")
	}
	return c.Render("story", Row{"Title": title, "Story": r, "Fits": fits, "Has": strings.Split(r.S("fits"), ","), "Qs": qs, "Linked": linked})
}

func (s *service) saveStory(c *ctx) error {
	id := c.ID("id")
	if id > 0 {
		if _, err := s.story(c); err != nil {
			return err
		}
	}
	title := cut(140, c.F("title"))
	if title == "" {
		return oops("Give the story a short title.")
	}
	fs := []string{}
	for _, f := range fits {
		if slices.Contains(c.R.Form["fits"], f.Key) {
			fs = append(fs, f.Key)
		}
	}
	err := s.tx(func(t *sql.Tx) (err error) {
		r := []any{title, cut(2000, c.F("situation")), cut(2000, c.F("task")), cut(3000, c.F("action")), cut(2000, c.F("result")), strings.Join(fs, ","), platform.Now()}
		if id == 0 {
			if txInt(t, "SELECT COUNT(*) FROM stories WHERE workspace_id=? AND user_id=?", c.WSID(), c.UID()) >= 200 {
				return oops("You can keep up to 200 stories.")
			}
			var res sql.Result
			if res, err = t.Exec("INSERT INTO stories(title,situation,task,action,result,fits,updated_at,created_at,workspace_id,user_id) VALUES(?,?,?,?,?,?,?,?,?,?)", append(r, platform.Now(), c.WSID(), c.UID())...); err != nil {
				return err
			}
			id, _ = res.LastInsertId()
		} else if _, err = t.Exec("UPDATE stories SET title=?,situation=?,task=?,action=?,result=?,fits=?,updated_at=? WHERE id=? AND user_id=?", append(r, id, c.UID())...); err != nil {
			return err
		}
		if _, err = t.Exec("DELETE FROM story_links WHERE story_id=?", id); err != nil {
			return err
		}
		for _, q := range c.R.Form["questions"] {
			if _, err = t.Exec("INSERT INTO story_links(story_id,bank_id) SELECT ?,id FROM bank WHERE id=? AND (workspace_id=0 OR workspace_id=?) ON CONFLICT DO NOTHING", id, num(q), c.WSID()); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	return c.Go("/app/stories", "Story saved.")
}

// storiesFor finds the person's stories for a question: chosen ones first, then those with the same subject.
func (s *service) storiesFor(ws, user int64, q Row) []Row {
	rs, _ := s.a.DB.All(`SELECT s.*, EXISTS(SELECT 1 FROM story_links l WHERE l.story_id=s.id AND l.bank_id=?1 AND ?1>0) AS linked FROM stories s WHERE s.workspace_id=?2 AND s.user_id=?3
		AND (linked OR ?4<>'' AND instr(','||s.fits||',', ','||?4||',')>0) ORDER BY linked DESC, s.updated_at DESC LIMIT 3`, q.I("bank_id"), ws, user, q.S("competency"))
	return rs
}

// Week is one column of the practice chart.
type Week struct {
	Label   string
	Minutes int64
}

// Skillbar compares the first and the latest results of one line of feedback.
type Skillbar struct {
	Name       string
	Was, Is, N int
}

func (s *service) progress(c *ctx) error {
	is, err := s.a.DB.All("SELECT id,role,kind,mode,score,clock,finished_at FROM interviews WHERE workspace_id=? AND user_id=? AND status='done' AND score>=0 ORDER BY finished_at,id", c.WSID(), c.UID())
	if err != nil {
		return err
	}
	z := zone(c.User)
	now := time.Now().In(z)
	monday := now.AddDate(0, 0, -((int(now.Weekday()) + 6) % 7))
	weeks := make([]Week, 10)
	for i := range weeks {
		weeks[i].Label = monday.AddDate(0, 0, -7*(9-i)).Format("2 Jan")
	}
	total := int64(0)
	ps := []platform.Point{}
	for _, r := range is {
		total += r.I("clock")
		d := time.Unix(r.I("finished_at"), 0).In(z)
		first := time.Date(monday.Year(), monday.Month(), monday.Day(), 0, 0, 0, 0, time.UTC)
		day := time.Date(d.Year(), d.Month(), d.Day(), 0, 0, 0, 0, time.UTC)
		if w := 9 + int(math.Floor(day.Sub(first).Hours()/168)); w >= 0 && w < 10 {
			weeks[w].Minutes += r.I("clock") // seconds until the chart is drawn
		}
		ps = append(ps, platform.Point{Label: d.Format("2 Jan") + ", " + r.S("role"), N: r.I("score")})
	}
	bars := []platform.Point{}
	for _, w := range weeks {
		bars = append(bars, platform.Point{Label: w.Label, N: (w.Minutes + 30) / 60})
	}
	picks, _ := s.a.DB.One("SELECT COUNT(*) AS n, COALESCE(SUM(ok),0) AS ok FROM picks WHERE workspace_id=? AND user_id=?", c.WSID(), c.UID())
	settled := s.a.DB.Int("SELECT COUNT(*) FROM cards WHERE workspace_id=? AND user_id=? AND days>=30", c.WSID(), c.UID())
	return c.Render("progress", Row{"Title": "Progress", "Chart": scoreLine(ps), "Weeks": platform.Bars(bars), "N": len(is), "Total": total / 60, "Skills": s.skillBars(c.WSID(), "i.user_id=?", c.UID()), "Picks": picks, "Cards": s.a.DB.Int("SELECT COUNT(*) FROM cards WHERE workspace_id=? AND user_id=?", c.WSID(), c.UID()), "Settled": settled, "Streak": s.streak(c.WSID(), c.User)})
}

// skillBars averages each line of feedback over the first and the last ten answers. where comes from code.
func (s *service) skillBars(ws int64, where string, args ...any) []Skillbar {
	rs, _ := s.a.DB.All("SELECT q.verdict FROM asked q JOIN interviews i ON i.id=q.interview_id WHERE i.workspace_id=? AND "+where+" AND q.parent_id=0 AND q.state='done' AND q.verdict<>'' ORDER BY q.answered_at", append([]any{ws}, args...)...)
	all := map[string][]int{}
	for _, r := range rs {
		var v Verdict
		if json.Unmarshal([]byte(r.S("verdict")), &v) == nil {
			for _, m := range v.Marks {
				all[m.Key] = append(all[m.Key], m.Score*25)
			}
		}
	}
	mean := func(l []int) int {
		n := 0
		for _, x := range l {
			n += x
		}
		return (n + len(l)/2) / max(1, len(l))
	}
	out := []Skillbar{}
	for _, k := range []string{"answer", "structure", "detail", "own", "length", "clear", "linking", "vocabulary", "pace"} {
		if l := all[k]; len(l) > 0 {
			half := min(10, (len(l)+1)/2)
			out = append(out, Skillbar{markNames[k], mean(l[:half]), mean(l[len(l)-half:]), len(l)})
		}
	}
	return out
}

// scoreLine draws the scores of the interviews in order.
func scoreLine(ps []platform.Point) template.HTML {
	if len(ps) < 2 {
		return ""
	}
	if len(ps) > 40 {
		ps = ps[len(ps)-40:]
	}
	var b strings.Builder
	b.WriteString(`<svg class="line-chart" viewBox="0 0 700 220" role="img" aria-label="Score of each interview">`)
	for _, y := range []int{0, 25, 50, 75, 100} {
		fmt.Fprintf(&b, `<line class="grid" x1="34" x2="690" y1="%d" y2="%d"/><text class="ax" x="28" y="%d">%d</text>`, 200-y*18/10, 200-y*18/10, 204-y*18/10, y)
	}
	x := func(i int) float64 { return 46 + float64(i)*632/float64(len(ps)-1) }
	y := func(n int64) float64 { return 200 - float64(n)*1.8 }
	pts := []string{}
	for i, p := range ps {
		pts = append(pts, fmt.Sprintf("%.1f,%.1f", x(i), y(p.N)))
	}
	fmt.Fprintf(&b, `<polyline points="%s"/>`, strings.Join(pts, " "))
	for i, p := range ps {
		fmt.Fprintf(&b, `<circle cx="%.1f" cy="%.1f" r="5"><title>%s: %d</title></circle>`, x(i), y(p.N), template.HTMLEscapeString(p.Label), p.N)
	}
	fmt.Fprintf(&b, `<text class="v" x="%.1f" y="%.1f">%d</text><text class="v" x="%.1f" y="%.1f">%d</text></svg>`, x(0), y(ps[0].N)-12, ps[0].N, x(len(ps)-1), y(ps[len(ps)-1].N)-12, ps[len(ps)-1].N)
	return template.HTML(b.String())
}

// dashboard shows a candidate the next step, a coach the classes, and a viewer the class reports.
func (s *service) dashboard(c *ctx) (string, Row, error) {
	d := Row{"Title": "Today", "Staff": c.Can("manager")}
	if !c.Can("editor") || c.Can("manager") {
		cs, err := s.classRows(c.WSID(), false)
		if err != nil {
			return "", nil, err
		}
		d["Classes"] = cs
	}
	if c.Can("manager") {
		d["Fresh"], _ = s.a.DB.All(`SELECT i.id,i.role,i.score,i.finished_at,i.mode,u.name AS person,a.title,(SELECT COUNT(*) FROM comments m WHERE m.interview_id=i.id) AS notes FROM interviews i JOIN users u ON u.id=i.user_id LEFT JOIN assignments a ON a.id=i.assignment_id
			WHERE i.workspace_id=? AND i.status='done' AND i.user_id<>? AND (i.assignment_id>0 OR i.mode='live' OR i.coaches=1) ORDER BY i.finished_at DESC LIMIT 8`, c.WSID(), c.UID())
		d["Live"], _ = s.a.DB.All("SELECT i.id,i.role,i.status,u.name AS person FROM interviews i JOIN users u ON u.id=i.user_id WHERE i.workspace_id=? AND i.mode='live' AND i.status IN('lobby','running')", c.WSID())
		d["Queue"] = s.a.DB.Int("SELECT COUNT(*) FROM jobs WHERE workspace_id=? AND status IN('queued','running')", c.WSID())
	}
	if !c.Can("editor") {
		return "dash", d, nil
	}
	qs, err := s.drill(c.WSID(), c.User)
	if err != nil {
		return "", nil, err
	}
	done := 0
	for _, q := range qs {
		done += b2i(q.Done)
	}
	last, _ := s.a.DB.One("SELECT * FROM interviews WHERE workspace_id=? AND user_id=? AND status='done' AND score>=0 AND mode<>'drill' ORDER BY finished_at DESC LIMIT 1", c.WSID(), c.UID())
	if last != nil {
		var worst Row
		w := 101
		for _, q := range s.asked(last.I("id")) {
			if q.I("parent_id") == 0 && q.S("state") == "done" && int(q.I("score")) < w {
				w, worst = int(q.I("score")), q
			}
		}
		if worst != nil {
			var v Verdict
			_ = json.Unmarshal([]byte(worst.S("verdict")), &v)
			d["Worst"], d["Verdict"] = worst, v
		}
	}
	d["Mine"], d["Drill"], d["DrillDone"], d["Last"], d["Tasks"], d["Streak"] = true, len(qs), done, last, slices.DeleteFunc(s.tasksOf(c.WSID(), c.User), func(t Row) bool { return t.B("done") }), s.streak(c.WSID(), c.User)
	d["Due"], _ = s.a.DB.All("SELECT id,text,last_score,due FROM cards WHERE workspace_id=? AND user_id=? AND due<=? ORDER BY due,last_score LIMIT 3", c.WSID(), c.UID(), today(c.User))
	d["Open"], _ = s.a.DB.All("SELECT i.id,i.role,i.status,i.mode,(SELECT COUNT(*) FROM asked q WHERE q.interview_id=i.id AND q.status IN('open','now')) AS togo FROM interviews i WHERE i.workspace_id=? AND i.user_id=? AND i.status IN('plan','running','paused','lobby') ORDER BY i.id DESC LIMIT 3", c.WSID(), c.UID())
	is, _ := s.a.DB.All("SELECT role,score,finished_at FROM interviews WHERE workspace_id=? AND user_id=? AND status='done' AND score>=0 ORDER BY finished_at DESC LIMIT 12", c.WSID(), c.UID())
	slices.Reverse(is)
	ps := []platform.Point{}
	for _, r := range is {
		ps = append(ps, platform.Point{Label: r.S("role"), N: r.I("score")})
	}
	d["Chart"] = scoreLine(ps)
	return "dash", d, nil
}
