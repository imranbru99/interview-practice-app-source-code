package app

import (
	"archive/zip"
	"bytes"
	"os"
	"slices"
	"strings"
	"testing"
)

const goodStory = "In June at the hotel, a couple arrived at eleven at night and their room was already taken. I had to find them a bed. I called two hotels and found a double room. I paid for the taxi from our cash box. In the end they came back for breakfast, and we had no double booking for 3 months."

func mark(t *testing.T, v Verdict, key string) Mark {
	t.Helper()
	i := slices.IndexFunc(v.Marks, func(m Mark) bool { return m.Key == key })
	if i < 0 {
		t.Fatalf("no mark %q in %+v", key, v.Marks)
	}
	return v.Marks[i]
}

func TestJudgeStory(t *testing.T) {
	q := Ask{Text: "Tell me about an unhappy customer.", Kind: "behavioural", Lang: "en", Seconds: 60, Points: []Point{{"the solution", []string{"found", "solved"}}}}
	good := judge(q, Said{Text: goodStory})
	if m := mark(t, good, "structure"); m.Score != 4 {
		t.Errorf("structure of a full story: %+v", m)
	}
	weak := judge(q, Said{Text: "Um, basically we are friendly to customers, you know, and it is kind of fine."})
	if weak.Score >= good.Score || weak.Score > 40 || good.Score < 75 {
		t.Errorf("weak %d, good %d", weak.Score, good.Score)
	}
	if len(weak.Fillers) < 3 || mark(t, weak, "clear").Score > 1 {
		t.Errorf("fillers were not counted: %v", weak.Fillers)
	}
	if empty := judge(q, Said{}); empty.Score != 0 || empty.Answered {
		t.Errorf("empty answer: %+v", empty)
	}
	for _, m := range append(good.Marks, weak.Marks...) {
		if m.Reason == "" || m.Score < 0 || m.Score > 4 || m.By != "rules" {
			t.Errorf("incomplete mark %+v", m)
		}
		if m.Quote != "" && !strings.Contains(goodStory+weak.sourceForTest(), m.Quote) {
			t.Errorf("the quote is not part of the answer: %q", m.Quote)
		}
	}
}

func (v Verdict) sourceForTest() string {
	return "Um, basically we are friendly to customers, you know, and it is kind of fine."
}

// The stronger version may only reorder and shorten. Every word must come from the answer.
func TestStrongerVersionInventsNothing(t *testing.T) {
	for k, set := range demoAnswers {
		for _, text := range set {
			kind := map[byte]string{'b': "behavioural", 'h': "hr", 't': "technical"}[k[0]]
			v := judge(Ask{Text: "Question", Kind: kind, Lang: "en", Seconds: 120}, Said{Text: text})
			have := map[string]bool{}
			for _, w := range wordsOf(text) {
				have[w] = true
			}
			for _, l := range v.Better {
				for _, w := range wordsOf(l.Text) {
					if !have[w] {
						t.Errorf("%s: %q was added in %q", k, w, l.Text)
					}
				}
				if strings.Contains(l.Text, ",.") || strings.Contains(l.Text, ",,") {
					t.Errorf("%s: punctuation in %q", k, l.Text)
				}
				if l.Text == "" && l.Gap == "" {
					t.Errorf("%s: empty line %+v", k, l)
				}
			}
		}
	}
}

// Structure and the stronger version must agree about what is missing.
func TestPartsAgree(t *testing.T) {
	v := judge(Ask{Text: "Q", Kind: "behavioural", Lang: "en", Seconds: 60}, Said{Text: "Once I sent an invoice to the wrong customer. I noticed it and called them. Then I corrected it. Now I am more careful."})
	m := mark(t, v, "structure")
	for _, l := range v.Better {
		missing := strings.Contains(m.Reason[max(0, strings.Index(m.Reason, "Missing")):], strings.ToLower(l.Part))
		if missing != (l.Gap == partGaps[slices.Index(partNames[:], l.Part)]) {
			t.Errorf("%s against %+v", m.Reason, l)
		}
	}
	if r := v.Better[3].Text; !strings.Contains(r, "more careful") {
		t.Errorf("result line is %q", r)
	}
}

