package app

import (
	"encoding/csv"
	"encoding/json"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/imranbru99/interview-practice-app-source-code/internal/platform"
)

// classRows lists classes with the figures of their open work.
func (s *service) classRows(ws int64, closed bool) ([]Row, error) {
	rs, err := s.a.DB.All(`SELECT k.*, (SELECT COUNT(*) FROM class_people p JOIN members m ON m.user_id=p.user_id AND m.workspace_id=k.workspace_id WHERE p.class_id=k.id) AS people,
		(SELECT COUNT(*) FROM assignments a WHERE a.class_id=k.id) AS tasks FROM classes k WHERE k.workspace_id=? AND (k.closed=0 OR ?) ORDER BY k.closed,k.name`, ws, closed)
	if err != nil {
		return nil, err
	}
	for _, r := range rs {
		rep, err := s.classReport(ws, r.I("id"))
		if err != nil {
			return nil, err
		}
		r["done"], r["expected"], r["late"], r["average"] = int64(rep.Done), int64(rep.Expected), int64(rep.Missing), int64(rep.Average)
	}
	return rs, nil
}

// Cell is the state of one person in one assignment.
type Cell struct {
	State string // done, late, missing or open
	Score int64
	ID    int64
	Tries int64
}

// Learner is one line of a class report.
type Learner struct {
	ID      int64
	Name    string
	Cells   []Cell
	Average int
	Done    int
	Minutes int64
	Weak    string
}

// ClassReport is the overview of a class. It holds no answers and no recordings.
type ClassReport struct {
	Class                            Row
	Tasks                            []Row
	People                           []Learner
	Skills                           []Skillbar
	Done, Expected, Missing, Average int
}

func (s *service) classReport(ws, id int64) (*ClassReport, error) {
	k, err := s.a.DB.One("SELECT * FROM classes WHERE id=? AND workspace_id=?", id, ws)
	if err != nil {
		return nil, err
	}
	if k == nil {
		return nil, platform.ErrNotFound
	}
	r := &ClassReport{Class: k}
	if r.Tasks, err = s.a.DB.All("SELECT * FROM assignments WHERE class_id=? AND workspace_id=? ORDER BY due,id", id, ws); err != nil {
		return nil, err
	}
	ps, err := s.a.DB.All("SELECT u.id,u.name,u.timezone FROM class_people p JOIN users u ON u.id=p.user_id JOIN members m ON m.user_id=u.id AND m.workspace_id=? WHERE p.class_id=? ORDER BY u.name", ws, id)
	if err != nil {
		return nil, err
	}
	is, err := s.a.DB.All("SELECT i.id,i.user_id,i.assignment_id,i.score,i.finished_at,i.clock FROM interviews i JOIN assignments a ON a.id=i.assignment_id WHERE a.class_id=? AND i.workspace_id=? AND i.status='done' AND EXISTS(SELECT 1 FROM asked q WHERE q.interview_id=i.id AND q.status='answered') ORDER BY i.id", id, ws)
	if err != nil {
		return nil, err
	}
	all, scored := 0, 0
	for _, p := range ps {
		l := Learner{ID: p.I("id"), Name: p.S("name")}
		sum, n := 0, 0
		for _, t := range r.Tasks {
			c := Cell{State: "open", Score: -1}
			if t.S("due") < today(p) {
				c.State = "missing"
			}
			for _, i := range is {
				if i.I("user_id") != l.ID || i.I("assignment_id") != t.I("id") {
					continue
				}
				c.Tries++
				l.Minutes += i.I("clock")
				if c.Tries == 1 { // the first finished attempt decides about the date
					c.State = "done"
					if time.Unix(i.I("finished_at"), 0).In(zone(p)).Format("2006-01-02") > t.S("due") {
						c.State = "late"
					}
				}
				if c.ID == 0 || i.I("score") >= c.Score {
					c.Score, c.ID = i.I("score"), i.I("id")
				}
			}
			r.Expected++
			switch c.State {
			case "done", "late":
				r.Done++
				l.Done++
			case "missing":
				r.Missing++
			}
			if c.Score >= 0 {
				sum, n = sum+int(c.Score), n+1
			}
			l.Cells = append(l.Cells, c)
		}
		l.Average = -1
		if n > 0 {
			l.Average = (sum + n/2) / n
			all, scored = all+l.Average, scored+1
			low := 101
			for _, b := range s.skillBars(ws, "i.user_id=? AND i.assignment_id IN(SELECT id FROM assignments WHERE class_id=?)", l.ID, id) {
				if b.Is < low {
					low, l.Weak = b.Is, b.Name
				}
			}
		}
		l.Minutes = (l.Minutes + 30) / 60
		r.People = append(r.People, l)
	}
	r.Average = -1
	if scored > 0 {
		r.Average = (all + scored/2) / scored
	}
	r.Skills = s.skillBars(ws, "i.assignment_id IN(SELECT id FROM assignments WHERE class_id=?)", id)
	sort.SliceStable(r.Skills, func(i, j int) bool { return r.Skills[i].Is < r.Skills[j].Is })
	return r, nil
}

