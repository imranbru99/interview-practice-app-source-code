package app

import (
	"archive/zip"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/imranbru99/interview-practice-app-source-code/internal/platform"
)

const minCertificate = 30 // minutes of practice before a certificate can be issued

// practised adds up finished practice. A question counts up to four times its suggested time,
// so that an open browser tab does not turn into hours of practice.
func (s *service) practised(ws, user int64) (minutes, interviews int64, first, last string) {
	r, _ := s.a.DB.One(`SELECT COALESCE(SUM(x.t),0) AS secs, COUNT(*) AS n, MIN(x.d) AS a, MAX(x.d) AS b FROM (SELECT SUM(MIN(q.used,q.secs*4)) AS t, i.finished_at AS d FROM asked q JOIN interviews i ON i.id=q.interview_id
		WHERE i.workspace_id=? AND i.user_id=? AND i.status='done' AND q.status='answered' GROUP BY i.id) x`, ws, user)
	if r == nil || r.I("n") == 0 {
		return
	}
	d := func(k string) string { return time.Unix(r.I(k), 0).UTC().Format("2006-01-02") }
	return r.I("secs") / 60, r.I("n"), d("a"), d("b")
}

func (s *service) proofRoutes() {
	a := s.a
	a.Member("GET /app/certificates", "editor", func(c *ctx) error {
		w := "f.user_id=?"
		if c.Can("manager") {
			w = "1=1 OR f.user_id=?"
		}
		rs, err := a.DB.All("SELECT f.*,u.name AS issuer FROM certificates f LEFT JOIN users u ON u.id=f.issued_by WHERE f.workspace_id=? AND ("+w+") ORDER BY f.id DESC LIMIT 300", c.WSID(), c.UID())
		if err != nil {
			return err
		}
		m, n, _, _ := s.practised(c.WSID(), c.UID())
		return c.Render("certificates", Row{"Title": "Certificates of practice", "Rows": rs, "Minutes": m, "N": n, "Min": int64(minCertificate), "Base": a.Cfg.BaseURL})
	})
	a.Member("POST /app/certificates", "editor", func(c *ctx) error {
		m, n, first, last := s.practised(c.WSID(), c.UID())
		if m < minCertificate {
			return oops(fmt.Sprintf("A certificate needs at least %d minutes of finished practice. You have %d.", minCertificate, m))
		}
		if a.DB.Int("SELECT COUNT(*) FROM certificates WHERE workspace_id=? AND user_id=? AND minutes=? AND revoked_at=0", c.WSID(), c.UID(), m) > 0 {
			return oops("There is already a certificate for these hours.")
		}
		code := platform.Token(10)
		if _, err := a.DB.Insert("certificates", Row{"workspace_id": c.WSID(), "user_id": c.UID(), "code": code, "name": c.User.S("name"), "centre": c.WS.S("name"), "minutes": m, "interviews": n, "first_day": first, "last_day": last, "issued_by": c.UID(), "created_at": platform.Now()}); err != nil {
			return err
		}
		c.Audit("certificate.issue", fmt.Sprintf("%d minutes", m))
		return c.Go("/app/certificates", "Certificate issued. Anybody with the link can check it.")
	})
	a.Member("POST /app/certificates/{id}/revoke", "editor", func(c *ctx) error {
		n, err := a.DB.Changed("UPDATE certificates SET revoked_at=? WHERE id=? AND workspace_id=? AND (user_id=? OR ?) AND revoked_at=0", platform.Now(), c.ID("id"), c.WSID(), c.UID(), c.Can("manager"))
		if err != nil {
			return err
		}
		if n == 0 {
			return platform.ErrNotFound
		}
		c.Audit("certificate.revoke", c.R.PathValue("id"))
		return c.Go("/app/certificates", "The certificate is withdrawn. Its link says so.")
	})
	a.Public("GET /verify", func(c *ctx) error {
		if code := c.F("code"); code != "" && len(code) <= 40 && !slices.ContainsFunc([]rune(code), func(r rune) bool { return (r < '0' || r > '9') && (r < 'a' || r > 'f') }) {
			return c.Go("/verify/"+code, "")
		}
		return c.Render("verify", Row{"Title": "Check a certificate"})
	})
	a.Public("GET /verify/{code}", func(c *ctx) error {
		if !a.Allow("verify:"+c.IP(), 60, time.Minute) {
			return oops("Too many requests. Try again in a minute.")
		}
		f, err := a.DB.One("SELECT * FROM certificates WHERE code=?", c.R.PathValue("code"))
		if err != nil {
			return err
		}
		if f == nil {
			c.W.WriteHeader(404)
		}
		c.W.Header().Set("X-Robots-Tag", "noindex")
		return c.Render("verify", Row{"Title": "Check a certificate", "F": f, "Hours": fmt.Sprintf("%.1f", float64(f.I("minutes")*10/60)/10), "Asked": true, "Base": a.Cfg.BaseURL})
	})
	a.Member("GET /app/my-data", "editor", func(c *ctx) error {
		n := func(q string) int64 { return a.DB.Int(q, c.WSID(), c.UID()) }
		return c.Render("mydata", Row{"Title": "My data", "Consent": s.consent(c), "Days": s.centre(c.WSID()).I("audio_days"),
			"Counts": []platform.Point{{Label: "Interviews", N: n("SELECT COUNT(*) FROM interviews WHERE workspace_id=? AND user_id=?")}, {Label: "Recordings", N: n("SELECT COUNT(*) FROM takes WHERE workspace_id=? AND user_id=? AND gone=0")}, {Label: "Stories", N: n("SELECT COUNT(*) FROM stories WHERE workspace_id=? AND user_id=?")}, {Label: "Practice cards", N: n("SELECT COUNT(*) FROM cards WHERE workspace_id=? AND user_id=?")}, {Label: "Certificates", N: n("SELECT COUNT(*) FROM certificates WHERE workspace_id=? AND user_id=?")}},
			"Shared": n("SELECT COUNT(*) FROM interviews WHERE workspace_id=? AND user_id=? AND share_token<>''")})
	})
	a.Member("POST /app/my-data/consent", "editor", func(c *ctx) error { // take the consent back
		if _, err := a.DB.Run("DELETE FROM consents WHERE workspace_id=? AND user_id=?", c.WSID(), c.UID()); err != nil {
			return err
		}
		n, err := s.dropTakes("workspace_id=? AND user_id=?", c.WSID(), c.UID())
		if err != nil {
			return err
		}
		c.Audit("consent.withdraw", "")
		return c.Go("/app/my-data", "Recording is off. "+plural(n, "recording was", "recordings were")+" deleted, transcripts stay.")
	})
	a.Member("GET /app/my-data/export.zip", "editor", s.export)
	a.Member("POST /app/my-data/erase", "editor", func(c *ctx) error {
		if c.F("word") != "ERASE" {
			return oops("Type ERASE to confirm.")
		}
		if err := s.eraseUser(c.WSID(), c.UID()); err != nil {
			return err
		}
		c.Audit("data.erase", "own practice data")
		return c.Go("/app/my-data", "Your practice data is deleted. The account itself stays.")
	})
}

