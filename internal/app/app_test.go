package app

import (
	"archive/zip"
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/imranbru99/interview-practice-app-source-code/internal/platform"
)

type world struct {
	*testing.T
	s   *service
	db  *platform.DB
	srv *httptest.Server
	ws  int64
}

type browser struct {
	w  *world
	hc *http.Client
}

// start opens the demo workspace with the real templates. No worker runs: tests take the jobs themselves.
func start(t *testing.T) *world {
	t.Helper()
	a, err := platform.New(platform.Config{DataDir: t.TempDir(), BaseURL: "http://saywell.test", Secret: strings.Repeat("s", 32), AllowPrivateNet: true, Demo: true}, Brand, os.DirFS("../../web"))
	if err != nil {
		t.Fatal(err)
	}
	s, err := prepare(a)
	if err != nil {
		t.Fatal(err)
	}
	if err := a.SeedDemo(Seed); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(a.Handler())
	t.Cleanup(func() { srv.CloseClientConnections(); srv.Close(); _ = a.DB.Close() })
	return &world{t, s, a.DB, srv, a.DB.Int("SELECT id FROM workspaces WHERE name='Harbour Street Job Centre'")}
}

func (w *world) str(q string, args ...any) (v string) {
	r, err := w.db.One(q, args...)
	if err != nil {
		w.Errorf("%s: %v", q, err)
	}
	for k := range r {
		v = r.S(k)
	}
	return v
}

func (w *world) uid(name string) int64 {
	return w.db.Int("SELECT id FROM users WHERE email=?1||'@demo.test' OR email=?1||'@example.com'", name)
}

func (w *world) as(name string) *browser {
	w.Helper()
	j, _ := cookiejar.New(nil)
	b := &browser{w, &http.Client{Jar: j}}
	if name != "" {
		if _, body := b.post("/login", "email", name+"@demo.test", "password", "demo-pass-2026"); strings.Contains(body, "Wrong") {
			w.Fatalf("login of %s failed", name)
		}
	}
	return b
}

func (b *browser) do(r *http.Request) (int, string) {
	b.w.Helper()
	res, err := b.hc.Do(r)
	if err != nil {
		b.w.Error(err)
		return 0, ""
	}
	defer res.Body.Close()
	x, _ := io.ReadAll(res.Body)
	return res.StatusCode, string(x)
}

func (b *browser) get(path string) (int, string) {
	b.w.Helper()
	r, _ := http.NewRequest("GET", b.w.srv.URL+path, nil)
	return b.do(r)
}

