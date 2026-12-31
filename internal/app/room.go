package app

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/imranbru99/interview-practice-app-source-code/internal/platform"
)

const (
	away        = 60 // seconds without a sign of life before the clock stops
	consentText = 1  // raise it when the wording of the consent changes
	maxTake     = 24 << 20
)

// audioTypes are the containers that browsers record, with a file ending for transcription services.
var audioTypes = map[string]string{"audio/webm": ".webm", "audio/mp4": ".m4a", "audio/ogg": ".ogg"}

func (s *service) consent(c *ctx) Row {
	r, _ := s.a.DB.One("SELECT * FROM consents WHERE workspace_id=? AND user_id=? AND version=?", c.WSID(), c.UID(), consentText)
	return r
}

func (s *service) roomRoutes() {
	a := s.a
	a.Member("GET /app/interviews/{id}/room", "editor", s.room)
	a.Member("POST /app/interviews/{id}/pause", "editor", func(c *ctx) error { return s.hold(c, "running", "paused") })
	a.Member("POST /app/interviews/{id}/resume", "editor", func(c *ctx) error { return s.hold(c, "paused", "running") })
	a.Member("POST /app/interviews/{id}/draft", "editor", s.draft)
	a.Member("POST /app/interviews/{id}/answer", "editor", s.answer)
	a.Member("POST /app/interviews/{id}/skip", "editor", s.skip)
	a.Member("POST /app/interviews/{id}/finish", "editor", s.finish)
	a.Member("POST /app/interviews/{id}/repeat", "editor", func(c *ctx) error {
		iv, err := s.mine(c, c.ID("id"))
		if err != nil {
			return err
		}
		_, err = a.DB.Run("UPDATE asked SET repeats=repeats+1 WHERE interview_id=? AND status='now'", iv.I("id"))
		if err != nil {
			return err
		}
		return c.JSON(200, Row{"ok": true})
	})
	a.Member("POST /app/consent", "editor", func(c *ctx) error {
		keep := num(c.F("keep"))
		if c.F("agree") != "1" {
			return oops("Recording starts only after you agree. You can also type your answers.")
		}
		if !slices.Contains([]int64{0, 7, 30, 90}, keep) || keep > s.centre(c.WSID()).I("audio_days") {
			return oops("Choose how long recordings are kept.")
		}
		if _, err := a.DB.Run("INSERT INTO consents(workspace_id,user_id,keep,version,created_at) VALUES(?,?,?,?,?) ON CONFLICT(workspace_id,user_id) DO UPDATE SET keep=excluded.keep,version=excluded.version,created_at=excluded.created_at", c.WSID(), c.UID(), keep, consentText, platform.Now()); err != nil {
			return err
		}
		c.Audit("consent.recording", fmt.Sprintf("kept for %d days", keep))
		back := c.F("back")
		if !strings.HasPrefix(back, "/app/") {
			back = "/app/my-data"
		}
		return c.Go(back, "Recording is allowed. You can take this back under My data.")
	})
	a.Member("POST /app/interviews/{id}/takes", "editor", s.newTake)
	a.Member("POST /app/takes/{id}/parts/{n}", "editor", s.addPart)
	a.Member("POST /app/takes/{id}/end", "editor", s.endTake)
	a.Member("GET /app/takes/{id}", "editor", s.play)
}

// tick adds the time since the last sign of life to the clocks. It returns the seconds since then.
func tick(t *sql.Tx, id, now int64) (gap int64, err error) {
	if txInt(t, "SELECT COUNT(*) FROM interviews WHERE id=? AND status='running'", id) == 0 {
		return 0, nil
	}
	gap = max(0, now-txInt(t, "SELECT seen FROM interviews WHERE id=?", id))
	add := min(gap, away)
	if _, err = t.Exec("UPDATE interviews SET clock=clock+?,seen=? WHERE id=?", add, now, id); err != nil {
		return
	}
	_, err = t.Exec("UPDATE asked SET used=used+? WHERE interview_id=? AND status='now'", add, id)
	return
}