// tasksOf lists the assignments of a person with the state of each.
func (s *service) tasksOf(ws int64, u Row) []Row {
	rs, _ := s.a.DB.All(`SELECT a.*,k.name AS class,
		(SELECT COUNT(*) FROM interviews i WHERE i.assignment_id=a.id AND i.user_id=?1 AND i.status='done') AS done,
		(SELECT i.id FROM interviews i WHERE i.assignment_id=a.id AND i.user_id=?1 AND i.status<>'done' ORDER BY i.id DESC LIMIT 1) AS started
		FROM assignments a JOIN classes k ON k.id=a.class_id AND k.closed=0 JOIN class_people p ON p.class_id=k.id AND p.user_id=?1 WHERE a.workspace_id=?2 ORDER BY done>0,a.due LIMIT 20`, u.I("id"), ws)
	day := today(u)
	for _, r := range rs {
		r["late"] = r.I("done") == 0 && r.S("due") < day
	}
	return rs
}

func classPath(id int64) string { return fmt.Sprintf("/app/classes/%d", id) }

func (s *service) coachRoutes() {
	a := s.a
	a.Member("GET /app/classes", "viewer", func(c *ctx) error {
		if c.Role == "editor" { // candidates see their own work, not the class
			return platform.ErrForbidden
		}
		rs, err := s.classRows(c.WSID(), true)
		if err != nil {
			return err
		}
		return c.Render("classes", Row{"Title": "Classes", "Rows": rs, "Write": c.Can("manager")})
	})
	a.Member("POST /app/classes", "manager", func(c *ctx) error {
		name := cut(100, c.F("name"))
		if name == "" {
			return oops("Give the class a name.")
		}
		id, err := a.DB.Insert("classes", Row{"workspace_id": c.WSID(), "name": name, "about": cut(300, c.F("about")), "created_by": c.UID(), "created_at": platform.Now()})
		if err != nil {
			return err
		}
		c.Audit("class.create", name)
		return c.Go(classPath(id), "Class created. Add people next.")
	})
	a.Member("GET /app/classes/{id}", "viewer", func(c *ctx) error {
		if c.Role == "editor" {
			return platform.ErrForbidden
		}
		r, err := s.classReport(c.WSID(), c.ID("id"))
		if err != nil {
			return err
		}
		d := Row{"Title": r.Class.S("name"), "R": r, "Write": c.Can("manager"), "Today": today(c.User), "Next": time.Now().In(zone(c.User)).AddDate(0, 0, 7).Format("2006-01-02")}
		if c.Can("manager") {
			d["Others"], _ = a.DB.All("SELECT u.id,u.name FROM members m JOIN users u ON u.id=m.user_id WHERE m.workspace_id=? AND m.role='editor' AND u.id NOT IN(SELECT user_id FROM class_people WHERE class_id=?) ORDER BY u.name", c.WSID(), r.Class.I("id"))
			d["Packs"], _ = a.DB.All("SELECT p.id,p.name,(SELECT COUNT(*) FROM bank b WHERE b.pack_id=p.id AND b.off=0 AND b.kind NOT IN('choice','code')) AS n FROM packs p WHERE p.workspace_id=? ORDER BY p.name", c.WSID())
			d["Kinds"], d["Levels"], d["Styles"], d["Languages"] = kinds, levels, styles, languages
		}
		return c.Render("class", d)
	})
	a.Member("GET /app/classes/{id}/report.csv", "viewer", func(c *ctx) error {
		if c.Role == "editor" {
			return platform.ErrForbidden
		}
		r, err := s.classReport(c.WSID(), c.ID("id"))
		if err != nil {
			return err
		}
		c.W.Header().Set("Content-Type", "text/csv; charset=utf-8")
		c.W.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="class-%d.csv"`, r.Class.I("id")))
		w := csv.NewWriter(c.W)
		head := []string{"name", "finished", "assigned", "average", "minutes", "work_on"}
		for _, t := range r.Tasks {
			head = append(head, safe(t.S("title"))+" (due "+t.S("due")+")", "score")
		}
		_ = w.Write(head)
		for _, p := range r.People {
			avg := ""
			if p.Average >= 0 {
				avg = fmt.Sprint(p.Average)
			}
			l := []string{safe(p.Name), fmt.Sprint(p.Done), fmt.Sprint(len(r.Tasks)), avg, fmt.Sprint(p.Minutes), p.Weak}
			for _, x := range p.Cells {
				sc := ""
				if x.Score >= 0 {
					sc = fmt.Sprint(x.Score)
				}
				l = append(l, x.State, sc)
			}
			_ = w.Write(l)
		}
		w.Flush()
		return w.Error()
	})
	class := func(c *ctx) (Row, error) { return a.Record("classes", c.WSID(), c.ID("id")) }
	a.Member("POST /app/classes/{id}", "manager", func(c *ctx) error {
		k, err := class(c)
		if err != nil {
			return err
		}
		if c.F("do") == "delete" {
			// finished interviews stay with the people; they only lose the link to the class
			if _, err := a.DB.Run("DELETE FROM classes WHERE id=?", k.I("id")); err != nil {
				return err
			}
			c.Audit("class.delete", k.S("name"))
			return c.Go("/app/classes", "Class deleted. The interviews stay with the people who gave them.")
		}
		name := cut(100, c.F("name"))
		if name == "" {
			return oops("Give the class a name.")
		}
		if _, err := a.DB.Run("UPDATE classes SET name=?,about=?,closed=? WHERE id=?", name, cut(300, c.F("about")), b2i(c.F("closed") == "1"), k.I("id")); err != nil {
			return err
		}
		return c.Go(classPath(k.I("id")), "Class saved.")
	})
	a.Member("POST /app/classes/{id}/people", "manager", func(c *ctx) error {
		k, err := class(c)
		if err != nil {
			return err
		}
		if out := num(c.F("remove")); out > 0 {
			if _, err := a.DB.Run("DELETE FROM class_people WHERE class_id=? AND user_id=?", k.I("id"), out); err != nil {
				return err
			}
			return c.Go(classPath(k.I("id")), "Removed from the class.")
		}
		_ = c.R.ParseForm()
		n := int64(0)
		for _, u := range c.R.Form["user"] {
			x, err := a.DB.Changed("INSERT INTO class_people(class_id,user_id,created_at) SELECT ?,user_id,? FROM members WHERE workspace_id=? AND user_id=? AND role='editor' ON CONFLICT DO NOTHING", k.I("id"), platform.Now(), c.WSID(), num(u))
			if err != nil {
				return err
			}
			if x > 0 {
				a.Notify(num(u), "You are now in the class “"+k.S("name")+"”", "/app/interviews")
			}
			n += x
		}
		if n == 0 {
			return oops("Choose somebody to add.")
		}
		return c.Go(classPath(k.I("id")), plural(n, "person", "people")+" added.")
	})
	a.Member("POST /app/classes/{id}/assignments", "manager", func(c *ctx) error {
		_, err := s.assign(c, c.ID("id"), c.F)
		if err != nil {
			return err
		}
		return c.Go(classPath(c.ID("id")), "Interview assigned. Everybody in the class was told.")
	})
	a.Member("POST /app/assignments/{id}/delete", "manager", func(c *ctx) error {
		t, err := a.Record("assignments", c.WSID(), c.ID("id"))
		if err != nil {
			return err
		}
		if _, err := a.DB.Run("DELETE FROM assignments WHERE id=?", t.I("id")); err != nil {
			return err
		}
		c.Audit("assignment.delete", t.S("title"))
		return c.Go(classPath(t.I("class_id")), "Assignment deleted.")
	})
	a.Member("POST /app/assignments/{id}/start", "editor", func(c *ctx) error {
		t, err := a.DB.One("SELECT a.* FROM assignments a JOIN class_people p ON p.class_id=a.class_id AND p.user_id=? JOIN classes k ON k.id=a.class_id AND k.closed=0 WHERE a.id=? AND a.workspace_id=?", c.UID(), c.ID("id"), c.WSID())
		if err != nil {
			return err
		}
		if t == nil {
			return platform.ErrNotFound
		}
		if o, _ := a.DB.One("SELECT id FROM interviews WHERE assignment_id=? AND user_id=? AND status<>'done'", t.I("id"), c.UID()); o != nil {
			return c.Go(at(o.I("id")), "")
		}
		l, _ := a.DB.One("SELECT cv FROM last_input WHERE workspace_id=? AND user_id=?", c.WSID(), c.UID())
		id, err := s.create(c, Spec{Role: t.S("role"), Level: t.S("level"), Lang: t.S("lang"), Kind: t.S("kind"), Style: t.S("style"), Minutes: int(t.I("minutes")), Job: t.S("job"), CV: l.S("cv")}, Row{"assignment_id": t.I("id")}, t.I("pack_id"))
		if err != nil {
			return err
		}
		return c.Go(at(id), "")
	})
}

// assign gives an interview to a class. The form and the API share it.
func (s *service) assign(c *ctx, class int64, get func(string) string) (int64, error) {
	k, err := s.a.Record("classes", c.WSID(), class)
	if err != nil {
		return 0, err
	}
	if k.B("closed") {
		return 0, oops("This class is closed.")
	}
	sp := Spec{Role: cut(120, get("role")), Level: get("level"), Lang: get("lang"), Kind: get("kind"), Style: get("style"), Minutes: int(num(get("minutes"))), Job: tidyText(get("job"))}
	if err := sp.check(); err != nil {
		return 0, err
	}
	due, title := get("due"), cut(120, get("title"))
	if _, err := time.Parse("2006-01-02", due); err != nil || due < today(c.User) {
		return 0, oops("The due date must be today or later.")
	}
	if title == "" {
		title = nameOf(kinds, sp.Kind) + ": " + sp.Role
	}
	pack := num(get("pack"))
	if pack > 0 {
		if _, err := s.a.Record("packs", c.WSID(), pack); err != nil {
			return 0, oops("This question pack does not exist.")
		}
		if s.a.DB.Int("SELECT COUNT(*) FROM bank WHERE pack_id=? AND workspace_id=? AND off=0 AND kind NOT IN('choice','code')", pack, c.WSID()) == 0 {
			return 0, oops("This question pack has no open question yet.")
		}
	}
	id, err := s.a.DB.Insert("assignments", Row{"workspace_id": c.WSID(), "class_id": class, "title": title, "note": cut(600, get("note")), "role": sp.Role, "level": sp.Level, "lang": sp.Lang, "kind": sp.Kind, "style": sp.Style, "minutes": sp.Minutes, "job": sp.Job, "pack_id": pack, "due": due, "created_by": c.UID(), "created_at": platform.Now()})
	if err != nil {
		return 0, err
	}
	ps, _ := s.a.DB.All("SELECT user_id FROM class_people WHERE class_id=?", class)
	for _, p := range ps {
		s.a.Notify(p.I("user_id"), "New interview to practise: "+title, "/app/interviews")
	}
	c.Audit("assignment.create", title)
	return id, nil
}

// remind tells people once, on the day before an assignment is due.
func (s *service) remind(now time.Time) {
	rs, _ := s.a.DB.All(`SELECT a.id,a.title,a.due,u.id AS user,u.timezone,u.email FROM assignments a JOIN classes k ON k.id=a.class_id AND k.closed=0 JOIN class_people p ON p.class_id=a.class_id JOIN users u ON u.id=p.user_id AND u.status='active' JOIN members m ON m.user_id=u.id AND m.workspace_id=a.workspace_id
		WHERE a.due>=? AND a.due<=? AND NOT EXISTS(SELECT 1 FROM interviews i WHERE i.assignment_id=a.id AND i.user_id=u.id AND i.status='done') AND NOT EXISTS(SELECT 1 FROM reminded r WHERE r.assignment_id=a.id AND r.user_id=u.id)`, now.AddDate(0, 0, -1).Format("2006-01-02"), now.AddDate(0, 0, 2).Format("2006-01-02"))
	for _, r := range rs {
		l := now.In(zone(r))
		if r.S("due") > l.AddDate(0, 0, 1).Format("2006-01-02") || r.S("due") < l.Format("2006-01-02") {
			continue
		}
		if n, err := s.a.DB.Changed("INSERT INTO reminded(assignment_id,user_id) VALUES(?,?) ON CONFLICT DO NOTHING", r.I("id"), r.I("user")); err != nil || n == 0 {
			continue
		}
		s.a.Notify(r.I("user"), "Due soon: "+r.S("title"), "/app/interviews")
		s.a.MailPrivate(r.S("email"), "Your practice interview is due soon", "“"+r.S("title")+"” is due on "+r.S("due")+".\n\n"+s.a.Cfg.BaseURL+"/app/interviews")
	}
}

// safe stops spreadsheet programs from running cell text as a formula.
func safe(s string) string {
	if s != "" && strings.ContainsAny(s[:1], "=+-@\t\r") {
		return "'" + s
	}
	return s
}

func (s *service) packRoutes() {
	a := s.a
	a.Member("GET /app/packs", "manager", func(c *ctx) error {
		rs, err := a.DB.All("SELECT p.*,u.name AS author,(SELECT COUNT(*) FROM bank b WHERE b.pack_id=p.id) AS n FROM packs p LEFT JOIN users u ON u.id=p.created_by WHERE p.workspace_id=? ORDER BY p.name", c.WSID())
		if err != nil {
			return err
		}
		kind := c.F("kind")
		built, err := a.DB.All("SELECT * FROM bank WHERE workspace_id=0 AND (?1='' OR kind=?1) ORDER BY kind,lang,id", kind)
		if err != nil {
			return err
		}
		counts, _ := a.DB.All("SELECT kind,COUNT(*) AS n FROM bank WHERE workspace_id=0 GROUP BY kind ORDER BY kind")
		return c.Render("packs", Row{"Title": "Question packs", "Rows": rs, "Built": built, "Counts": counts, "Kind": kind})
	})
	a.Member("POST /app/packs", "manager", func(c *ctx) error {
		name := cut(100, c.F("name"))
		if name == "" {
			return oops("Give the pack a name.")
		}
		id, err := a.DB.Insert("packs", Row{"workspace_id": c.WSID(), "name": name, "about": cut(300, c.F("about")), "created_by": c.UID(), "created_at": platform.Now()})
		if err != nil {
			return err
		}
		c.Audit("pack.create", name)
		return c.Go(fmt.Sprintf("/app/packs/%d", id), "Pack created.")
	})
	a.Member("GET /app/packs/{id}", "manager", func(c *ctx) error {
		p, err := a.Record("packs", c.WSID(), c.ID("id"))
		if err != nil {
			return err
		}
		qs, err := a.DB.All("SELECT * FROM bank WHERE pack_id=? AND workspace_id=? ORDER BY id", p.I("id"), c.WSID())
		if err != nil {
			return err
		}
		edit := Row{"kind": "behavioural", "level": "any", "lang": "en", "secs": int64(120)}
		for _, q := range qs {
			q["list"] = pointText(q.S("points"))
			q["choices"] = optionText(q)
			if q.I("id") == num(c.F("edit")) {
				edit = q
			}
		}
		return c.Render("pack", Row{"Title": p.S("name"), "Pack": p, "Qs": qs, "Edit": edit, "Kinds": kinds[1:], "Fits": fits, "Languages": languages, "Levels": levels, "Model": s.model(c.WSID()).Ready()})
	})
	a.Member("POST /app/packs/{id}", "manager", func(c *ctx) error {
		p, err := a.Record("packs", c.WSID(), c.ID("id"))
		if err != nil {
			return err
		}
		back := fmt.Sprintf("/app/packs/%d", p.I("id"))
		switch do, arg, _ := strings.Cut(c.F("do"), ":"); do {
		case "delete-pack":
			if _, err := a.DB.Run("DELETE FROM bank WHERE pack_id=? AND workspace_id=?", p.I("id"), c.WSID()); err != nil {
				return err
			}
			if _, err := a.DB.Run("DELETE FROM packs WHERE id=?", p.I("id")); err != nil {
				return err
			}
			c.Audit("pack.delete", p.S("name"))
			return c.Go("/app/packs", "Pack deleted. Reports keep the questions that were asked.")
		case "delete":
			if _, err := a.DB.Run("DELETE FROM bank WHERE id=? AND pack_id=? AND workspace_id=?", num(arg), p.I("id"), c.WSID()); err != nil {
				return err
			}
			return c.Go(back, "Question deleted.")
		case "off", "on":
			if _, err := a.DB.Run("UPDATE bank SET off=? WHERE id=? AND pack_id=? AND workspace_id=?", b2i(do == "off"), num(arg), p.I("id"), c.WSID()); err != nil {
				return err
			}
			return c.Go(back, "Saved.")
		case "write":
			sp := Spec{Role: cut(120, c.F("role")), Level: "mid", Lang: c.F("lang"), Kind: c.F("kind"), Style: "balanced", Minutes: 10}
			if err := sp.check(); err != nil {
				return err
			}
			its, err := s.writeQuestions(c.R.Context(), c.WSID(), sp, 5)
			if err != nil {
				return err
			}
			for _, it := range its {
				if _, err := a.DB.Insert("bank", Row{"workspace_id": c.WSID(), "pack_id": p.I("id"), "kind": it.Kind, "lang": sp.Lang, "secs": it.Secs, "text": it.Text, "points": it.Points, "follow": it.Follow, "tip": it.Tip, "off": 1, "by_model": 1, "created_at": platform.Now()}); err != nil {
					return err
				}
			}
			return c.Go(back, "The model wrote "+plural(int64(len(its)), "question", "questions")+". They are switched off until you have read them.")
		}
		q, err := questionFrom(c.F)
		if err != nil {
			return err
		}
		if err := s.saveQuestion(c.WSID(), p.I("id"), num(c.F("id")), q); err != nil {
			return err
		}
		return c.Go(back, "Question saved.")
	})
	a.Member("GET /app/packs/{id}/export.csv", "manager", func(c *ctx) error {
		p, err := a.Record("packs", c.WSID(), c.ID("id"))
		if err != nil {
			return err
		}
		qs, err := a.DB.All("SELECT * FROM bank WHERE pack_id=? AND workspace_id=? ORDER BY id", p.I("id"), c.WSID())
		if err != nil {
			return err
		}
		c.W.Header().Set("Content-Type", "text/csv; charset=utf-8")
		c.W.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="pack-%d.csv"`, p.I("id")))
		return writePack(c.W, qs)
	})
	a.Member("POST /app/packs/{id}/import", "manager", func(c *ctx) error {
		p, err := a.Record("packs", c.WSID(), c.ID("id"))
		if err != nil {
			return err
		}
		f, _, err := c.R.FormFile("file")
		if err != nil {
			return oops("Choose a CSV file.")
		}
		defer f.Close()
		qs, err := readPack(f)
		if err != nil {
			return err
		}
		added, same := 0, 0
		for _, q := range qs {
			if a.DB.Int("SELECT COUNT(*) FROM bank WHERE pack_id=? AND text=?", p.I("id"), q.Text) > 0 {
				same++
				continue
			}
			if err := s.saveQuestion(c.WSID(), p.I("id"), 0, q); err != nil {
				return err
			}
			added++
		}
		c.Audit("pack.import", fmt.Sprintf("%s: %d", p.S("name"), added))
		msg := plural(int64(added), "question", "questions") + " imported."
		if same > 0 {
			msg += " " + plural(int64(same), "was", "were") + " already there."
		}
		return c.Go(fmt.Sprintf("/app/packs/%d", p.I("id")), msg)
	})
}

