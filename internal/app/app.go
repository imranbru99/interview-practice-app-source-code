package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/imranbru99/interview-practice-app-source-code/internal/platform"
)

type (
	// Row is a database record.
	Row = platform.Row
	ctx = platform.Ctx
)

const schema = `
CREATE TABLE IF NOT EXISTS centre(workspace_id INTEGER PRIMARY KEY, audio_days INTEGER NOT NULL DEFAULT 30, use_model INTEGER NOT NULL DEFAULT 1, price_in INTEGER NOT NULL DEFAULT 0, price_out INTEGER NOT NULL DEFAULT 0, free_model INTEGER NOT NULL DEFAULT 0, budget INTEGER NOT NULL DEFAULT 2000, hear_base TEXT NOT NULL DEFAULT '', hear_model TEXT NOT NULL DEFAULT '', hear_key TEXT NOT NULL DEFAULT '', hear_price INTEGER NOT NULL DEFAULT 0);
CREATE TABLE IF NOT EXISTS packs(id INTEGER PRIMARY KEY AUTOINCREMENT, workspace_id INTEGER NOT NULL, name TEXT NOT NULL, about TEXT NOT NULL DEFAULT '', created_by INTEGER NOT NULL DEFAULT 0, created_at INTEGER NOT NULL);
CREATE INDEX IF NOT EXISTS ix_packs ON packs(workspace_id,id);
CREATE TABLE IF NOT EXISTS bank(id INTEGER PRIMARY KEY AUTOINCREMENT, workspace_id INTEGER NOT NULL DEFAULT 0, pack_id INTEGER NOT NULL DEFAULT 0, key TEXT NOT NULL DEFAULT '', kind TEXT NOT NULL, competency TEXT NOT NULL DEFAULT '', level TEXT NOT NULL DEFAULT 'any', lang TEXT NOT NULL DEFAULT 'en', secs INTEGER NOT NULL DEFAULT 120, tags TEXT NOT NULL DEFAULT '', text TEXT NOT NULL, points TEXT NOT NULL DEFAULT '[]', follow TEXT NOT NULL DEFAULT '', tip TEXT NOT NULL DEFAULT '', code TEXT NOT NULL DEFAULT '', options TEXT NOT NULL DEFAULT '[]', correct INTEGER NOT NULL DEFAULT 0, why TEXT NOT NULL DEFAULT '', off INTEGER NOT NULL DEFAULT 0, by_model INTEGER NOT NULL DEFAULT 0, created_at INTEGER NOT NULL DEFAULT 0);
CREATE UNIQUE INDEX IF NOT EXISTS ix_bank_key ON bank(key) WHERE key<>'';
CREATE INDEX IF NOT EXISTS ix_bank ON bank(workspace_id,pack_id);
CREATE TABLE IF NOT EXISTS interviews(id INTEGER PRIMARY KEY AUTOINCREMENT, workspace_id INTEGER NOT NULL, user_id INTEGER NOT NULL, mode TEXT NOT NULL DEFAULT 'solo', status TEXT NOT NULL DEFAULT 'plan', role TEXT NOT NULL, level TEXT NOT NULL DEFAULT 'any', lang TEXT NOT NULL DEFAULT 'en', kind TEXT NOT NULL, style TEXT NOT NULL DEFAULT 'balanced', minutes INTEGER NOT NULL, job TEXT NOT NULL DEFAULT '', cv TEXT NOT NULL DEFAULT '', follow INTEGER NOT NULL DEFAULT 1, note TEXT NOT NULL DEFAULT '', assignment_id INTEGER NOT NULL DEFAULT 0, coach_id INTEGER NOT NULL DEFAULT 0, coaches INTEGER NOT NULL DEFAULT 0, clock INTEGER NOT NULL DEFAULT 0, seen INTEGER NOT NULL DEFAULT 0, score INTEGER NOT NULL DEFAULT -1, share_token TEXT NOT NULL DEFAULT '', share_text INTEGER NOT NULL DEFAULT 0, started_at INTEGER NOT NULL DEFAULT 0, finished_at INTEGER NOT NULL DEFAULT 0, ready_at INTEGER NOT NULL DEFAULT 0, created_at INTEGER NOT NULL);
CREATE INDEX IF NOT EXISTS ix_interviews ON interviews(workspace_id,user_id,id);
CREATE UNIQUE INDEX IF NOT EXISTS ix_interviews_share ON interviews(share_token) WHERE share_token<>'';
CREATE TABLE IF NOT EXISTS asked(id INTEGER PRIMARY KEY AUTOINCREMENT, workspace_id INTEGER NOT NULL, interview_id INTEGER NOT NULL REFERENCES interviews(id) ON DELETE CASCADE, pos INTEGER NOT NULL, bank_id INTEGER NOT NULL DEFAULT 0, parent_id INTEGER NOT NULL DEFAULT 0, text TEXT NOT NULL, kind TEXT NOT NULL, competency TEXT NOT NULL DEFAULT '', points TEXT NOT NULL DEFAULT '[]', follow TEXT NOT NULL DEFAULT '', tip TEXT NOT NULL DEFAULT '', why TEXT NOT NULL DEFAULT '', by TEXT NOT NULL DEFAULT 'rules', secs INTEGER NOT NULL DEFAULT 120, status TEXT NOT NULL DEFAULT 'open', draft TEXT NOT NULL DEFAULT '', answer TEXT NOT NULL DEFAULT '', source TEXT NOT NULL DEFAULT '', spoken INTEGER NOT NULL DEFAULT 0, used INTEGER NOT NULL DEFAULT 0, repeats INTEGER NOT NULL DEFAULT 0, state TEXT NOT NULL DEFAULT '', verdict TEXT NOT NULL DEFAULT '', score INTEGER NOT NULL DEFAULT -1, model_note TEXT NOT NULL DEFAULT '', carded INTEGER NOT NULL DEFAULT 0, coach_score TEXT NOT NULL DEFAULT '', coach_note TEXT NOT NULL DEFAULT '', edited INTEGER NOT NULL DEFAULT 0, asked_at INTEGER NOT NULL DEFAULT 0, answered_at INTEGER NOT NULL DEFAULT 0);
CREATE INDEX IF NOT EXISTS ix_asked ON asked(interview_id,pos);
CREATE UNIQUE INDEX IF NOT EXISTS ix_asked_now ON asked(interview_id) WHERE status='now';
CREATE TABLE IF NOT EXISTS takes(id INTEGER PRIMARY KEY AUTOINCREMENT, workspace_id INTEGER NOT NULL, user_id INTEGER NOT NULL, interview_id INTEGER NOT NULL, asked_id INTEGER NOT NULL REFERENCES asked(id) ON DELETE CASCADE, file TEXT NOT NULL, mime TEXT NOT NULL, parts INTEGER NOT NULL DEFAULT 0, bytes INTEGER NOT NULL DEFAULT 0, secs INTEGER NOT NULL DEFAULT 0, keep INTEGER NOT NULL, delete_at INTEGER NOT NULL, gone INTEGER NOT NULL DEFAULT 0, created_at INTEGER NOT NULL);
CREATE INDEX IF NOT EXISTS ix_takes ON takes(asked_id);
CREATE TABLE IF NOT EXISTS consents(workspace_id INTEGER NOT NULL, user_id INTEGER NOT NULL, keep INTEGER NOT NULL, version INTEGER NOT NULL, created_at INTEGER NOT NULL, PRIMARY KEY(workspace_id,user_id));
CREATE TABLE IF NOT EXISTS jobs(id INTEGER PRIMARY KEY AUTOINCREMENT, workspace_id INTEGER NOT NULL, interview_id INTEGER NOT NULL, asked_id INTEGER NOT NULL, kind TEXT NOT NULL, status TEXT NOT NULL DEFAULT 'queued', tries INTEGER NOT NULL DEFAULT 0, run_at INTEGER NOT NULL DEFAULT 0, note TEXT NOT NULL DEFAULT '', created_at INTEGER NOT NULL, done_at INTEGER NOT NULL DEFAULT 0);
CREATE INDEX IF NOT EXISTS ix_jobs ON jobs(status,run_at);
CREATE INDEX IF NOT EXISTS ix_jobs_ws ON jobs(workspace_id,id);
CREATE TABLE IF NOT EXISTS spend_month(workspace_id INTEGER NOT NULL, month TEXT NOT NULL, micros INTEGER NOT NULL DEFAULT 0, PRIMARY KEY(workspace_id,month));
CREATE TABLE IF NOT EXISTS spend(id INTEGER PRIMARY KEY AUTOINCREMENT, workspace_id INTEGER NOT NULL, purpose TEXT NOT NULL, model TEXT NOT NULL, tokens_in INTEGER NOT NULL DEFAULT 0, tokens_out INTEGER NOT NULL DEFAULT 0, seconds INTEGER NOT NULL DEFAULT 0, micros INTEGER NOT NULL DEFAULT 0, ok INTEGER NOT NULL DEFAULT 1, created_at INTEGER NOT NULL);
CREATE INDEX IF NOT EXISTS ix_spend ON spend(workspace_id,id);
CREATE TABLE IF NOT EXISTS cards(id INTEGER PRIMARY KEY AUTOINCREMENT, workspace_id INTEGER NOT NULL, user_id INTEGER NOT NULL, bank_id INTEGER NOT NULL DEFAULT 0, text TEXT NOT NULL, kind TEXT NOT NULL, competency TEXT NOT NULL DEFAULT '', lang TEXT NOT NULL, points TEXT NOT NULL DEFAULT '[]', follow TEXT NOT NULL DEFAULT '', tip TEXT NOT NULL DEFAULT '', secs INTEGER NOT NULL DEFAULT 120, reps INTEGER NOT NULL DEFAULT 0, lapses INTEGER NOT NULL DEFAULT 0, days INTEGER NOT NULL DEFAULT 0, ease INTEGER NOT NULL DEFAULT 230, due TEXT NOT NULL, first_score INTEGER NOT NULL DEFAULT 0, last_score INTEGER NOT NULL DEFAULT 0, created_at INTEGER NOT NULL, UNIQUE(workspace_id,user_id,text));
CREATE TABLE IF NOT EXISTS stories(id INTEGER PRIMARY KEY AUTOINCREMENT, workspace_id INTEGER NOT NULL, user_id INTEGER NOT NULL, title TEXT NOT NULL, situation TEXT NOT NULL DEFAULT '', task TEXT NOT NULL DEFAULT '', action TEXT NOT NULL DEFAULT '', result TEXT NOT NULL DEFAULT '', fits TEXT NOT NULL DEFAULT '', created_at INTEGER NOT NULL, updated_at INTEGER NOT NULL);
CREATE INDEX IF NOT EXISTS ix_stories ON stories(workspace_id,user_id);
CREATE TABLE IF NOT EXISTS story_links(story_id INTEGER NOT NULL REFERENCES stories(id) ON DELETE CASCADE, bank_id INTEGER NOT NULL, PRIMARY KEY(story_id,bank_id));
CREATE TABLE IF NOT EXISTS drills(workspace_id INTEGER NOT NULL, user_id INTEGER NOT NULL, day TEXT NOT NULL, ids TEXT NOT NULL, PRIMARY KEY(workspace_id,user_id,day));
CREATE TABLE IF NOT EXISTS picks(workspace_id INTEGER NOT NULL, user_id INTEGER NOT NULL, day TEXT NOT NULL, bank_id INTEGER NOT NULL, pick INTEGER NOT NULL, ok INTEGER NOT NULL, created_at INTEGER NOT NULL, PRIMARY KEY(workspace_id,user_id,day,bank_id));
CREATE TABLE IF NOT EXISTS classes(id INTEGER PRIMARY KEY AUTOINCREMENT, workspace_id INTEGER NOT NULL, name TEXT NOT NULL, about TEXT NOT NULL DEFAULT '', closed INTEGER NOT NULL DEFAULT 0, created_by INTEGER NOT NULL DEFAULT 0, created_at INTEGER NOT NULL);
CREATE TABLE IF NOT EXISTS class_people(class_id INTEGER NOT NULL REFERENCES classes(id) ON DELETE CASCADE, user_id INTEGER NOT NULL, created_at INTEGER NOT NULL, PRIMARY KEY(class_id,user_id));
CREATE TABLE IF NOT EXISTS assignments(id INTEGER PRIMARY KEY AUTOINCREMENT, workspace_id INTEGER NOT NULL, class_id INTEGER NOT NULL REFERENCES classes(id) ON DELETE CASCADE, title TEXT NOT NULL, note TEXT NOT NULL DEFAULT '', role TEXT NOT NULL, level TEXT NOT NULL, lang TEXT NOT NULL, kind TEXT NOT NULL, style TEXT NOT NULL, minutes INTEGER NOT NULL, job TEXT NOT NULL DEFAULT '', pack_id INTEGER NOT NULL DEFAULT 0, due TEXT NOT NULL, created_by INTEGER NOT NULL, created_at INTEGER NOT NULL);
CREATE INDEX IF NOT EXISTS ix_assignments ON assignments(workspace_id,class_id);
CREATE TABLE IF NOT EXISTS reminded(assignment_id INTEGER NOT NULL, user_id INTEGER NOT NULL, PRIMARY KEY(assignment_id,user_id));
CREATE TABLE IF NOT EXISTS comments(id INTEGER PRIMARY KEY AUTOINCREMENT, workspace_id INTEGER NOT NULL, interview_id INTEGER NOT NULL REFERENCES interviews(id) ON DELETE CASCADE, asked_id INTEGER NOT NULL, take_id INTEGER NOT NULL DEFAULT 0, at INTEGER NOT NULL DEFAULT -1, quote TEXT NOT NULL DEFAULT '', body TEXT NOT NULL, user_id INTEGER NOT NULL, created_at INTEGER NOT NULL);
CREATE INDEX IF NOT EXISTS ix_comments ON comments(interview_id,id);
CREATE TABLE IF NOT EXISTS certificates(id INTEGER PRIMARY KEY AUTOINCREMENT, workspace_id INTEGER NOT NULL, user_id INTEGER NOT NULL, code TEXT NOT NULL UNIQUE, name TEXT NOT NULL, centre TEXT NOT NULL, minutes INTEGER NOT NULL, interviews INTEGER NOT NULL, first_day TEXT NOT NULL, last_day TEXT NOT NULL, issued_by INTEGER NOT NULL, revoked_at INTEGER NOT NULL DEFAULT 0, created_at INTEGER NOT NULL);
CREATE INDEX IF NOT EXISTS ix_certificates ON certificates(workspace_id,user_id);
CREATE TABLE IF NOT EXISTS last_input(workspace_id INTEGER NOT NULL, user_id INTEGER NOT NULL, cv TEXT NOT NULL DEFAULT '', PRIMARY KEY(workspace_id,user_id));
`