func (s *service) dropTakes(where string, args ...any) (n int64, err error) {
	rs, err := s.a.DB.All("SELECT id,file FROM takes WHERE gone=0 AND "+where, args...)
	if err != nil {
		return 0, err
	}
	for _, r := range rs {
		if err := s.dropFile(r.S("file")); err != nil {
			return n, err
		}
		if _, err := s.a.DB.Run("UPDATE takes SET gone=1 WHERE id=?", r.I("id")); err != nil {
			return n, err
		}
		n++
	}
	return n, nil
}

// eraseUser deletes everything a person made in a workspace, files included.
func (s *service) eraseUser(ws, user int64) error {
	ivs, err := s.a.DB.All("SELECT * FROM interviews WHERE workspace_id=? AND user_id=?", ws, user)
	if err != nil {
		return err
	}
	if err := s.erase(ivs); err != nil {
		return err
	}
	for _, t := range []string{"cards", "stories", "drills", "picks", "certificates", "consents", "last_input", "comments"} {
		if _, err := s.a.DB.Run("DELETE FROM "+t+" WHERE workspace_id=? AND user_id=?", ws, user); err != nil {
			return err
		}
	}
	return nil
}

func (s *service) export(c *ctx) error {
	d := Row{"name": c.User.S("name"), "email": c.User.S("email"), "workspace": c.WS.S("name"), "exported_at": time.Now().UTC().Format(time.RFC3339)}
	for k, q := range map[string]string{
		"interviews":   "SELECT id,mode,status,role,level,lang,kind,style,minutes,job,cv,clock AS seconds_practised,score,started_at,finished_at,created_at FROM interviews WHERE workspace_id=? AND user_id=? ORDER BY id",
		"stories":      "SELECT title,situation,task,action,result,fits,created_at,updated_at FROM stories WHERE workspace_id=? AND user_id=? ORDER BY id",
		"cards":        "SELECT text,reps,lapses,days,due,first_score,last_score FROM cards WHERE workspace_id=? AND user_id=? ORDER BY id",
		"drills":       "SELECT p.day,b.text,p.ok FROM picks p LEFT JOIN bank b ON b.id=p.bank_id WHERE p.workspace_id=? AND p.user_id=? ORDER BY p.day",
		"certificates": "SELECT code,name,centre,minutes,interviews,first_day,last_day,revoked_at,created_at FROM certificates WHERE workspace_id=? AND user_id=? ORDER BY id",
		"consents":     "SELECT keep AS keep_days,version,created_at FROM consents WHERE workspace_id=? AND user_id=?",
		"comments":     "SELECT interview_id,quote,body,created_at FROM comments WHERE workspace_id=? AND user_id=? ORDER BY id",
	} {
		rs, err := s.a.DB.All(q, c.WSID(), c.UID())
		if err != nil {
			return err
		}
		d[k] = rs
	}
	for _, i := range d["interviews"].([]Row) {
		qs, err := s.a.DB.All("SELECT id,text,kind,status,answer,source,spoken,used,score,verdict,coach_score,coach_note FROM asked WHERE interview_id=? ORDER BY pos,id", i.I("id"))
		if err != nil {
			return err
		}
		for _, q := range qs {
			if q.S("verdict") != "" {
				q["verdict"] = json.RawMessage(q.S("verdict"))
			}
		}
		i["questions"] = qs
		i["comments_received"], _ = s.a.DB.All("SELECT m.asked_id,m.at,m.quote,m.body,m.created_at,u.name AS author FROM comments m JOIN users u ON u.id=m.user_id WHERE m.interview_id=?", i.I("id"))
	}
	takes, err := s.a.DB.All("SELECT * FROM takes WHERE workspace_id=? AND user_id=? AND gone=0", c.WSID(), c.UID())
	if err != nil {
		return err
	}
	c.Audit("data.export", "own practice data")
	c.W.Header().Set("Content-Type", "application/zip")
	c.W.Header().Set("Content-Disposition", `attachment; filename="my-practice.zip"`)
	z := zip.NewWriter(c.W)
	f, err := z.Create("practice.json")
	if err != nil {
		return err
	}
	e := json.NewEncoder(f)
	e.SetIndent("", "  ")
	if err := e.Encode(d); err != nil {
		return err
	}
	for _, t := range takes {
		src, err := os.Open(filepath.Join(s.audio, t.S("file")))
		if err != nil {
			continue
		}
		w, err := z.Create(fmt.Sprintf("recordings/interview-%d-question-%d-%d%s", t.I("interview_id"), t.I("asked_id"), t.I("id"), audioTypes[t.S("mime")]))
		if err == nil {
			_, err = io.Copy(w, src)
		}
		_ = src.Close()
		if err != nil {
			return err
		}
	}
	return z.Close()
}