var packHead = []string{"kind", "question", "key_points", "follow_up", "tip", "seconds", "level", "language", "subject", "tags", "options", "explanation", "code"}

func pointText(js string) string {
	ls := []string{}
	for _, p := range pointsOf(js) {
		ls = append(ls, p.Label+" = "+strings.Join(p.Cues, " | "))
	}
	return strings.Join(ls, "\n")
}

func optionText(q Row) string {
	os, ls := []string{}, []string{}
	_ = json.Unmarshal([]byte(q.S("options")), &os)
	for i, o := range os {
		if int64(i) == q.I("correct") {
			o = "* " + o
		}
		ls = append(ls, o)
	}
	return strings.Join(ls, "\n")
}

func writePack(out http.ResponseWriter, qs []Row) error {
	w := csv.NewWriter(out)
	_ = w.Write(packHead)
	for _, q := range qs {
		r := []string{q.S("kind"), q.S("text"), pointText(q.S("points")), q.S("follow"), q.S("tip"), q.S("secs"), q.S("level"), q.S("lang"), q.S("competency"), q.S("tags"), optionText(q), q.S("why"), q.S("code")}
		for i := range r {
			r[i] = safe(r[i])
		}
		_ = w.Write(r)
	}
	w.Flush()
	return w.Error()
}