func (b *browser) post(path string, kv ...string) (int, string) {
	b.w.Helper()
	v := url.Values{}
	for i := 0; i+1 < len(kv); i += 2 {
		v.Add(kv[i], kv[i+1])
	}
	r, _ := http.NewRequest("POST", b.w.srv.URL+path, strings.NewReader(v.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	return b.do(r)
}

func (b *browser) upload(path, field, name string, data []byte, kv ...string) (int, string) {
	b.w.Helper()
	var x bytes.Buffer
	m := multipart.NewWriter(&x)
	for i := 0; i+1 < len(kv); i += 2 {
		_ = m.WriteField(kv[i], kv[i+1])
	}
	f, _ := m.CreateFormFile(field, name)
	_, _ = f.Write(data)
	_ = m.Close()
	r, _ := http.NewRequest("POST", b.w.srv.URL+path, &x)
	r.Header.Set("Content-Type", m.FormDataContentType())
	return b.do(r)
}

func (b *browser) want(code int, path string, parts ...string) string {
	b.w.Helper()
	c, body := b.get(path)
	if c != code {
		b.w.Errorf("GET %s: %d, want %d", path, c, code)
	}
	for _, p := range parts {
		if !strings.Contains(body, p) {
			b.w.Errorf("GET %s has no %q", path, p)
		}
	}
	return body
}

func (w *world) drain() {
	for w.s.step(context.Background()) {
	}
}

func (w *world) newest(user string) int64 {
	return w.db.Int("SELECT MAX(id) FROM interviews WHERE user_id=?", w.uid(user))
}

func TestInterviewFromStartToEnd(t *testing.T) {
	w := start(t)
	c := w.as("editor")
	code, body := c.upload("/app/interviews", "cv_file", "cv.pdf", read(t, "testdata/plain.pdf"), "role", "Booking clerk", "level", "junior", "lang", "en", "kind", "behavioural", "style", "customer", "minutes", "6", "job", "You need Excel and customer service.", "follow", "1")
	id := w.newest("editor")
	if code != 200 || !strings.Contains(body, "Booking clerk") || !strings.Contains(w.str("SELECT cv FROM interviews WHERE id=?", id), "80 rooms") {
		t.Fatalf("plan: %d", code)
	}
	p := at(id)
	c.post(p+"/plan", "do", "add", "own", "Why do you like trains?")
	first := w.db.Int("SELECT id FROM asked WHERE interview_id=? ORDER BY pos LIMIT 1", id)
	c.post(p+"/plan", "do", fmt.Sprintf("down:%d", first), fmt.Sprintf("text%d", first), "Tell me about a reworded question.", "follow", "1")
	if w.db.Int("SELECT id FROM asked WHERE interview_id=? ORDER BY pos LIMIT 1", id) == first || !strings.Contains(c.want(200, p), "reworded question") {
		t.Error("the plan was not changed")
	}
	c.post(p + "/start")
	now := func() Row {
		r, _ := w.db.One("SELECT * FROM asked WHERE interview_id=? AND status='now'", id)
		return r
	}
	q := now()
	if q == nil {
		t.Fatal("no open question")
	}
	c.want(200, p+"/room", q.S("text"))
	if _, b := c.post(p+"/draft", "q", fmt.Sprint(q.I("id")), "text", "half a sent"); !strings.Contains(b, `"current":true`) {
		t.Error(b)
	}
	c.want(200, p+"/room", "half a sent") // reconnecting keeps the text
	c.post(p + "/pause")
	if strings.Contains(c.want(200, p+"/room", "Paused"), "half a sent") {
		t.Error("the question is visible while paused")
	}
	c.post(p + "/resume")
	// ten clicks at the same moment save one answer
	var wg sync.WaitGroup
	for range 10 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			c.post(p+"/answer", "q", fmt.Sprint(q.I("id")), "text", "We were a team and we did it together. We had a plan and it was fine.")
		}()
	}
	wg.Wait()
	if n := w.db.Int("SELECT COUNT(*) FROM jobs WHERE asked_id=?", q.I("id")); n != 1 {
		t.Errorf("%d jobs for one answer", n)
	}
	if n := w.db.Int("SELECT COUNT(*) FROM asked WHERE interview_id=? AND status='now'", id); n != 1 {
		t.Errorf("%d open questions", n)
	}
	if n := w.db.Int("SELECT COUNT(*) FROM asked WHERE parent_id=?", q.I("id")); n != 1 {
		t.Errorf("%d follow-up questions", n)
	}
	for i := 0; now() != nil; i++ {
		if i == 1 {
			c.post(p+"/skip", "q", fmt.Sprint(now().I("id")))
			continue
		}
		c.post(p+"/answer", "q", fmt.Sprint(now().I("id")), "text", goodStory)
		if i > 30 {
			t.Fatal("the interview does not end")
		}
	}
	c.want(200, p, "in the queue")
	w.drain()
	iv, _ := w.db.One("SELECT * FROM interviews WHERE id=?", id)
	if iv.S("status") != "done" || iv.I("score") < 1 {
		t.Errorf("status %s, score %d", iv.S("status"), iv.I("score"))
	}
	var sum, n int64
	rs, _ := w.db.All("SELECT score,parent_id FROM asked WHERE interview_id=? AND status='answered'", id)
	for _, r := range rs {
		f := int64(2)
		if r.I("parent_id") > 0 {
			f = 1 // a follow-up counts half
		}
		sum, n = sum+f*r.I("score"), n+f
	}
	if d := iv.I("score") - sum/n; d < -1 || d > 1 {
		t.Errorf("score %d, average of the answers %d", iv.I("score"), sum/n)
	}
	c.want(200, p, "A stronger version", "Next exercise", "Skipped.")
	c.post(p+"/transcript", "q", fmt.Sprint(q.I("id")), "text", goodStory)
	w.drain()
	if w.db.Int("SELECT edited FROM asked WHERE id=?", q.I("id")) == 0 {
		t.Error("the correction is not marked")
	}
	// the private link
	c.post(p+"/share", "on", "1")
	link := "/r/" + w.str("SELECT share_token FROM interviews WHERE id=?", id)
	out := w.as("")
	if strings.Contains(out.want(200, link, "Booking clerk"), "double room") {
		t.Error("the link shows answers although that was not chosen")
	}
	c.post(p+"/share", "on", "0")
	c.post(p+"/share", "on", "1", "text", "1")
	out.want(404, link)
	link = "/r/" + w.str("SELECT share_token FROM interviews WHERE id=?", id)
	out.want(200, link, "double room")
	c.post(p+"/share", "on", "0")
	out.want(404, link)
	c.post(p + "/delete")
	c.want(404, p)
}