func (s *service) room(c *ctx) error {
	iv, err := s.mine(c, c.ID("id"))
	if err != nil {
		return err
	}
	id := iv.I("id")
	if iv.S("mode") == "live" {
		return c.Go(fmt.Sprintf("/app/mock/%d", id), "")
	}
	if iv.S("status") == "plan" || iv.S("status") == "done" {
		return c.Go(at(id), "")
	}
	awayFor := int64(0)
	if iv.S("status") == "running" {
		if err := s.tx(func(t *sql.Tx) error {
			gap, err := tick(t, id, platform.Now())
			if err == nil && gap > away {
				awayFor = gap
				_, err = t.Exec("UPDATE interviews SET status='paused' WHERE id=?", id)
			}
			return err
		}); err != nil {
			return err
		}
		if iv, err = s.mine(c, id); err != nil {
			return err
		}
	}
	qs := s.asked(id)
	i := slices.IndexFunc(qs, func(r Row) bool { return r.S("status") == "now" })
	if i < 0 {
		return c.Go(at(id), "")
	}
	takes, _ := s.a.DB.All("SELECT id,secs,parts FROM takes WHERE asked_id=? AND gone=0 AND parts>0 ORDER BY id", qs[i].I("id"))
	set := s.centre(c.WSID())
	return c.Render("room", Row{"Title": iv.S("role"), "Iv": iv, "Qs": qs, "Q": qs[i], "No": i + 1, "Takes": takes, "Away": awayFor, "Consent": s.consent(c), "Days": set.I("audio_days"), "Speech": speechCode(iv.S("lang")), "Hear": s.ear(c.WSID()).Ready(), "Stories": s.storiesFor(c.WSID(), c.UID(), qs[i])})
}

func (s *service) hold(c *ctx, from, to string) error {
	iv, err := s.mine(c, c.ID("id"))
	if err != nil {
		return err
	}
	if err := s.tx(func(t *sql.Tx) error {
		now := platform.Now()
		if from == "running" {
			if _, err := tick(t, iv.I("id"), now); err != nil {
				return err
			}
		}
		_, err := t.Exec("UPDATE interviews SET status=?,seen=? WHERE id=? AND status=? AND mode<>'live'", to, now, iv.I("id"), from)
		return err
	}); err != nil {
		return err
	}
	return c.Go(at(iv.I("id"))+"/room", "")
}

// draft saves unfinished text and keeps the clock running. The page sends it every few seconds.
func (s *service) draft(c *ctx) error {
	iv, err := s.mine(c, c.ID("id"))
	if err != nil {
		return err
	}
	id, q, n := iv.I("id"), num(c.F("q")), int64(0)
	err = s.tx(func(t *sql.Tx) (err error) {
		if _, err = tick(t, id, platform.Now()); err != nil {
			return err
		}
		n, err = changed(t, "UPDATE asked SET draft=? WHERE id=? AND interview_id=? AND status='now'", cut(12000, c.F("text")), q, id)
		return err
	})
	if err != nil {
		return err
	}
	if iv.S("mode") == "live" {
		s.a.Hub.Publish(roomTopic(id), "draft", Row{"q": q, "text": cut(12000, c.F("text"))})
	}
	used := s.a.DB.Int("SELECT used FROM asked WHERE id=? AND interview_id=?", q, id)
	return c.JSON(200, Row{"current": n > 0, "status": iv.S("status"), "used": used})
}

func (s *service) spoken(q int64) int64 {
	return s.a.DB.Int("SELECT COALESCE(SUM(secs),0) FROM takes WHERE asked_id=?", q)
}

func ask(q, iv Row, earlier []string) Ask {
	return Ask{Text: q.S("text"), Kind: q.S("kind"), Lang: iv.S("lang"), Points: pointsOf(q.S("points")), Seconds: int(q.I("secs")), CV: iv.S("cv"), Earlier: earlier}
}