func TestPaceNeedsSpeech(t *testing.T) {
	q := Ask{Text: "Q", Kind: "hr", Lang: "en", Seconds: 90}
	text := strings.Repeat("I work with customers because I like it. ", 10) // 80 words
	if v := judge(q, Said{Text: text, Secs: 40}); v.Pace != 0 {
		t.Error("a typed answer has no speaking pace")
	}
	if v := judge(q, Said{Text: text, Secs: 40, Spoken: true}); v.Pace != 120 {
		t.Errorf("pace %d, want 120", v.Pace)
	}
}

func TestFollowUp(t *testing.T) {
	q := Ask{Text: "Tell me about a team.", Kind: "behavioural", Lang: "en", Seconds: 120}
	a := Said{Text: "We were six people at the call centre and we helped each other. We had a board and we did everything together."}
	if f := followUp(q, a, judge(q, a), nil); f.Text == "" || f.Why == "" {
		t.Errorf("a team answer without an own part needs a question: %+v", f)
	}
	full := Said{Text: goodStory}
	if f := followUp(q, full, judge(q, full), nil); f.Text != "" {
		t.Errorf("a full story needs no further question: %+v", f)
	}
}

func TestModelRemarksAreChecked(t *testing.T) {
	q := Ask{Text: "Tell me about a customer.", Kind: "behavioural", Lang: "en", Seconds: 60, CV: "Hotel Seaview"}
	v := judge(q, Said{Text: goodStory})
	n := func(f float64) *float64 { return &f }
	var out modelVerdict
	if err := readJSON("Here you are:\n{\"scores\":[{\"key\":\"structure\",\"score\":3,\"reason\":\"Clear order.\",\"quote\":\"i had to find them a bed\"},{\"key\":\"detail\",\"score\":4,\"reason\":\"Good.\",\"quote\":\"I saved 5000 dollars\"}],\"better\":\"I worked at Hotel Seaview and saved 5000 dollars.\",\"next\":\"Say it again.\"}", &out); err != nil {
		t.Fatal(err)
	}
	w, used := mergeModel(q, goodStory, v, out)
	if used != 1 {
		t.Fatalf("%d remarks used, want 1", used)
	}
	if m := mark(t, w, "structure"); m.By != "model" || m.Score != 3 || m.Quote != "I had to find them a bed." {
		t.Errorf("structure %+v", m)
	}
	if m := mark(t, w, "detail"); m.By != "rules" {
		t.Error("a remark with an invented quote was used")
	}
	if w.BetterBy == "model" || len(w.Notes) == len(v.Notes) {
		t.Error("a version with an invented number was used")
	}
	out.Scores[0].Reason, out.Scores[0].Score = "Your accent is hard to follow.", n(1)
	if _, used = mergeModel(q, goodStory, v, out); used != 0 {
		t.Error("a remark about the accent was used")
	}
	if mark(t, v, "structure").By != "rules" {
		t.Error("the first verdict was changed")
	}
	if bad := strange("I worked at Hotel Seaview for [number] years. I called two hotels.", goodStory+" "+q.CV); bad != "" {
		t.Errorf("%q is known", bad)
	}
	if strange("I called Mister Jones.", goodStory) == "" {
		t.Error("an invented name was not found")
	}
}

func TestCardNext(t *testing.T) {
	c := Card{}
	for i, s := range []struct{ score, atLeast int }{{38, 1}, {74, 2}, {86, 4}, {90, 8}} {
		n := c.Next(s.score)
		if n.Days < s.atLeast || i > 1 && n.Days <= c.Days {
			t.Errorf("step %d: %+v after %+v", i, n, c)
		}
		c = n
	}
	if n := c.Next(30); n.Days != 1 || n.Reps != 0 || n.Ease >= c.Ease {
		t.Errorf("a weak answer must bring the card back tomorrow: %+v", n)
	}
	for range 40 {
		c = c.Next(100)
	}
	if c.Days > 400 {
		t.Errorf("the pause has no limit: %d", c.Days)
	}
	for range 40 {
		c = c.Next(0)
	}
	if c.Days != 1 || c.Ease < 120 {
		t.Errorf("after many weak answers: %+v", c)
	}
}