type service struct {
	a     *platform.App
	audio string // folder of the recordings
	wake  chan struct{}
}

// Setup registers modules, pages and background work.
func Setup(bg context.Context, a *platform.App) error {
	s, err := prepare(a)
	if err != nil {
		return err
	}
	for range 2 {
		go s.work(bg)
	}
	a.Every(bg, time.Minute, func(context.Context) { s.sweepAudio(time.Now()); s.remind(time.Now()) })
	return nil
}

// prepare creates the tables and the routes. Nothing runs in the background yet.
func prepare(a *platform.App) (*service, error) {
	s := &service{a: a, audio: filepath.Join(a.Cfg.DataDir, "audio"), wake: make(chan struct{}, 1)}
	if _, err := a.DB.Exec(schema); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(s.audio, 0o700); err != nil {
		return nil, err
	}
	if err := s.loadBank(); err != nil {
		return nil, err
	}
	// work that was running when the server stopped starts again
	if err := s.recoverJobs(); err != nil {
		return nil, err
	}
	s.interviewRoutes()
	s.roomRoutes()
	s.reportRoutes()
	s.practiceRoutes()
	s.coachRoutes()
	s.packRoutes()
	s.mockRoutes()
	s.proofRoutes()
	s.centreRoutes()
	s.apiRoutes()
	a.Dashboard = s.dashboard
	return s, nil
}