// readPack checks a whole file before anything is saved, and names the line of the first problem.
func readPack(f interface{ Read([]byte) (int, error) }) ([]Question, error) {
	r := csv.NewReader(f)
	r.FieldsPerRecord = -1
	rows, err := r.ReadAll()
	if err != nil || len(rows) < 2 {
		return nil, oops("This is not a CSV file with a heading and at least one question.")
	}
	if len(rows) > 1001 {
		return nil, oops("Import up to 1,000 questions at a time.")
	}
	col := map[string]int{}
	for i, h := range rows[0] {
		col[strings.ToLower(strings.TrimSpace(strings.TrimPrefix(h, "\ufeff")))] = i
	}
	if _, ok := col["question"]; !ok {
		return nil, oops("The first line needs the columns kind and question. Export a pack to see the form.")
	}
	names := map[string]string{"text": "question", "points": "key_points", "follow": "follow_up", "secs": "seconds", "lang": "language", "competency": "subject", "why": "explanation"}
	out := []Question{}
	for n, row := range rows[1:] {
		q, err := questionFrom(func(k string) string {
			if x := names[k]; x != "" {
				k = x
			}
			i, ok := col[k]
			if !ok || i >= len(row) {
				return ""
			}
			v := row[i]
			if len(v) > 1 && v[0] == '\'' && strings.ContainsAny(v[1:2], "=+-@") {
				v = v[1:]
			}
			return v
		})
		if err != nil {
			return nil, oops(fmt.Sprintf("Question %d in the file: %s", n+1, err.Error()))
		}
		out = append(out, q)
	}
	return out, nil
}

