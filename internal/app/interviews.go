package app

import (
	"database/sql"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/imranbru99/interview-practice-app-source-code/internal/platform"
)

func at(id int64) string { return fmt.Sprintf("/app/interviews/%d", id) }

// mine loads an interview of the signed-in person. Nobody else gets it here, whatever the role.
func (s *service) mine(c *ctx, id int64) (Row, error) {
	r, err := s.a.DB.One("SELECT * FROM interviews WHERE id=? AND workspace_id=? AND user_id=?", id, c.WSID(), c.UID())
	if err != nil {
		return nil, err
	}
	if r == nil {
		return nil, platform.ErrNotFound
	}
	return r, nil
}

// staff reports whether the person may do a coach's work. A key counts as the person who made it,
// so that a key stops working for this as soon as the person is no longer a coach.
func (s *service) staff(c *ctx) bool {
	if c.Can("manager") {
		return true
	}
	if c.R.Header.Get("Authorization") == "" || !c.Can("editor") {
		return false
	}
	return s.a.DB.Int("SELECT COUNT(*) FROM members WHERE workspace_id=? AND user_id=? AND role IN('manager','owner')", c.WSID(), c.UID()) > 0
}

// open loads an interview for reading its report. rel is "own" or "coach".
// Coaches see assigned interviews, live mock interviews and those the person chose to show them.
func (s *service) open(c *ctx, id int64) (iv Row, rel string, err error) {
	iv, err = s.a.DB.One("SELECT i.*, u.name AS person FROM interviews i JOIN users u ON u.id=i.user_id WHERE i.id=? AND i.workspace_id=?", id, c.WSID())
	if err != nil {
		return nil, "", err
	}
	switch {
	case iv == nil || !c.Can("editor"):
	case iv.I("user_id") == c.UID():
		return iv, "own", nil
	case s.staff(c) && iv.S("status") == "done" && (iv.I("assignment_id") > 0 || iv.S("mode") == "live" || iv.B("coaches")):
		return iv, "coach", nil
	}
	return nil, "", platform.ErrNotFound
}

func (s *service) asked(id int64) []Row {
	rs, _ := s.a.DB.All("SELECT * FROM asked WHERE interview_id=? ORDER BY pos,id", id)
	return rs
}

func (s *service) interviewRoutes() {
	a := s.a
	a.Member("GET /app/interviews", "editor", s.list)
	a.Member("GET /app/interviews/new", "editor", s.newPage)
	a.Member("POST /app/interviews", "editor", func(c *ctx) error {
		sp, err := s.specFrom(c)
		if err != nil {
			return err
		}
		id, err := s.create(c, sp, Row{"follow": b2i(c.F("follow") == "1")}, 0)
		if err != nil {
			return err
		}
		return c.Go(at(id), "")
	})
	a.Member("GET /app/interviews/{id}", "editor", func(c *ctx) error {
		iv, rel, err := s.open(c, c.ID("id"))
		if err != nil {
			return err
		}
		switch {
		case iv.S("mode") == "live" && iv.S("status") != "done":
			return c.Go(fmt.Sprintf("/app/mock/%d", iv.I("id")), "")
		case iv.S("status") == "plan":
			return s.planPage(c, iv)
		case iv.S("status") != "done":
			return c.Go(at(iv.I("id"))+"/room", "")
		}
		return s.report(c, iv, rel)
	})
	a.Member("POST /app/interviews/{id}/plan", "editor", s.planEdit)
	a.Member("POST /app/interviews/{id}/start", "editor", s.start)
	a.Member("POST /app/interviews/{id}/delete", "editor", func(c *ctx) error {
		iv, err := s.mine(c, c.ID("id"))
		if err != nil {
			return err
		}
		if err := s.erase([]Row{iv}); err != nil {
			return err
		}
		c.Audit("interview.delete", iv.S("id"))
		return c.Go("/app/interviews", "The interview and its recordings are deleted.")
	})
}

func (s *service) list(c *ctx) error {
	rs, err := s.a.DB.All(`SELECT i.*, a.title AS task, a.due, (SELECT COUNT(*) FROM asked q WHERE q.interview_id=i.id AND q.status='answered' AND q.parent_id=0) AS answered, (SELECT COUNT(*) FROM asked q WHERE q.interview_id=i.id AND q.parent_id=0) AS questions
		FROM interviews i LEFT JOIN assignments a ON a.id=i.assignment_id WHERE i.workspace_id=? AND i.user_id=? ORDER BY i.id DESC LIMIT 200`, c.WSID(), c.UID())
	if err != nil {
		return err
	}
	return c.Render("interviews", Row{"Title": "Interviews", "Rows": rs, "Tasks": s.tasksOf(c.WSID(), c.User)})
}