func (s *service) tx(fn func(*sql.Tx) error) error {
	t, err := s.a.DB.Begin()
	if err != nil {
		return err
	}
	if err := fn(t); err != nil {
		_ = t.Rollback()
		return err
	}
	return t.Commit()
}

// txInt reads one number inside a transaction.
func txInt(t *sql.Tx, q string, args ...any) int64 {
	var n sql.NullInt64
	_ = t.QueryRow(q, args...).Scan(&n)
	return n.Int64
}

func changed(t *sql.Tx, q string, args ...any) (int64, error) {
	r, err := t.Exec(q, args...)
	if err != nil {
		return 0, err
	}
	return r.RowsAffected()
}

func oops(s string) error { return platform.UserError(s) }

func toJSON(v any) string { b, _ := json.Marshal(v); return string(b) }

func pointsOf(s string) []Point {
	p := []Point{}
	_ = json.Unmarshal([]byte(s), &p)
	return p
}

// centre returns the settings of a workspace, with defaults when nothing was saved.
func (s *service) centre(ws int64) Row {
	r, _ := s.a.DB.One("SELECT * FROM centre WHERE workspace_id=?", ws)
	if r == nil {
		r = Row{"workspace_id": ws, "audio_days": int64(30), "use_model": int64(1), "budget": int64(2000)}
	}
	return r
}

func zone(u Row) *time.Location {
	if z, err := time.LoadLocation(u.S("timezone")); err == nil && u.S("timezone") != "" {
		return z
	}
	return time.UTC
}

func today(u Row) string { return time.Now().In(zone(u)).Format("2006-01-02") }

func plural(n int64, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return platform.Big(n) + " " + many
}

func cut(n int, s string) string { return strings.TrimSpace(platform.Trunc(n, s)) }

func num(v string) int64 { return Row{"v": strings.TrimSpace(v)}.I("v") }