func read(t *testing.T, f string) []byte {
	b, err := os.ReadFile(f)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestRecording(t *testing.T) {
	w := start(t)
	c := w.as("manager") // a coach can practise as well
	c.post("/app/interviews", "role", "Coach", "level", "mid", "lang", "en", "kind", "hr", "style", "customer", "minutes", "6")
	id := w.newest("manager")
	p := at(id)
	c.post(p + "/start")
	q := fmt.Sprint(w.db.Int("SELECT id FROM asked WHERE interview_id=? AND status='now'", id))
	if code, _ := c.post(p+"/takes", "q", q, "mime", "audio/webm;codecs=opus"); code != 403 {
		t.Errorf("recording without consent: %d", code)
	}
	c.post("/app/consent", "agree", "1", "keep", "7")
	if code, _ := c.post(p+"/takes", "q", q, "mime", "text/html"); code != 422 {
		t.Errorf("strange format: %d", code)
	}
	_, b := c.post(p+"/takes", "q", q, "mime", "audio/webm;codecs=opus")
	var a struct{ ID, Next int64 }
	_ = json.Unmarshal([]byte(b), &a)
	send := func(n int, data string) int64 {
		r, _ := http.NewRequest("POST", fmt.Sprintf("%s/app/takes/%d/parts/%d?secs=2", w.srv.URL, a.ID, n), strings.NewReader(data))
		r.Header.Set("Content-Type", "application/octet-stream")
		_, b := c.do(r)
		var x struct{ Next int64 }
		_ = json.Unmarshal([]byte(b), &x)
		return x.Next
	}
	send(0, "one ")
	send(0, "one ") // sent twice after a lost reply
	if n := send(2, "three"); n != 1 {
		t.Errorf("a gap was accepted, next is %d", n)
	}
	send(1, "two")
	c.post(fmt.Sprintf("/app/takes/%d/end", a.ID), "secs", "2")
	c.want(200, p+"/room", "Recording 1")
	audio := fmt.Sprintf("/app/takes/%d", a.ID)
	if _, b := c.get(audio); b != "one two" {
		t.Errorf("audio is %q", b)
	}
	for _, other := range []string{"editor", "viewer", "owner", "admin"} { // private practice stays private, also for the owner
		b := w.as(other)
		for _, x := range []string{audio, p} {
			if code, _ := b.get(x); code != 404 && code != 403 {
				t.Errorf("%s got %d for %s", other, code, x)
			}
		}
	}
	c.post(p+"/answer", "q", q) // no text and no transcription service
	c.post(p + "/finish")
	w.drain()
	c.want(200, p, "Type what you said")
	c.post(p+"/coaches", "on", "1")
	w.as("owner").want(200, audio)
	if code, _ := w.as("viewer").get(audio); code == 200 {
		t.Error("the viewer hears a recording")
	}
	file := filepath.Join(w.s.audio, w.str("SELECT file FROM takes WHERE id=?", a.ID))
	w.s.sweepAudio(time.Now().AddDate(0, 0, 6))
	if _, err := os.Stat(file); err != nil {
		t.Error("deleted too early")
	}
	w.s.sweepAudio(time.Now().AddDate(0, 0, 8))
	if _, err := os.Stat(file); err == nil {
		t.Error("the file is still there after its time")
	}
	c.want(200, p, "The recording was deleted")
}

// Every page in every state a record can have, for every role.
func TestPages(t *testing.T) {
	w := start(t)
	ed := w.uid("editor")
	for i, st := range []string{"plan", "running", "paused", "done", "lobby"} { // empty and half finished records
		id, _ := w.db.Insert("interviews", Row{"workspace_id": w.ws, "user_id": ed, "role": "State " + st, "level": "mid", "lang": []string{"en", "es", "bn"}[i%3], "kind": "language", "style": "customer", "minutes": 5, "status": st, "coach_id": w.uid("manager"), "mode": map[bool]string{true: "live", false: "solo"}[st == "lobby"], "created_at": platform.Now()})
		_, _ = w.db.Insert("asked", Row{"workspace_id": w.ws, "interview_id": id, "pos": 100, "text": "Bare question", "kind": "language", "status": map[string]string{"plan": "open", "running": "now", "paused": "now", "done": "answered", "lobby": "open"}[st], "secs": 60})
	}
	paths := []string{"/app", "/app/interviews", "/app/interviews/new", "/app/practice", "/app/progress", "/app/stories", "/app/stories/new", "/app/mocks", "/app/certificates", "/app/my-data", "/app/classes", "/app/packs", "/app/packs?kind=choice", "/app/centre", "/app/team", "/app/billing", "/app/settings", "/app/support", "/app/activity"}
	add := func(table, path string) {
		rs, _ := w.db.All("SELECT id FROM " + table)
		for _, r := range rs {
			paths = append(paths, fmt.Sprintf(path, r.I("id")))
		}
	}
	add("interviews", "/app/interviews/%d")
	add("interviews", "/app/interviews/%d/room")
	add("interviews", "/app/mock/%d")
	add("classes", "/app/classes/%d")
	add("packs", "/app/packs/%d")
	add("stories", "/app/stories/%d")
	for id := int64(1); id < 6; id++ {
		paths = append(paths, fmt.Sprintf("/app/packs/1?edit=%d", w.db.Int("SELECT MAX(id) FROM bank WHERE pack_id=1")-id+1))
	}
	seen := map[string]int{}
	for _, role := range []string{"owner", "manager", "editor", "viewer"} {
		b := w.as(role)
		for _, p := range paths {
			code, body := b.get(p)
			if code != 200 && code != 403 && code != 404 {
				t.Errorf("%s %s: %d", role, p, code)
			}
			if code == 200 {
				seen[role]++
				if !strings.Contains(body, "</html>") || strings.Contains(body, "&lt;nil&gt;") || strings.Contains(body, "<nil>") || strings.Contains(body, "%!") {
					t.Errorf("%s %s: broken page", role, p)
				}
			}
		}
	}
	if seen["owner"] < 40 || seen["manager"] < 35 || seen["editor"] < 25 || seen["viewer"] > 12 {
		t.Errorf("pages opened: %v", seen)
	}
	out := w.as("")
	for _, p := range []string{"/", "/features", "/pricing", "/docs", "/faq", "/privacy", "/terms", "/status", "/blog", "/login", "/register", "/forgot", "/verify"} {
		out.want(200, p, "</html>")
	}
	code := w.str("SELECT code FROM certificates")
	out.want(200, "/verify/"+code, "Amara Nwosu", "6.5")
	_, _ = w.db.Run("UPDATE certificates SET revoked_at=? WHERE code=?", platform.Now(), code)
	out.want(200, "/verify/"+code, "withdrawn")
	out.want(404, "/verify/nothing")
	out.want(404, "/r/nothing")
}

func TestRolesAndWorkspaces(t *testing.T) {
	w := start(t)
	ed, vi, mg := w.as("editor"), w.as("viewer"), w.as("manager")
	own := w.db.Int("SELECT id FROM interviews WHERE user_id=? AND status='done' AND assignment_id=0 AND coaches=0", w.uid("editor"))
	amara := w.db.Int("SELECT id FROM interviews WHERE user_id=?", w.uid("amara"))
	take := w.db.Int("SELECT id FROM takes")
	mg.want(404, at(own)) // private practice
	mg.want(200, at(amara))
	mg.want(200, fmt.Sprintf("/app/takes/%d", take))
	ed.want(404, at(amara))
	for _, p := range []string{at(own), at(amara), fmt.Sprintf("/app/takes/%d", take)} {
		if c, _ := vi.get(p); c == 200 {
			t.Errorf("the viewer opened %s", p)
		}
	}
	if s := vi.want(200, "/app/classes/1", "Amara Nwosu"); strings.Contains(s, at(amara)) || strings.Contains(s, "Assign an interview") {
		t.Error("the viewer sees links or forms of the coach")
	}
	vi.want(200, "/app/classes/1/report.csv", "Amara Nwosu")
	for _, p := range []string{"/app/classes/1", "/app/classes/1/report.csv", "/app/packs/1/export.csv", "/app/packs", "/app/centre"} {
		if c, _ := ed.get(p); c == 200 {
			t.Errorf("the candidate opened %s", p)
		}
	}
	if c, _ := mg.get("/app/centre"); c == 200 {
		t.Error("a coach opened the centre settings")
	}
	// writes that a role may not do
	count := func() string {
		x := ""
		for _, tb := range []string{"classes", "class_people", "assignments", "packs", "bank", "interviews", "comments", "certificates", "stories", "centre"} {
			x += fmt.Sprintf("%s=%d ", tb, w.db.Int("SELECT COUNT(*) FROM "+tb))
		}
		return x
	}
	before := count()
	for _, b := range []*browser{ed, vi} {
		b.post("/app/classes", "name", "x")
		b.post("/app/classes/1", "do", "delete")
		b.post("/app/classes/1/people", "user", "1")
		b.post("/app/classes/1/assignments", "role", "x", "kind", "hr", "level", "mid", "lang", "en", "style", "customer", "minutes", "10", "due", "2099-01-01")
		b.post("/app/assignments/1/delete")
		b.post("/app/packs", "name", "x")
		b.post("/app/packs/1", "do", "delete-pack")
		b.post("/app/mocks", "person", fmt.Sprint(w.uid("amara")), "role", "x")
		b.post("/app/centre", "audio_days", "0")
		b.post("/app/centre/erase", "person", fmt.Sprint(w.uid("amara")), "word", "ERASE")
		b.post(at(amara) + "/delete")
		b.post(at(amara)+"/comments", "q", "1", "body", "x")
	}
	vi.post("/app/interviews", "role", "x", "kind", "hr", "level", "mid", "lang", "en", "style", "customer", "minutes", "10")
	vi.post("/app/stories", "title", "x")
	mg.post("/app/centre/erase", "person", fmt.Sprint(w.uid("amara")), "word", "ERASE")
	mg.post(at(own)+"/comments", "q", "1", "body", "x")
	if after := count(); after != before {
		t.Errorf("before %s\nafter  %s", before, after)
	}
	// another workspace sees nothing
	foreign := w.as("admin")
	for _, p := range []string{"/app/classes/1", "/app/classes/1/report.csv", "/app/packs/1", "/app/packs/1/export.csv", at(own), at(amara), "/app/mock/19", fmt.Sprintf("/app/takes/%d", take), "/app/stories/1"} {
		if c, _ := foreign.get(p); c != 404 {
			t.Errorf("another workspace got %d for %s", c, p)
		}
	}
	foreign.post("/app/classes/1", "do", "delete")
	foreign.post("/app/packs/1", "do", "delete-pack")
	foreign.post("/app/assignments/1/delete")
	foreign.post("/app/certificates/1/revoke")
	if after := count(); after != before || w.db.Int("SELECT revoked_at FROM certificates") != 0 {
		t.Error("another workspace changed something")
	}
	if strings.Contains(foreign.want(200, "/app/packs"), "Hotel and travel") {
		t.Error("another workspace sees the pack")
	}
}

func (w *world) key(user, role string) string {
	k := "test_" + platform.Token(12)
	if _, err := w.db.Insert("api_keys", Row{"workspace_id": w.ws, "name": "t", "prefix": k[:8], "hash": platform.Hash(k), "role": role, "created_by": w.uid(user), "created_at": platform.Now()}); err != nil {
		w.Fatal(err)
	}
	return k
}

func TestAPI(t *testing.T) {
	w := start(t)
	call := func(key, method, path, body string) (int, string) {
		r, _ := http.NewRequest(method, w.srv.URL+path, strings.NewReader(body))
		r.Header.Set("Authorization", "Bearer "+key)
		return (&browser{w, http.DefaultClient}).do(r)
	}
	ro, rw := w.key("manager", "viewer"), w.key("manager", "editor")
	for _, p := range []string{"/api/v1/classes", "/api/v1/classes/1/report"} {
		if c, b := call(ro, "GET", p, ""); c != 200 || !json.Valid([]byte(b)) {
			t.Errorf("%s: %d %s", p, c, b)
		}
	}
	if _, b := call(ro, "GET", "/api/v1/classes/1/report", ""); strings.Contains(b, "double room") {
		t.Error("answers are part of the class report")
	}
	if c, _ := call(ro, "GET", "/api/v1/interviews", ""); c == 200 {
		t.Error("a read-only key opened interviews")
	}
	if c, _ := call(ro, "POST", "/api/v1/classes/1/assignments", `{}`); c < 400 {
		t.Error("a read-only key assigned an interview")
	}
	if c, b := call(rw, "POST", "/api/v1/classes/1/assignments", `{"role":"Front desk assistant","kind":"hr","minutes":12,"due":"2099-02-01"}`); c != 201 {
		t.Errorf("assign: %d %s", c, b)
	}
	if c, b := call(rw, "POST", "/api/v1/packs/1/questions", `{"kind":"hr","text":"What do you know about night buses here?","points":["travel = bus | drive"]}`); c != 201 {
		t.Errorf("question: %d %s", c, b)
	}
	if c, b := call(rw, "POST", "/api/v1/evaluate", `{"question":"Tell me about a mistake.","kind":"behavioural","points":["repairing it = fixed | corrected"],"answer":"Last year I sent 40 letters to the wrong list. I called everybody and corrected the list."}`); c != 200 || !strings.Contains(b, "score") {
		t.Errorf("evaluate: %d %s", c, b)
	}
	own := w.db.Int("SELECT id FROM interviews WHERE user_id=? AND status='done' AND assignment_id=0", w.uid("editor"))
	if c, _ := call(rw, "GET", fmt.Sprintf("/api/v1/interviews/%d", own), ""); c != 404 {
		t.Errorf("private practice through the API: %d", c)
	}
	other := w.db.Int("SELECT workspace_id FROM members WHERE user_id=?", w.uid("admin"))
	_, _ = w.db.Run("UPDATE api_keys SET workspace_id=?", other)
	for _, p := range []string{"/api/v1/classes/1/report", "/api/v1/packs/1/questions"} {
		if c, _ := call(rw, "GET", p, ""); c == 200 {
			t.Errorf("a key of another workspace opened %s", p)
		}
	}
}

func TestAssignmentsAndPacks(t *testing.T) {
	w := start(t)
	mg, ed := w.as("manager"), w.as("editor")
	csv := w.as("manager").want(200, "/app/packs/1/export.csv", "night shifts")
	mg.post("/app/packs", "name", "Copy")
	pack := w.db.Int("SELECT MAX(id) FROM packs")
	for range 2 { // the second import finds nothing new
		mg.upload(fmt.Sprintf("/app/packs/%d/import", pack), "file", "q.csv", []byte(csv))
	}
	if n, m := w.db.Int("SELECT COUNT(*) FROM bank WHERE pack_id=?", pack), w.db.Int("SELECT COUNT(*) FROM bank WHERE pack_id=1"); n != m {
		t.Errorf("%d questions after import, want %d", n, m)
	}
	if a, b := w.str("SELECT group_concat(points||text||correct,'') FROM bank WHERE pack_id=1"), w.str("SELECT group_concat(points||text||correct,'') FROM bank WHERE pack_id=?", pack); a != b {
		t.Errorf("the copy differs:\n%s\n%s", a, b)
	}
	mg.upload(fmt.Sprintf("/app/packs/%d/import", pack), "file", "q.csv", []byte("kind,question\nhr,A good new question for you?\nnonsense,Another one here?"))
	if w.db.Int("SELECT COUNT(*) FROM bank WHERE text LIKE 'A good new question%'") != 0 {
		t.Error("half of a wrong file was saved")
	}
	id := w.db.Int("SELECT id FROM assignments WHERE title='At the front desk'")
	var wg sync.WaitGroup
	for range 8 { // a double click opens one interview
		wg.Add(1)
		go func() { defer wg.Done(); ed.post(fmt.Sprintf("/app/assignments/%d/start", id)) }()
	}
	wg.Wait()
	if n := w.db.Int("SELECT COUNT(*) FROM interviews WHERE assignment_id=?", id); n != 1 {
		t.Errorf("%d interviews", n)
	}
	iv := w.newest("editor")
	ed.want(200, at(iv), "night shifts", "Your coach chose these questions")
	ed.post(at(iv)+"/plan", "do", "add", "own", "An easy question instead?")
	if w.db.Int("SELECT COUNT(*) FROM asked WHERE interview_id=? AND text LIKE 'An easy%'", iv) != 0 {
		t.Error("an assigned plan was changed")
	}
}

func TestLiveRoom(t *testing.T) {
	w := start(t)
	mg, ed := w.as("manager"), w.as("editor")
	mg.post("/app/mocks", "person", fmt.Sprint(w.uid("editor")), "role", "Night porter", "kind", "hr", "level", "mid", "lang", "en", "minutes", "10")
	id := w.newest("editor")
	p := mockPath(id)
	ed.want(200, p, "Take a breath")
	open := w.db.Int("SELECT id FROM asked WHERE interview_id=? ORDER BY pos LIMIT 1", id)
	ed.post(p+"/ask", "q", fmt.Sprint(open)) // only the coach asks
	if w.db.Int("SELECT COUNT(*) FROM asked WHERE interview_id=? AND status='now'", id) != 0 {
		t.Error("the candidate asked a question")
	}
	res, err := mg.hc.Get(w.srv.URL + p + "/events")
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	got := make(chan string, 1)
	go func() {
		buf, all := make([]byte, 4096), ""
		for {
			n, err := res.Body.Read(buf)
			if all += string(buf[:n]); strings.Contains(all, "typing now") || err != nil {
				got <- all
				return
			}
		}
	}()
	mg.post(p+"/ask", "own", "Why do you like the night?")
	q := fmt.Sprint(w.db.Int("SELECT id FROM asked WHERE interview_id=? AND status='now'", id))
	ed.want(200, p, "Why do you like the night?")
	ed.post(at(id)+"/draft", "q", q, "text", "typing now")
	select {
	case s := <-got:
		if !strings.Contains(s, "typing now") {
			t.Error("the text did not arrive")
		}
	case <-time.After(5 * time.Second):
		t.Error("no event within five seconds")
	}
	ed.post(at(id)+"/answer", "q", q, "text", "I like the night because it is quiet. For example, I read the reports at two.")
	ed.post(p+"/score", "q", q, "s_answer", "4")
	if w.str("SELECT coach_score FROM asked WHERE id=?", q) != "" {
		t.Error("the candidate gave points")
	}
	mg.post(p+"/score", "q", q, "s_answer", "3", "s_structure", "2", "s_detail", "3", "s_clear", "4", "note", "Well said")
	mg.post(p+"/score", "q", q, "s_answer", "9")
	if s := w.str("SELECT coach_score FROM asked WHERE id=?", q); !strings.Contains(s, `"answer":3`) || strings.Contains(s, "9") {
		t.Errorf("points: %s", s)
	}
	if c, _ := w.as("admin").get(p + "/events"); c != 404 {
		t.Errorf("another workspace listens: %d", c)
	}
	mg.post(p + "/end")
	w.drain()
	ed.want(200, at(id), "Well said", "Your coach")
}

func TestJobsSurviveRestart(t *testing.T) {
	w := start(t)
	w.drain()
	q := w.db.Int("SELECT id FROM asked WHERE status='answered' LIMIT 1")
	iv := w.db.Int("SELECT interview_id FROM asked WHERE id=?", q)
	if err := w.s.tx(func(t *sql.Tx) error { return enqueue(t, w.ws, iv, q, "judge") }); err != nil {
		t.Fatal(err)
	}
	_, _ = w.db.Run("UPDATE asked SET state='queued',score=-1 WHERE id=?", q)
	stopped, cancel := context.WithCancel(context.Background())
	cancel()
	w.s.step(stopped) // the server stops in the middle of the work
	if st := w.str("SELECT status FROM jobs ORDER BY id DESC LIMIT 1"); st != "running" {
		t.Fatalf("status %s", st)
	}
	if err := w.s.recoverJobs(); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for range 4 { // several workers never take the same job
		wg.Add(1)
		go func() { defer wg.Done(); w.drain() }()
	}
	wg.Wait()
	j, _ := w.db.One("SELECT * FROM jobs ORDER BY id DESC LIMIT 1")
	if j.S("status") != "done" || j.I("tries") != 2 || w.db.Int("SELECT score FROM asked WHERE id=?", q) < 0 {
		t.Errorf("after the restart: %v", j)
	}
}

func TestBudgetHolds(t *testing.T) {
	w := start(t)
	_, _ = w.db.Run("DELETE FROM spend_month")
	limit := w.s.centre(w.ws).I("budget") * 10000
	var wg sync.WaitGroup
	var mu sync.Mutex
	ok := int64(0)
	for range 40 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if w.s.reserve(w.ws, limit/10) == nil {
				mu.Lock()
				ok++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if sum := w.db.Int("SELECT micros FROM spend_month"); ok != 10 || sum != limit {
		t.Errorf("%d requests passed, booked %d of %d", ok, sum, limit)
	}
}

// A connected service gives a deeper verdict and writes down a recording. Costs are booked.
func TestConnectedServices(t *testing.T) {
	w := start(t)
	w.drain()
	fail := false
	ai := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		if fail {
			http.Error(rw, "down", 503)
			return
		}
		if strings.HasSuffix(r.URL.Path, "/audio/transcriptions") {
			_, _ = io.WriteString(rw, `{"text":"I moved the arrivals list to a spreadsheet because it saves 30 minutes a day."}`)
			return
		}
		b, _ := io.ReadAll(r.Body)
		text := `{\"question\":\"Who used the list afterwards?\",\"why\":\"no result\"}`
		if strings.Contains(string(b), `scores`) {
			text = `{\"scores\":[{\"key\":\"answer\",\"score\":3,\"reason\":\"You name one idea.\",\"quote\":\"moved the arrivals list\"}],\"better\":\"I moved the arrivals list to a spreadsheet, which saves 30 minutes a day.\",\"next\":\"Say who used it.\"}`
		}
		_, _ = io.WriteString(rw, `{"choices":[{"message":{"content":"`+text+`"}}],"usage":{"prompt_tokens":1000,"completion_tokens":100}}`)
	}))
	defer ai.Close()
	ow := w.as("owner")
	ow.post("/app/centre", "audio_days", "30", "use_model", "1", "budget", "5", "llm_base", ai.URL+"/v1", "llm_model", "test-model", "llm_key", "secret-key", "price_in", "2", "price_out", "10", "hear_base", ai.URL+"/v1", "hear_model", "test-ear", "hear_price", "0.01")
	if s := ow.want(200, "/app/centre", "test-model"); strings.Contains(s, "secret-key") || strings.Contains(w.str("SELECT llm_key FROM workspaces WHERE id=?", w.ws), "secret-key") {
		t.Error("the key is readable")
	}
	run := func() int64 {
		id, err := w.s.store(w.ws, w.uid("editor"), Spec{Role: "Clerk", Level: "mid", Lang: "en", Kind: "hr", Style: "customer", Minutes: 3}, []Item{{Text: "What did you improve?", Kind: "hr", Secs: 60, By: "rules", Why: "x"}}, "", nil)
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	ed := w.as("editor")
	id := run()
	ed.post(at(id) + "/start")
	q := w.db.Int("SELECT id FROM asked WHERE interview_id=?", id)
	name := "x.webm"
	_ = os.WriteFile(filepath.Join(w.s.audio, name), []byte("sound"), 0o600)
	_, _ = w.db.Insert("takes", Row{"workspace_id": w.ws, "user_id": w.uid("editor"), "interview_id": id, "asked_id": q, "file": name, "mime": "audio/webm", "parts": 1, "bytes": 5, "secs": 30, "keep": 0, "delete_at": platform.Now() + 86400, "created_at": platform.Now()})
	ed.post(at(id)+"/answer", "q", fmt.Sprint(q))
	ed.post(at(id) + "/finish")
	w.drain()
	ed.want(200, at(id), "saves 30 minutes", `class="by model"`, "You name one idea.", "The recording was deleted")
	if n := w.db.Int("SELECT micros FROM spend_month"); n != 1000*2+100*10+5000 { // 1000 tokens at 2 $, 100 at 10 $, half a minute at 0.01 $
		t.Errorf("booked %d", n)
	}
	fail = true
	id = run()
	ed.post(at(id) + "/start")
	ed.post(at(id)+"/answer", "q", fmt.Sprint(w.db.Int("SELECT id FROM asked WHERE interview_id=?", id)), "text", "I moved the arrivals list to a spreadsheet because it saves 30 minutes a day.")
	ed.post(at(id) + "/finish")
	for range 10 {
		w.drain()
		_, _ = w.db.Run("UPDATE jobs SET run_at=0")
	}
	if ed.want(200, at(id), "A stronger version"); w.db.Int("SELECT score FROM interviews WHERE id=?", id) < 1 {
		t.Error("without the service the rules must give the verdict")
	}
}