func (s *service) newPage(c *ctx) error {
	l, _ := s.a.DB.One("SELECT cv FROM last_input WHERE workspace_id=? AND user_id=?", c.WSID(), c.UID())
	return c.Render("setup", Row{"Title": "New interview", "Kinds": kinds, "Levels": levels, "Styles": styles, "Languages": languages, "CV": l.S("cv"), "Kind": c.F("kind")})
}

// upload returns the text of an attached file, or an empty text when none was sent.
func upload(c *ctx, field string) (string, error) {
	f, h, err := c.R.FormFile(field)
	if err != nil {
		return "", nil
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, 5<<20))
	if err != nil || h.Size > 5<<20 {
		return "", oops("The file is larger than 5 MB. Paste the text instead.")
	}
	return readFile(h.Filename, b)
}

func (s *service) specFrom(c *ctx) (sp Spec, err error) {
	if e := c.R.ParseMultipartForm(6 << 20); e != nil && strings.Contains(e.Error(), "too large") {
		return sp, oops("The files are too large. Paste the text instead.")
	}
	sp = Spec{Role: cut(120, c.F("role")), Level: c.F("level"), Lang: c.F("lang"), Kind: c.F("kind"), Style: c.F("style"), Minutes: int(num(c.F("minutes"))), Job: tidyText(c.F("job")), CV: tidyText(c.F("cv"))}
	if t, err := upload(c, "job_file"); err != nil {
		return sp, err
	} else if t != "" {
		sp.Job = t
	}
	if t, err := upload(c, "cv_file"); err != nil {
		return sp, err
	} else if t != "" {
		sp.CV = t
	}
	return sp, sp.check()
}

func (sp *Spec) check() error {
	if sp.Role == "" {
		return oops("Say which job or purpose you practise for.")
	}
	if !validChoice(kinds, sp.Kind) || !validChoice(levels, sp.Level) || styleOf(sp.Style).Key != sp.Style || !slices.ContainsFunc(languages, func(l struct{ Code, Name, Speech string }) bool { return l.Code == sp.Lang }) {
		return oops("Choose a type, a level, a style and a language from the lists.")
	}
	if sp.Minutes < 3 || sp.Minutes > 60 {
		return oops("The length must be between 3 and 60 minutes.")
	}
	return nil
}

// questionsFor returns the bank entries that a workspace may use.
func (s *service) questionsFor(ws, pack int64) ([]Row, error) {
	q, args := "SELECT * FROM bank WHERE kind NOT IN('choice','code') AND off=0 AND (workspace_id=0 OR workspace_id=?)", []any{ws}
	if pack > 0 {
		q, args = q+" AND pack_id=? AND workspace_id=?", append(args, pack, ws)
	}
	return s.a.DB.All(q+" ORDER BY id", args...)
}

// create stores a planned interview. extra adds columns such as the assignment.
func (s *service) create(c *ctx, sp Spec, extra Row, pack int64) (int64, error) {
	bank, err := s.questionsFor(c.WSID(), pack)
	if err != nil {
		return 0, err
	}
	seen := map[int64]bool{}
	rs, _ := s.a.DB.All("SELECT DISTINCT q.bank_id FROM asked q JOIN interviews i ON i.id=q.interview_id WHERE i.workspace_id=? AND i.user_id=? AND q.status='answered' AND i.created_at>?", c.WSID(), c.UID(), platform.Now()-30*86400)
	for _, r := range rs {
		seen[r.I("bank_id")] = true
	}
	var plan []Item
	note := ""
	if pack > 0 { // a pack is asked as the coach wrote it
		left := sp.Minutes * 60
		for _, b := range bank {
			if b.I("secs") <= int64(left)+20 || len(plan) == 0 {
				plan, left = append(plan, itemOf(b, "Chosen by your coach.")), left-int(b.I("secs"))
			}
		}
	} else {
		plan, note = makePlan(sp, bank, seen)
	}
	if len(plan) == 0 {
		return 0, oops("There is no question for this choice yet. Take another type or language.")
	}
	return s.store(c.WSID(), c.UID(), sp, plan, note, extra)
}

func (s *service) store(ws, user int64, sp Spec, plan []Item, note string, extra Row) (id int64, err error) {
	err = s.tx(func(t *sql.Tx) error {
		r := Row{"workspace_id": ws, "user_id": user, "role": sp.Role, "level": sp.Level, "lang": sp.Lang, "kind": sp.Kind, "style": sp.Style, "minutes": sp.Minutes, "job": sp.Job, "cv": sp.CV, "note": note, "created_at": platform.Now()}
		for k, v := range extra {
			r[k] = v
		}
		if id, err = txInsert(t, "interviews", r); err != nil {
			return err
		}
		for i, it := range plan {
			if err := addItem(t, ws, id, (i+1)*100, it); err != nil {
				return err
			}
		}
		if sp.CV != "" {
			_, err = t.Exec("INSERT INTO last_input(workspace_id,user_id,cv) VALUES(?,?,?) ON CONFLICT DO UPDATE SET cv=excluded.cv", ws, user, sp.CV)
		}
		return err
	})
	return id, err
}

