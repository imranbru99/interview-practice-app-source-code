package app

import (
	"database/sql"
	_ "embed"
	"fmt"
	"hash/fnv"
	"strings"

	"github.com/imranbru99/interview-practice-app-source-code/internal/platform"
)

//go:embed bank.txt
var bankText string

// Question is an entry of the question bank.
type Question struct {
	Key, Kind, Competency, Level, Lang, Tags, Text, Follow, Tip, Code, Why string
	Secs                                                                   int
	Points                                                                 []Point
	Options                                                                []string
	Correct                                                                int
}

// parsePoint reads "label = cue|cue".
func parsePoint(s string) (Point, bool) {
	l, c, ok := strings.Cut(s, "=")
	p := Point{Label: strings.TrimSpace(l)}
	for _, x := range strings.Split(c, "|") {
		if x = strings.TrimSpace(x); x != "" {
			p.Cues = append(p.Cues, x)
		}
	}
	return p, ok && p.Label != "" && len(p.Cues) > 0
}

// parseBank reads the question file that is built into the program.
func parseBank(text string) ([]Question, error) {
	out := []Question{}
	for n, line := range strings.Split(text, "\n") {
		if line == "" || line[0] == '#' {
			continue
		}
		if line[0] == '@' {
			f := strings.Fields(line[1:])
			if len(f) != 7 {
				return nil, fmt.Errorf("bank line %d: seven fields expected", n+1)
			}
			out = append(out, Question{Key: f[0], Kind: f[1], Competency: f[2], Level: f[3], Lang: f[4], Secs: int(num(f[5])), Tags: f[6]})
			continue
		}
		k, v, _ := strings.Cut(line, " ")
		if len(out) == 0 {
			return nil, fmt.Errorf("bank line %d: text before the first question", n+1)
		}
		q := &out[len(out)-1]
		switch k {
		case "q":
			q.Text = v
		case "p":
			p, ok := parsePoint(v)
			if !ok {
				return nil, fmt.Errorf("bank line %d: key point without words", n+1)
			}
			q.Points = append(q.Points, p)
		case "f":
			q.Follow = v
		case "t":
			q.Tip = v
		case "c":
			q.Code += v + "\n"
		case "o", "o*":
			if k == "o*" {
				q.Correct = len(q.Options)
			}
			q.Options = append(q.Options, v)
		case "e":
			q.Why = v
		default:
			return nil, fmt.Errorf("bank line %d: unknown mark %q", n+1, k)
		}
	}
	for i := range out { // the right answer moves to a place that depends on the key only
		if q := &out[i]; len(q.Options) > 1 {
			h := fnv.New32a()
			_, _ = h.Write([]byte(q.Key))
			to := int(h.Sum32()>>7) % len(q.Options)
			q.Options[q.Correct], q.Options[to] = q.Options[to], q.Options[q.Correct]
			q.Correct = to
		}
	}
	return out, nil
}

// loadBank brings the built-in questions of the database up to date with the program.
func (s *service) loadBank() error {
	qs, err := parseBank(bankText)
	if err != nil {
		return err
	}
	return s.tx(func(t *sql.Tx) error {
		for _, q := range qs {
			if _, err := t.Exec(`INSERT INTO bank(key,kind,competency,level,lang,secs,tags,text,points,follow,tip,code,options,correct,why,created_at) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)
				ON CONFLICT(key) WHERE key<>'' DO UPDATE SET kind=excluded.kind,competency=excluded.competency,level=excluded.level,lang=excluded.lang,secs=excluded.secs,tags=excluded.tags,text=excluded.text,points=excluded.points,follow=excluded.follow,tip=excluded.tip,code=excluded.code,options=excluded.options,correct=excluded.correct,why=excluded.why`,
				q.Key, q.Kind, q.Competency, q.Level, q.Lang, q.Secs, q.Tags, q.Text, toJSON(q.Points), q.Follow, q.Tip, q.Code, toJSON(q.Options), q.Correct, q.Why, platform.Now()); err != nil {
				return err
			}
		}
		return nil
	})
}