func TestExportAndErase(t *testing.T) {
	w := start(t)
	ed := w.as("editor")
	file := filepath.Join(w.s.audio, w.str("SELECT file FROM takes"))
	_, b := ed.get("/app/my-data/export.zip")
	z, err := zip.NewReader(strings.NewReader(b), int64(len(b)))
	if err != nil {
		t.Fatal(err)
	}
	audio, text := 0, ""
	for _, f := range z.File {
		r, _ := f.Open()
		x, _ := io.ReadAll(r)
		_ = r.Close()
		if strings.HasSuffix(f.Name, ".json") {
			text += string(x)
		} else if bytes.Equal(x, demoVoice) {
			audio++
		}
	}
	if audio != 1 || !strings.Contains(text, "double booking") || strings.Contains(text, "Amara") {
		t.Errorf("export: %d recordings, %d bytes of text", audio, len(text))
	}
	all := w.db.Int("SELECT COUNT(*) FROM interviews")
	ed.post("/app/my-data/erase", "word", "no")
	if w.db.Int("SELECT COUNT(*) FROM interviews") != all {
		t.Error("erased without the word")
	}
	ed.post("/app/my-data/erase", "word", "ERASE")
	for _, tb := range []string{"interviews", "takes", "stories", "cards", "picks", "consents", "certificates", "comments"} {
		if n := w.db.Int("SELECT COUNT(*) FROM "+tb+" WHERE user_id=?", w.uid("editor")); n != 0 {
			t.Errorf("%d %s left", n, tb)
		}
	}
	if _, err := os.Stat(file); err == nil {
		t.Error("the recording is still on the disk")
	}
	if w.db.Int("SELECT COUNT(*) FROM interviews WHERE user_id=?", w.uid("amara")) != 2 {
		t.Error("somebody else lost practice")
	}
	ed.want(200, "/app", "Ready for a round?")
}