func addItem(t *sql.Tx, ws, iv int64, pos int, it Item) error {
	if it.Points == "" {
		it.Points = "[]"
	}
	_, err := txInsert(t, "asked", Row{"workspace_id": ws, "interview_id": iv, "pos": pos, "bank_id": it.BankID, "text": it.Text, "kind": it.Kind, "competency": it.Competency, "points": it.Points, "follow": it.Follow, "tip": it.Tip, "why": it.Why, "by": it.By, "secs": it.Secs})
	return err
}

// txInsert adds a record inside a transaction. Column names come from code.
func txInsert(t *sql.Tx, table string, r Row) (int64, error) {
	cols, marks, args := []string{}, []string{}, []any{}
	for k, v := range r {
		cols, marks, args = append(cols, k), append(marks, "?"), append(args, v)
	}
	res, err := t.Exec("INSERT INTO "+table+"("+strings.Join(cols, ",")+") VALUES("+strings.Join(marks, ",")+")", args...)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

func (s *service) planPage(c *ctx, iv Row) error {
	qs := s.asked(iv.I("id"))
	total := int64(0)
	for _, q := range qs {
		total += q.I("secs")
	}
	bank, _ := s.a.DB.All("SELECT id,text,kind FROM bank WHERE kind NOT IN('choice','code') AND off=0 AND (workspace_id=0 OR workspace_id=?) AND lang=? AND id NOT IN(SELECT bank_id FROM asked WHERE interview_id=?) ORDER BY kind,id", c.WSID(), iv.S("lang"), iv.I("id"))
	task, _ := s.a.DB.One("SELECT * FROM assignments WHERE id=? AND workspace_id=?", iv.I("assignment_id"), c.WSID())
	return c.Render("plan", Row{"Title": "Plan for " + iv.S("role"), "Iv": iv, "Qs": qs, "Bank": bank, "Total": (total + 30) / 60, "Skills": readSkills(iv.S("role"), iv.S("job"), iv.S("cv")), "Task": task, "Model": s.model(c.WSID()).Ready(), "Consent": s.consent(c), "Days": s.centre(c.WSID()).I("audio_days")})
}

// planEdit saves the texts of the plan and runs one button: up, down, remove, add or write.
func (s *service) planEdit(c *ctx) error {
	iv, err := s.mine(c, c.ID("id"))
	if err != nil {
		return err
	}
	if iv.S("status") != "plan" {
		return oops("This interview has already started.")
	}
	if iv.I("assignment_id") > 0 {
		return oops("Your coach chose these questions, so they stay as they are.")
	}
	id, do := iv.I("id"), c.F("do")
	what, arg, _ := strings.Cut(do, ":")
	made := []Item{}
	switch what {
	case "add":
		if n := num(c.F("bank")); n > 0 {
			b, _ := s.a.DB.One("SELECT * FROM bank WHERE id=? AND (workspace_id=0 OR workspace_id=?) AND kind NOT IN('choice','code')", n, c.WSID())
			if b == nil {
				return platform.ErrNotFound
			}
			made = append(made, itemOf(b, "Added by you."))
		} else if t := cut(400, c.F("own")); t != "" {
			k := iv.S("kind")
			if k == "mixed" {
				k = "hr"
			}
			made = append(made, Item{Text: t, Kind: k, Secs: 120, Why: "Your own question.", By: "you"})
		} else {
			return oops("Choose a question or write your own.")
		}
	case "write":
		if made, err = s.writeQuestions(c.R.Context(), c.WSID(), Spec{Role: iv.S("role"), Level: iv.S("level"), Lang: iv.S("lang"), Kind: iv.S("kind"), Style: iv.S("style"), Job: iv.S("job"), CV: iv.S("cv")}, 3); err != nil {
			return err
		}
	}
	err = s.tx(func(t *sql.Tx) error {
		if txInt(t, "SELECT COUNT(*) FROM interviews WHERE id=? AND status='plan'", id) == 0 {
			return oops("This interview has already started.")
		}
		rows, err := t.Query("SELECT id,text,secs FROM asked WHERE interview_id=? ORDER BY pos,id", id)
		if err != nil {
			return err
		}
		type line struct {
			id   int64
			text string
			secs int64
		}
		ls := []line{}
		for rows.Next() {
			var l line
			if err := rows.Scan(&l.id, &l.text, &l.secs); err != nil {
				_ = rows.Close()
				return err
			}
			ls = append(ls, l)
		}
		_ = rows.Close()
		for i, l := range ls {
			if v := cut(400, c.F(fmt.Sprintf("text%d", l.id))); v != "" && v != l.text {
				ls[i].text = v
				// the key points belong to the old wording
				if _, err := t.Exec("UPDATE asked SET text=?,bank_id=0,points='[]',follow='',tip='',why='Changed by you.',by='you' WHERE id=?", v, l.id); err != nil {
					return err
				}
			}
			if v := num(c.F(fmt.Sprintf("secs%d", l.id))); v >= 30 && v <= 600 && v != l.secs {
				if _, err := t.Exec("UPDATE asked SET secs=? WHERE id=?", v, l.id); err != nil {
					return err
				}
			}
		}
		if i := slices.IndexFunc(ls, func(l line) bool { return l.id == num(arg) }); i >= 0 {
			switch what {
			case "up":
				if i > 0 {
					ls[i], ls[i-1] = ls[i-1], ls[i]
				}
			case "down":
				if i+1 < len(ls) {
					ls[i], ls[i+1] = ls[i+1], ls[i]
				}
			case "remove":
				if len(ls) == 1 {
					return oops("An interview needs at least one question.")
				}
				if _, err := t.Exec("DELETE FROM asked WHERE id=?", ls[i].id); err != nil {
					return err
				}
				ls = slices.Delete(ls, i, i+1)
			}
		}
		if len(ls)+len(made) > 30 {
			return oops("An interview can have up to 30 questions.")
		}
		for i, l := range ls {
			if _, err := t.Exec("UPDATE asked SET pos=? WHERE id=?", (i+1)*100, l.id); err != nil {
				return err
			}
		}
		for i, it := range made {
			if err := addItem(t, c.WSID(), id, (len(ls)+i+1)*100, it); err != nil {
				return err
			}
		}
		_, err = t.Exec("UPDATE interviews SET follow=? WHERE id=?", b2i(c.F("follow") == "1"), id)
		return err
	})
	if err != nil {
		return err
	}
	msg := "Plan saved."
	if what == "write" {
		msg = fmt.Sprintf("The model wrote %s. Read them before you start.", plural(int64(len(made)), "question", "questions"))
	}
	return c.Go(at(id), msg)
}

func (s *service) start(c *ctx) error {
	iv, err := s.mine(c, c.ID("id"))
	if err != nil {
		return err
	}
	if iv.S("status") != "plan" {
		return c.Go(at(iv.I("id"))+"/room", "")
	}
	if err := s.a.CheckQuota(c.WSID(), "interviews"); err != nil {
		return err
	}
	won := false
	err = s.tx(func(t *sql.Tx) error {
		now := platform.Now()
		n, err := changed(t, "UPDATE interviews SET status='running',started_at=?,seen=? WHERE id=? AND status='plan'", now, now, iv.I("id"))
		if err != nil || n == 0 {
			return err
		}
		won = true
		return advance(t, iv.I("id"), now)
	})
	if err != nil {
		return err
	}
	if won { // counted once, also after two quick clicks
		if err := s.a.Spend(c.WSID(), "interviews", 1); err != nil {
			_, _ = s.a.DB.Run("UPDATE interviews SET status='plan',started_at=0 WHERE id=?", iv.I("id"))
			_, _ = s.a.DB.Run("UPDATE asked SET status='open' WHERE interview_id=?", iv.I("id"))
			return err
		}
	}
	return c.Go(at(iv.I("id"))+"/room", "")
}

// advance makes the next open question the current one, or finishes the interview.
func advance(t *sql.Tx, id, now int64) error {
	next := txInt(t, "SELECT id FROM asked WHERE interview_id=? AND status='open' ORDER BY pos,id LIMIT 1", id)
	if next > 0 {
		_, err := t.Exec("UPDATE asked SET status='now',asked_at=? WHERE id=?", now, next)
		return err
	}
	_, err := t.Exec("UPDATE interviews SET status='done',finished_at=? WHERE id=?", now, id)
	return err
}

// erase removes interviews with everything that belongs to them, files first.
func (s *service) erase(ivs []Row) error {
	for _, iv := range ivs {
		ts, err := s.a.DB.All("SELECT file FROM takes WHERE interview_id=?", iv.I("id"))
		if err != nil {
			return err
		}
		for _, t := range ts {
			if err := s.dropFile(t.S("file")); err != nil {
				return err
			}
		}
		if err := s.tx(func(t *sql.Tx) error {
			for _, q := range []string{"DELETE FROM jobs WHERE interview_id=?", "DELETE FROM interviews WHERE id=?"} {
				if _, err := t.Exec(q, iv.I("id")); err != nil {
					return err
				}
			}
			return nil
		}); err != nil {
			return err
		}
	}
	return nil
}

func (s *service) dropFile(name string) error {
	err := os.Remove(filepath.Join(s.audio, filepath.Base(name)))
	if os.IsNotExist(err) {
		return nil
	}
	return err
}