func TestBank(t *testing.T) {
	b, err := os.ReadFile("bank.txt")
	if err != nil {
		t.Fatal(err)
	}
	qs, err := parseBank(string(b))
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, q := range qs {
		if seen[q.Key] {
			t.Errorf("%s exists twice", q.Key)
		}
		seen[q.Key] = true
	}
	if len(qs) < 100 {
		t.Errorf("only %d questions", len(qs))
	}
}

func TestReadFiles(t *testing.T) {
	if s, err := readFile("a.txt", []byte("Line one\r\nLine two is here")); err != nil || s != "Line one\nLine two is here" {
		t.Errorf("%q %v", s, err)
	}
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	f, _ := z.Create("word/document.xml")
	_, _ = f.Write([]byte(`<w:document xmlns:w="x"><w:body><w:p><w:r><w:t>Caf</w:t></w:r><w:r><w:t>é &amp; bar</w:t></w:r></w:p><w:p><w:r><w:t>Second line of the CV</w:t></w:r></w:p></w:body></w:document>`))
	_ = z.Close()
	if s, err := readFile("cv.docx", b.Bytes()); err != nil || s != "Café & bar\nSecond line of the CV" {
		t.Errorf("%q %v", s, err)
	}
	for _, name := range []string{"chrome.pdf", "plain.pdf"} {
		p, err := os.ReadFile("testdata/" + name)
		if err != nil {
			t.Fatal(err)
		}
		s, err := readFile("cv.pdf", p)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		for _, want := range []string{"Front desk assistant", "80 rooms", "customer service"} {
			if !strings.Contains(s, want) {
				t.Errorf("%s has no %q: %q", name, want, s)
			}
		}
	}
	for _, name := range []string{"x.pdf", "x.docx", "x.exe"} {
		if _, err := readFile(name, []byte("%PDF-1.4 nothing here")); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
}

func FuzzPDF(f *testing.F) {
	for _, n := range []string{"chrome.pdf", "plain.pdf"} {
		b, _ := os.ReadFile("testdata/" + n)
		f.Add(b)
	}
	f.Fuzz(func(_ *testing.T, b []byte) { _, _ = readPDF(b) }) // broken files must not crash the server
}

func TestPlan(t *testing.T) {
	b, _ := os.ReadFile("bank.txt")
	qs, err := parseBank(string(b))
	if err != nil {
		t.Fatal(err)
	}
	bank := []Row{}
	for i, q := range qs {
		bank = append(bank, Row{"id": int64(i + 1), "key": q.Key, "kind": q.Kind, "lang": q.Lang, "level": q.Level, "text": q.Text, "secs": int64(q.Secs), "competency": q.Competency, "tags": q.Tags})
	}
	for _, k := range kinds {
		for _, l := range languages {
			for _, m := range []int{6, 12, 45} {
				its, _ := makePlan(Spec{Role: "Data analyst", Level: "junior", Lang: l.Code, Kind: k.Key, Style: styles[0].Key, Minutes: m, Job: "We need SQL and Python.", CV: "I know SQL."}, bank, nil)
				if len(its) == 0 {
					t.Errorf("%s %s %d: empty plan", k.Key, l.Code, m)
				}
				seen, secs := map[string]bool{}, 0
				for _, it := range its {
					if seen[it.Text] || it.Why == "" || it.Kind == "choice" || it.Kind == "code" {
						t.Errorf("%s %s %d: bad item %+v", k.Key, l.Code, m, it)
					}
					seen[it.Text], secs = true, secs+it.Secs
				}
				if secs > m*60+90 {
					t.Errorf("%s %s: %d seconds for %d minutes", k.Key, l.Code, secs, m)
				}
			}
		}
	}
}