func TestDrillStoriesCertificates(t *testing.T) {
	w := start(t)
	ed := w.as("editor")
	for i := range drillSize + 1 {
		_, body := ed.get("/app/practice")
		_, x, ok := strings.Cut(body, `name="q" value="`)
		if !ok {
			if i != drillSize {
				t.Errorf("the drill ended after %d", i)
			}
			break
		}
		q, _, _ := strings.Cut(x, `"`)
		for range 2 { // the second click counts for nothing
			ed.post("/app/practice/pick", "q", q, "pick", "0")
		}
	}
	if n := w.db.Int("SELECT COUNT(*) FROM picks WHERE user_id=? AND day=date('now')", w.uid("editor")); n > drillSize+1 || n < 1 {
		t.Errorf("%d picks today", n)
	}
	ed.post("/app/practice/start")
	if w.str("SELECT mode FROM interviews WHERE id=?", w.newest("editor")) != "drill" {
		t.Error("no practice round")
	}
	ed.post("/app/stories", "title", "New <b>story</b>", "situation", "At school", "fits", "teamwork")
	if s := ed.want(200, "/app/stories", "New &lt;b&gt;story"); strings.Contains(s, "New <b>story") {
		t.Error("HTML was not escaped")
	}
	ed.post("/app/certificates")
	if w.db.Int("SELECT COUNT(*) FROM certificates WHERE user_id=?", w.uid("editor")) != 0 {
		t.Error("a certificate for less than 30 minutes")
	}
	_, _ = w.db.Run("UPDATE asked SET used=2400,secs=600 WHERE interview_id=1")
	ed.post("/app/certificates")
	if w.db.Int("SELECT minutes FROM certificates WHERE user_id=?", w.uid("editor")) < 40 {
		t.Error("no certificate")
	}
}
