package app

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"os"
	"path/filepath"
	"time"

	"github.com/imranbru99/interview-practice-app-source-code/internal/model"
	"github.com/imranbru99/interview-practice-app-source-code/internal/platform"
)

const maxTries = 3

// enqueue adds work in the same transaction as the answer, so neither can exist without the other.
func enqueue(t *sql.Tx, ws, iv, q int64, kind string) error {
	if _, err := t.Exec("DELETE FROM jobs WHERE asked_id=? AND status='queued'", q); err != nil {
		return err
	}
	_, err := txInsert(t, "jobs", Row{"workspace_id": ws, "interview_id": iv, "asked_id": q, "kind": kind, "created_at": platform.Now()})
	return err
}

// recoverJobs puts work back that was interrupted by a restart.
func (s *service) recoverJobs() error {
	_, err := s.a.DB.Run("UPDATE jobs SET status='queued',run_at=0,note='Started again after a restart' WHERE status='running'")
	return err
}

func (s *service) poke() {
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

// work takes jobs one after the other until the server stops.
func (s *service) work(bg context.Context) {
	t := time.NewTicker(2 * time.Second)
	defer t.Stop()
	for bg.Err() == nil {
		if s.step(bg) {
			continue
		}
		select {
		case <-bg.Done():
		case <-t.C:
		case <-s.wake:
		}
	}
}

// step runs one job and reports whether there was one.
func (s *service) step(bg context.Context) bool {
	j, err := s.a.DB.One("UPDATE jobs SET status='running',tries=tries+1 WHERE id=(SELECT id FROM jobs WHERE status='queued' AND run_at<=? ORDER BY id LIMIT 1) RETURNING *", platform.Now())
	if err != nil || j == nil {
		return false
	}
	s.poke() // the other worker may look for more
	err = s.run(bg, j)
	if bg.Err() != nil {
		return false // the job stays "running" and is taken up again at the next start
	}
	id, st, note, at := j.I("id"), "done", "", int64(0)
	var again *retry
	switch {
	case errors.As(err, &again):
		st, note, at = "queued", again.Error(), platform.Now()+again.wait
	case err != nil:
		slog.Error("queue", "job", id, "err", err)
		st, note = "failed", "Internal error, see the server log"
		_, _ = s.a.DB.Run("UPDATE asked SET state='done' WHERE id=? AND state='queued'", j.I("asked_id"))
	}
	_, _ = s.a.DB.Run("UPDATE jobs SET status=?,note=?,run_at=?,done_at=? WHERE id=? AND status='running'", st, note, at, platform.Now(), id)
	s.settle(j.I("interview_id"))
	s.changed(j.I("workspace_id"), j.I("interview_id"))
	return true
}

type retry struct {
	error
	wait int64
}

func (s *service) changed(ws, iv int64) {
	s.a.Hub.Publish(fmt.Sprintf("ws:%d", ws), fmt.Sprintf("interview-%d", iv), Row{"id": iv})
	s.a.Hub.Publish(fmt.Sprintf("ws:%d", ws), "queue", Row{})
}

func (s *service) run(x context.Context, j Row) (err error) {
	defer func() {
		if v := recover(); v != nil {
			err = fmt.Errorf("panic: %v", v)
		}
	}()
	q, err := s.a.DB.One("SELECT * FROM asked WHERE id=?", j.I("asked_id"))
	if err != nil || q == nil {
		return err
	}
	iv, err := s.a.DB.One("SELECT * FROM interviews WHERE id=?", q.I("interview_id"))
	if err != nil || iv == nil {
		return err
	}
	if j.S("kind") == "hear" {
		if err := s.hear(x, j, iv, q); err != nil {
			return err
		}
		if q, err = s.a.DB.One("SELECT * FROM asked WHERE id=?", q.I("id")); err != nil || q == nil || q.S("answer") == "" {
			return err
		}
		// a retry from here on must not listen again
		_, _ = s.a.DB.Run("UPDATE jobs SET kind='judge',tries=1 WHERE id=?", j.I("id"))
		j["tries"] = int64(1)
	}
	return s.assess(x, j, iv, q)
}

// assess writes the feedback. The rules answer at once; a connected model may then go deeper.
func (s *service) assess(x context.Context, j, iv, q Row) error {
	earlier := []string{}
	rs, err := s.a.DB.All("SELECT answer FROM asked WHERE interview_id=? AND parent_id=0 AND status='answered' AND pos<? ORDER BY pos", iv.I("id"), q.I("pos"))
	if err != nil {
		return err
	}
	if q.I("parent_id") == 0 {
		for _, r := range rs {
			earlier = append(earlier, r.S("answer"))
		}
	}
	k := ask(q, iv, earlier)
	v := judge(k, Said{Text: q.S("answer"), Secs: int(q.I("spoken")), Spoken: q.I("spoken") > 0 && !q.B("edited") || q.I("spoken") > 0 && q.S("source") == "recorded"})
	// the same text must still be there: a corrected transcript has its own job
	n, err := s.a.DB.Changed("UPDATE asked SET verdict=?,score=? WHERE id=? AND answer=?", toJSON(v), v.Score, q.I("id"), q.S("answer"))
	if err != nil || n == 0 {
		return err
	}
	note := ""
	if m := s.model(iv.I("workspace_id")); m.Ready() && v.Words >= 8 {
		s.changed(iv.I("workspace_id"), iv.I("id"))
		w, err := s.modelJudge(forWS(x, iv.I("workspace_id")), m, k, q.S("answer"), v)
		var f *model.Failure
		switch {
		case err == nil:
			v = w
		case x.Err() != nil:
			return err
		case errors.As(err, &f) && f.Passing() && j.I("tries") < maxTries:
			return &retry{fmt.Errorf("%s. Trying again soon", up(f.Error())), 5 * j.I("tries") * j.I("tries")}
		default:
			note = "No feedback from the model: " + err.Error() + "."
		}
	}
	return s.tx(func(t *sql.Tx) error {
		n, err := changed(t, "UPDATE asked SET verdict=?,score=?,state='done',model_note=? WHERE id=? AND answer=?", toJSON(v), v.Score, note, q.I("id"), q.S("answer"))
		if err != nil || n == 0 {
			return err
		}
		if n, err = changed(t, "UPDATE asked SET carded=1 WHERE id=? AND carded=0 AND parent_id=0", q.I("id")); err != nil || n == 0 {
			return err
		}
		return s.learn(t, iv, q, v.Score)
	})
}

// settle completes an interview when nothing is left in the queue. It may be called any number of times.
func (s *service) settle(id int64) {
	iv, _ := s.a.DB.One("SELECT i.*,(SELECT COUNT(*) FROM asked q WHERE q.interview_id=i.id AND q.state='queued') AS waiting FROM interviews i WHERE id=? AND status='done'", id)
	if iv == nil || iv.I("waiting") > 0 {
		return
	}
	qs, _ := s.a.DB.All("SELECT score,parent_id FROM asked WHERE interview_id=? AND status='answered' AND score>=0", id)
	sum, w := 0.0, 0.0
	for _, q := range qs {
		f := 1.0
		if q.I("parent_id") > 0 {
			f = .5 // a follow-up counts half
		}
		sum, w = sum+f*float64(q.I("score")), w+f
	}
	score := -1
	if w > 0 {
		score = int(math.Round(sum / w))
	}
	_, _ = s.a.DB.Run("UPDATE interviews SET score=? WHERE id=?", score, id)
	won, _ := s.a.DB.Changed("UPDATE interviews SET ready_at=? WHERE id=? AND ready_at=0", platform.Now(), id)
	if won == 0 {
		return
	}
	// recordings that should not be kept go as soon as the report is ready
	ts, _ := s.a.DB.All("SELECT id,file FROM takes WHERE interview_id=? AND keep=0 AND gone=0 AND NOT EXISTS(SELECT 1 FROM asked q WHERE q.id=takes.asked_id AND q.state='notext')", id)
	for _, t := range ts {
		if s.dropFile(t.S("file")) == nil {
			_, _ = s.a.DB.Run("UPDATE takes SET gone=1 WHERE id=?", t.I("id"))
		}
	}
	if len(qs) > 0 {
		s.a.Notify(iv.I("user_id"), "Your feedback is ready: "+iv.S("role"), at(id))
	}
	if iv.I("assignment_id") > 0 {
		if a, _ := s.a.DB.One("SELECT a.*,u.name AS person FROM assignments a JOIN users u ON u.id=? WHERE a.id=?", iv.I("user_id"), iv.I("assignment_id")); a != nil && a.I("created_by") != iv.I("user_id") {
			s.a.Notify(a.I("created_by"), a.S("person")+" finished “"+a.S("title")+"”", at(id))
		}
		s.a.Hub.Publish(fmt.Sprintf("ws:%d", iv.I("workspace_id")), "class", Row{})
	}
}

// hear turns the recordings of an answer into text.
func (s *service) hear(x context.Context, j, iv, q Row) error {
	giveUp := func(why string) error {
		_, err := s.a.DB.Run("UPDATE asked SET state='notext',model_note=? WHERE id=?", why, q.I("id"))
		return err
	}
	e := s.ear(iv.I("workspace_id"))
	if !e.Ready() {
		return giveUp("No transcription service is connected. Type what you said to get feedback.")
	}
	ts, err := s.a.DB.All("SELECT * FROM takes WHERE asked_id=? AND gone=0 AND bytes>0 ORDER BY id", q.I("id"))
	if err != nil {
		return err
	}
	text := ""
	for _, t := range ts {
		part, err := s.hearOne(x, e, iv, t)
		if err != nil {
			if x.Err() != nil {
				return err
			}
			var f *model.Failure
			if errors.As(err, &f) && f.Passing() && j.I("tries") < maxTries {
				return &retry{fmt.Errorf("%s. Trying again soon", up(f.Error())), 5 * j.I("tries") * j.I("tries")}
			}
			return giveUp("The recording could not be written down: " + err.Error() + ". Type what you said to get feedback.")
		}
		text += " " + part
	}
	if text = cut(12000, tidyText(text)); text == "" {
		return giveUp("No speech was found in the recording. Type what you said to get feedback.")
	}
	_, err = s.a.DB.Run("UPDATE asked SET answer=? WHERE id=? AND answer=''", text, q.I("id"))
	return err
}

func (s *service) hearOne(x context.Context, e model.Endpoint, iv, t Row) (string, error) {
	f, err := os.Open(filepath.Join(s.audio, t.S("file")))
	if err != nil {
		return "", errors.New("the recording is no longer there")
	}
	defer f.Close()
	ws := iv.I("workspace_id")
	price := s.centre(ws).I("hear_price") * 10000 // hundredths of a dollar per minute to millionths
	cost := price * max(1, t.I("secs")) / 60
	if err := s.reserve(ws, cost); err != nil {
		return "", err
	}
	text, err := e.Transcribe(x, "answer"+audioTypes[t.S("mime")], f, iv.S("lang"))
	ok := 1
	if err != nil {
		s.release(ws, cost)
		cost, ok = 0, 0
	}
	_, _ = s.a.DB.Insert("spend", Row{"workspace_id": ws, "purpose": "transcript", "model": e.Name, "seconds": t.I("secs"), "micros": cost, "ok": ok, "created_at": platform.Now()})
	return text, err
}