var errPassed = errors.New("the question was already answered")

func (s *service) answer(c *ctx) error {
	iv, err := s.mine(c, c.ID("id"))
	if err != nil {
		return err
	}
	id := iv.I("id")
	back := at(id) + "/room"
	if iv.S("mode") == "live" {
		back = fmt.Sprintf("/app/mock/%d", id)
	}
	q, _ := s.a.DB.One("SELECT * FROM asked WHERE id=? AND interview_id=? AND status='now'", num(c.F("q")), id)
	if q == nil {
		return c.Go(back, "That answer was already saved.")
	}
	text, secs := cut(12000, tidyText(c.F("text"))), s.spoken(q.I("id"))
	if text == "" && secs == 0 {
		return oops("Write or record an answer first, or skip the question.")
	}
	source := "typed"
	if secs > 0 {
		source = "recorded"
	} else if c.F("source") == "speech" {
		source = "dictated"
	}
	state, job := "queued", "judge"
	if text == "" {
		if s.ear(c.WSID()).Ready() {
			job = "hear"
		} else {
			state, job = "notext", ""
		}
	}
	var fu follow
	var by string
	if text != "" && iv.B("follow") && iv.S("mode") != "live" && q.I("parent_id") == 0 && q.S("kind") != "language" {
		fu, by = s.nextFollow(c.R.Context(), iv, q, Said{Text: text, Secs: int(secs), Spoken: secs > 0})
	}
	err = s.tx(func(t *sql.Tx) error {
		now := platform.Now()
		if _, err := tick(t, id, now); err != nil {
			return err
		}
		n, err := changed(t, "UPDATE asked SET status='answered',answer=?,draft='',source=?,spoken=?,state=?,answered_at=? WHERE id=? AND status='now'", text, source, secs, state, now, q.I("id"))
		if err != nil {
			return err
		}
		if n == 0 {
			return errPassed
		}
		if fu.Text != "" {
			if _, err := txInsert(t, "asked", Row{"workspace_id": c.WSID(), "interview_id": id, "pos": q.I("pos") + 1, "parent_id": q.I("id"), "text": fu.Text, "kind": "follow", "competency": q.S("competency"), "why": fu.Why, "by": by, "secs": 60}); err != nil {
				return err
			}
		}
		if job != "" {
			if err := enqueue(t, c.WSID(), id, q.I("id"), job); err != nil {
				return err
			}
		}
		if _, err := t.Exec("UPDATE interviews SET status='running',seen=? WHERE id=?", now, id); err != nil {
			return err
		}
		if iv.S("mode") == "live" {
			return nil // the coach asks the next question
		}
		return advance(t, id, now)
	})
	if errors.Is(err, errPassed) {
		return c.Go(back, "That answer was already saved.")
	}
	if err != nil {
		return err
	}
	s.poke()
	if iv.S("mode") == "live" {
		s.a.Hub.Publish(roomTopic(id), "state", Row{"by": "candidate"})
		return c.Go(back, "")
	}
	return s.after(c, id)
}

// after sends the person to the next question or to the report.
func (s *service) after(c *ctx, id int64) error {
	if s.a.DB.Int("SELECT COUNT(*) FROM interviews WHERE id=? AND status='done'", id) > 0 {
		s.settle(id)
		return c.Go(at(id), "The interview is over. Here is your report.")
	}
	return c.Go(at(id)+"/room", "")
}

func (s *service) skip(c *ctx) error {
	iv, err := s.mine(c, c.ID("id"))
	if err != nil {
		return err
	}
	if iv.S("mode") == "live" {
		return oops("In a live interview the coach moves on.")
	}
	if err := s.tx(func(t *sql.Tx) error {
		now := platform.Now()
		if _, err := tick(t, iv.I("id"), now); err != nil {
			return err
		}
		n, err := changed(t, "UPDATE asked SET status='skipped',draft='' WHERE id=? AND interview_id=? AND status='now'", num(c.F("q")), iv.I("id"))
		if err != nil || n == 0 {
			return err
		}
		return advance(t, iv.I("id"), now)
	}); err != nil {
		return err
	}
	return s.after(c, iv.I("id"))
}