// questionFrom checks the fields of a question. The form, the CSV import and the API share it.
func questionFrom(get func(string) string) (Question, error) {
	q := Question{Kind: strings.ToLower(strings.TrimSpace(get("kind"))), Text: cut(500, get("text")), Follow: cut(300, get("follow")), Tip: cut(300, get("tip")), Level: strings.TrimSpace(get("level")), Lang: strings.TrimSpace(get("lang")), Competency: cut(40, get("competency")), Tags: strings.ReplaceAll(cut(200, strings.ToLower(get("tags"))), " ", ""), Code: strings.TrimRight(get("code"), "\n\r "), Why: cut(500, get("why")), Secs: int(num(get("secs"))), Options: []string{}, Points: []Point{}}
	if len(q.Text) < 8 {
		return q, oops("The question is missing or too short.")
	}
	if q.Level == "" {
		q.Level = "any"
	}
	if q.Lang == "" {
		q.Lang = "en"
	}
	if q.Level != "any" && !validChoice(levels, q.Level) {
		return q, oops("The level must be any, junior, mid or senior.")
	}
	if langName(q.Lang) == "English" && q.Lang != "en" {
		return q, oops("The language must be en, es or bn.")
	}
	if len(q.Code) > 4000 {
		return q, oops("The code is too long.")
	}
	if q.Kind == "choice" || q.Kind == "code" {
		q.Correct, q.Secs = -1, 0
		for _, o := range strings.Split(get("options"), "\n") {
			if o = strings.TrimSpace(o); o == "" {
				continue
			}
			if strings.HasPrefix(o, "*") {
				if q.Correct >= 0 {
					return q, oops("Mark exactly one right answer with a star.")
				}
				q.Correct, o = len(q.Options), strings.TrimSpace(o[1:])
			}
			q.Options = append(q.Options, cut(200, o))
		}
		if len(q.Options) < 2 || len(q.Options) > 6 || q.Correct < 0 {
			return q, oops("Give two to six answers, one per line, and mark the right one with a star.")
		}
		if q.Why == "" {
			return q, oops("Explain the right answer in one sentence.")
		}
		return q, nil
	}
	if weights[q.Kind] == nil || q.Kind == "follow" {
		return q, oops("The kind must be behavioural, technical, hr, language, visa, choice or code.")
	}
	if q.Secs == 0 {
		q.Secs = 120
	}
	if q.Secs < 30 || q.Secs > 600 {
		return q, oops("The time must be between 30 and 600 seconds.")
	}
	for _, l := range strings.Split(get("points"), "\n") {
		if strings.TrimSpace(l) == "" {
			continue
		}
		p, ok := parsePoint(l)
		if !ok || len(p.Cues) > 60 || len(q.Points) == 8 {
			return q, oops("Write up to 8 key points like this, one per line: a clear result = saved | sold | in the end")
		}
		q.Points = append(q.Points, p)
	}
	return q, nil
}

func (s *service) saveQuestion(ws, pack, id int64, q Question) error {
	r := Row{"kind": q.Kind, "text": q.Text, "points": toJSON(q.Points), "follow": q.Follow, "tip": q.Tip, "level": q.Level, "lang": q.Lang, "competency": q.Competency, "tags": q.Tags, "secs": q.Secs, "options": toJSON(q.Options), "correct": q.Correct, "why": q.Why, "code": q.Code}
	if id == 0 {
		if s.a.DB.Int("SELECT COUNT(*) FROM bank WHERE workspace_id=?", ws) >= 5000 {
			return oops("A workspace can hold up to 5,000 own questions.")
		}
		r["workspace_id"], r["pack_id"], r["created_at"] = ws, pack, platform.Now()
		_, err := s.a.DB.Insert("bank", r)
		return err
	}
	sets, args := []string{}, []any{}
	for k, v := range r {
		sets, args = append(sets, k+"=?"), append(args, v)
	}
	n, err := s.a.DB.Changed("UPDATE bank SET "+strings.Join(sets, ",")+" WHERE id=? AND pack_id=? AND workspace_id=?", append(args, id, pack, ws)...)
	if err == nil && n == 0 {
		return platform.ErrNotFound
	}
	return err
}