func (s *service) finish(c *ctx) error {
	iv, err := s.mine(c, c.ID("id"))
	if err != nil {
		return err
	}
	if iv.S("mode") == "live" {
		return oops("The coach ends a live interview.")
	}
	if err := s.close(iv.I("id")); err != nil {
		return err
	}
	return s.after(c, iv.I("id"))
}

// close ends an interview early. Open questions count as skipped.
func (s *service) close(id int64) error {
	return s.tx(func(t *sql.Tx) error {
		now := platform.Now()
		if _, err := tick(t, id, now); err != nil {
			return err
		}
		n, err := changed(t, "UPDATE interviews SET status='done',finished_at=? WHERE id=? AND status IN('running','paused','lobby')", now, id)
		if err != nil || n == 0 {
			return err
		}
		_, err = t.Exec("UPDATE asked SET status='skipped' WHERE interview_id=? AND status IN('open','now')", id)
		return err
	})
}

// newTake opens a recording. Nothing is stored without a consent on file.
func (s *service) newTake(c *ctx) error {
	iv, err := s.mine(c, c.ID("id"))
	if err != nil {
		return err
	}
	ok := s.consent(c)
	if ok == nil {
		return c.JSON(403, Row{"error": "Agree to the recording first."})
	}
	kind, _, _ := strings.Cut(c.F("mime"), ";")
	ext := audioTypes[kind]
	if ext == "" {
		return c.JSON(422, Row{"error": "This browser records in a format that is not supported."})
	}
	q := num(c.F("q"))
	if s.a.DB.Int("SELECT COUNT(*) FROM asked WHERE id=? AND interview_id=? AND status='now'", q, iv.I("id")) == 0 {
		return c.JSON(409, Row{"error": "This question is no longer open."})
	}
	if s.a.DB.Int("SELECT COUNT(*) FROM takes WHERE asked_id=?", q) >= 20 {
		return c.JSON(422, Row{"error": "There are already 20 recordings for this question."})
	}
	keep := min(ok.I("keep"), s.centre(c.WSID()).I("audio_days"))
	now := platform.Now()
	until := now + max(2, keep)*86400 // “not kept” is removed with the finished report, at the latest after two days
	id, err := s.a.DB.Insert("takes", Row{"workspace_id": c.WSID(), "user_id": c.UID(), "interview_id": iv.I("id"), "asked_id": q, "file": platform.Token(16) + ext, "mime": kind, "keep": keep, "delete_at": until, "created_at": now})
	if err != nil {
		return err
	}
	return c.JSON(201, Row{"id": id})
}

func (s *service) take(c *ctx) (Row, error) {
	t, err := s.a.DB.One("SELECT * FROM takes WHERE id=? AND workspace_id=? AND user_id=? AND gone=0", c.ID("id"), c.WSID(), c.UID())
	if err == nil && t == nil {
		err = platform.ErrNotFound
	}
	return t, err
}

// addPart appends a piece of a recording. The browser may send the same piece again after a lost connection.
func (s *service) addPart(c *ctx) error {
	t, err := s.take(c)
	if err != nil {
		return err
	}
	b, err := io.ReadAll(io.LimitReader(c.R.Body, 4<<20))
	if err != nil {
		return err
	}
	n, have := c.ID("n"), int64(0)
	err = s.tx(func(x *sql.Tx) error { // the write lock keeps pieces of one recording in order
		have = txInt(x, "SELECT parts FROM takes WHERE id=?", t.I("id"))
		if n != have {
			return nil
		}
		size := txInt(x, "SELECT bytes FROM takes WHERE id=?", t.I("id"))
		if size+int64(len(b)) > maxTake {
			return oops("This recording is too long. Stop it and start a new one.")
		}
		f, err := os.OpenFile(filepath.Join(s.audio, t.S("file")), os.O_CREATE|os.O_WRONLY, 0o600)
		if err != nil {
			return err
		}
		if _, err = f.WriteAt(b, size); err != nil {
			_ = f.Close()
			return err
		}
		if err = f.Close(); err != nil {
			return err
		}
		have++
		_, err = x.Exec("UPDATE takes SET parts=parts+1,bytes=bytes+?,secs=MAX(secs,?) WHERE id=?", len(b), bounded(num(c.F("secs")), t), t.I("id"))
		return err
	})
	if err != nil {
		return err
	}
	return c.JSON(200, Row{"next": have})
}

// bounded limits the length that a browser reports to the time that really passed.
func bounded(secs int64, take Row) int64 {
	return max(0, min(secs, platform.Now()-take.I("created_at")+2))
}

func (s *service) endTake(c *ctx) error {
	t, err := s.take(c)
	if err != nil {
		return err
	}
	if c.F("drop") == "1" {
		if s.a.DB.Int("SELECT COUNT(*) FROM asked WHERE id=? AND status='now'", t.I("asked_id")) == 0 {
			return oops("The question is already answered.")
		}
		if err := s.dropFile(t.S("file")); err != nil {
			return err
		}
		if _, err := s.a.DB.Run("DELETE FROM takes WHERE id=?", t.I("id")); err != nil {
			return err
		}
		return c.JSON(200, Row{"ok": true})
	}
	_, err = s.a.DB.Run("UPDATE takes SET secs=MAX(secs,?) WHERE id=?", bounded(num(c.F("secs")), t), t.I("id"))
	if err != nil {
		return err
	}
	return c.JSON(200, Row{"ok": true})
}

// play sends a recording to the person or to a coach who may open the report.
func (s *service) play(c *ctx) error {
	t, err := s.a.DB.One("SELECT * FROM takes WHERE id=? AND workspace_id=? AND gone=0", c.ID("id"), c.WSID())
	if err != nil {
		return err
	}
	if t == nil {
		return platform.ErrNotFound
	}
	if _, _, err := s.open(c, t.I("interview_id")); err != nil {
		return err
	}
	f, err := os.Open(filepath.Join(s.audio, t.S("file")))
	if err != nil {
		return platform.ErrNotFound
	}
	defer f.Close()
	c.W.Header().Set("Content-Type", t.S("mime"))
	c.W.Header().Set("Cache-Control", "private, no-store")
	http.ServeContent(c.W, c.R, "", time.Unix(t.I("created_at"), 0), f)
	return nil
}

// sweepAudio deletes recordings whose time is over, and files that no record knows.
func (s *service) sweepAudio(now time.Time) {
	rs, _ := s.a.DB.All("SELECT id,file FROM takes WHERE gone=0 AND delete_at<=? LIMIT 500", now.Unix())
	for _, r := range rs {
		if s.dropFile(r.S("file")) == nil {
			_, _ = s.a.DB.Run("UPDATE takes SET gone=1 WHERE id=?", r.I("id"))
		}
	}
	es, _ := os.ReadDir(s.audio)
	for _, e := range es {
		if i, err := e.Info(); err == nil && now.Sub(i.ModTime()) > time.Hour && s.a.DB.Int("SELECT COUNT(*) FROM takes WHERE file=? AND gone=0", e.Name()) == 0 {
			_ = s.dropFile(e.Name())
		}
	}
}

// nextFollow finds a follow-up question: from the model when one is connected and quick, else from the rules.
func (s *service) nextFollow(x context.Context, iv, q Row, a Said) (follow, string) {
	k := ask(q, iv, nil)
	own := []string{}
	if q.S("follow") != "" {
		own = append(own, q.S("follow"))
	}
	f := followUp(k, a, judge(k, a), own)
	if f.Text == "" {
		return f, ""
	}
	if m, err := s.modelFollow(x, iv, q, a.Text); err == nil && m.Text != "" {
		return m, "model"
	}
	return f, "rules"
}
