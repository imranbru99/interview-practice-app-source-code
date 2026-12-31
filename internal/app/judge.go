package app

import (
	"fmt"
	"math"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Point is something a good answer mentions, with the words that show it.
type Point struct {
	Label string   `json:"label"`
	Cues  []string `json:"cues"`
}

// Ask is the question as the evaluator sees it.
type Ask struct {
	Text, Kind, Lang string
	Points           []Point
	Seconds          int
	CV               string
	Earlier          []string // the other answers of the same interview
}

// Said is what the person answered.
type Said struct {
	Text   string
	Secs   int // length of the recording, 0 for a typed answer
	Spoken bool
}

// Mark is one line of the feedback. Score runs from 0 to 4.
type Mark struct {
	Key    string `json:"key"`
	Label  string `json:"label"`
	Score  int    `json:"score"`
	Weight int    `json:"weight"`
	Reason string `json:"reason"`
	Quote  string `json:"quote,omitempty"`
	By     string `json:"by"` // rules or model
	Rules  int    `json:"rules"`
}

// Verdict is the feedback on one answer.
type Verdict struct {
	Score    int      `json:"score"`
	Answered bool     `json:"answered"`
	Marks    []Mark   `json:"marks"`
	Better   []Line   `json:"better"`
	BetterBy string   `json:"better_by"`
	Next     string   `json:"next"`
	NextBy   string   `json:"next_by"`
	Weak     string   `json:"weak"`
	Words    int      `json:"words"`
	Pace     int      `json:"pace,omitempty"`
	Fillers  []string `json:"fillers,omitempty"`
	Notes    []string `json:"notes,omitempty"`
	By       string   `json:"by"`
}

// Line is one part of the stronger version.
type Line struct {
	Part string `json:"part"`
	Text string `json:"text"`
	Gap  string `json:"gap,omitempty"` // what only the person can fill in
	From string `json:"from"`          // answer, cv or model
}

var markNames = map[string]string{"answer": "Answers the question", "structure": "Structure", "detail": "Concrete detail", "own": "Your own part", "length": "Length", "clear": "Clear wording", "vocabulary": "Range of words", "linking": "Linked ideas", "pace": "Speaking pace"}

// weights says how much each line counts for a kind of question. They add up to 100.
var weights = map[string][][2]any{
	"behavioural": {{"answer", 25}, {"structure", 25}, {"detail", 20}, {"own", 10}, {"length", 10}, {"clear", 10}},
	"technical":   {{"answer", 45}, {"structure", 15}, {"detail", 15}, {"length", 10}, {"clear", 15}},
	"hr":          {{"answer", 35}, {"structure", 15}, {"detail", 20}, {"length", 15}, {"clear", 15}},
	"visa":        {{"answer", 45}, {"detail", 25}, {"length", 15}, {"clear", 15}},
	"follow":      {{"answer", 50}, {"detail", 25}, {"clear", 25}},
	"language":    {{"answer", 25}, {"vocabulary", 20}, {"linking", 20}, {"length", 20}, {"clear", 15}},
}

var partNames = [4]string{"Situation", "Task", "Action", "Result"}

// judge scores an answer with fixed rules. The same answer always gets the same result.
func judge(q Ask, a Said) Verdict {
	l, f := lex(q.Lang), flat(a.Text)
	ss, words := sentences(a.Text), strings.Fields(f)
	v := Verdict{Words: len(words), Marks: []Mark{}, Better: []Line{}, By: "rules", BetterBy: "rules", NextBy: "rules"}
	ws := weights[q.Kind]
	if ws == nil {
		ws = weights["hr"]
	}
	if len(words) == 0 {
		v.Marks = append(v.Marks, Mark{Key: "answer", Label: markNames["answer"], Weight: 100, Reason: "There is no answer to read.", By: "rules"})
		v.Weak, v.Next = "answer", exercises["answer"]
		return v
	}
	// answered or not
	covered, missing, first := []string{}, []string{}, ""
	for _, p := range q.Points {
		if hits(f, p.Cues) > 0 {
			covered = append(covered, p.Label)
			if first == "" {
				first = pick(ss, func(s string) int { return hits(flat(s), p.Cues) })
			}
		} else {
			missing = append(missing, p.Label)
		}
	}
	shared, qw, aw := 0, content(q.Text, q.Lang), content(a.Text, q.Lang)
	for w := range qw {
		if aw[w] {
			shared++
		}
	}
	lost := hits(f, l.lost) > 0 && len(words) < 40
	v.Answered = !lost && len(words) >= 8 && (len(covered) > 0 || shared > 0 && len(words) >= 20 || len(q.Points) == 0 && len(words) >= 20 || q.Kind == "behavioural" && l.partsIn(ss) >= 2)
	if q.Kind == "follow" { // a follow-up may be answered in one sentence
		v.Answered = !lost && len(words) >= 6
	}
	for _, w := range ws {
		k, weight := w[0].(string), w[1].(int)
		m := Mark{Key: k, Label: markNames[k], Weight: weight, By: "rules"}
		switch k {
		case "answer":
			m.Score, m.Reason, m.Quote = answerMark(q, covered, missing, first, shared, lost, v.Answered)
		case "structure":
			m.Score, m.Reason, m.Quote = l.structure(q, ss, f)
		case "detail":
			m.Score, m.Reason, m.Quote = l.detail(ss, q)
		case "own":
			m.Score, m.Reason, m.Quote = l.own(ss, f)
		case "length":
			m.Score, m.Reason = lengthMark(q, a, len(words))
		case "clear":
			m.Score, m.Reason, m.Quote, v.Fillers = l.clear(ss, f, words)
		case "vocabulary":
			m.Score, m.Reason = vocabulary(words)
		case "linking":
			m.Score, m.Reason, m.Quote = l.linking(ss, f)
		}
		m.Rules = m.Score
		v.Marks = append(v.Marks, m)
	}
	if a.Spoken && a.Secs >= 15 && q.Lang == "en" {
		v.Pace = int(math.Round(float64(len(words)) * 60 / float64(a.Secs)))
		s, r := paceMark(v.Pace)
		v.Marks = append(v.Marks, Mark{Key: "pace", Label: markNames["pace"], Score: s, Weight: 5, Reason: r, By: "rules", Rules: s})
	}
	v.Better = l.better(q, ss, missing)
	for i, e := range q.Earlier {
		if n := overlap(content(e, q.Lang), aw); n > .6 && len(aw) >= 12 {
			v.Notes = append(v.Notes, fmt.Sprintf("Most of this answer was already in your answer to question %d. Keep a second example ready.", i+1))
			break
		}
	}
	v.total()
	return v
}

// total recalculates the score and the weakest line.
func (v *Verdict) total() {
	sum, all, worst := 0.0, 0.0, 0.0
	v.Weak = ""
	for _, m := range v.Marks {
		sum += float64(m.Score) / 4 * float64(m.Weight)
		all += float64(m.Weight)
		if lost := float64(4-m.Score) * float64(m.Weight); lost > worst {
			worst, v.Weak = lost, m.Key
		}
	}
	if all > 0 {
		v.Score = int(math.Round(sum / all * 100))
	}
	if !v.Answered {
		v.Score, v.Weak = min(v.Score, 30), "answer"
	}
	if v.NextBy != "model" {
		v.Next = exercises[v.Weak]
		if v.Weak == "" {
			v.Next = "Say this answer again without looking at it, and keep it within the suggested time."
		}
	}
}

var exercises = map[string]string{
	"answer":     "Read the question once more and write its key word on paper. Then give the answer in one sentence before you explain anything.",
	"structure":  "Write four short lines: where it was, what you had to do, what you did, what changed. Say them aloud in that order.",
	"detail":     "Add one number and one name to this answer: how many, how much, how long, or which tool. Then say it again.",
	"own":        "Say the answer again and start three sentences with I. Keep we only for what the whole team did.",
	"length":     "Set a timer to the suggested time and say the answer again. Stop when it rings and note what was still missing.",
	"clear":      "Say the answer again and stay silent where you would use a filler word. A short pause sounds fine.",
	"vocabulary": "Pick three words that you repeated and find another word for each. Use them in a second answer.",
	"linking":    "Give the answer again and join your ideas with because, for example and however at least once each.",
	"pace":       "Read a short paragraph aloud for one minute and count the words. Aim for 120 to 150, then repeat the answer.",
}

// pick returns the sentence with the highest value above zero.
func pick(ss []string, val func(string) int) string {
	best, at := 0, -1
	for i, s := range ss {
		if n := val(s); n > best {
			best, at = n, i
		}
	}
	if at < 0 {
		return ""
	}
	return ss[at]
}

func names(l []string) string {
	switch len(l) {
	case 0:
		return ""
	case 1:
		return l[0]
	}
	return strings.Join(l[:len(l)-1], ", ") + " and " + l[len(l)-1]
}

func answerMark(q Ask, covered, missing []string, first string, shared int, lost, answered bool) (int, string, string) {
	if lost {
		return 0, "You said that you have no answer. Say how you would find out, or use a similar example.", ""
	}
	if !answered {
		if len(missing) > 0 {
			return 0, "This does not answer the question yet. A full answer would mention " + names(missing) + ".", ""
		}
		return 0, "This is too short to answer the question.", ""
	}
	if len(q.Points) == 0 {
		if shared >= 2 {
			return 4, "You stay with the subject of the question.", ""
		}
		return 3, "The answer has substance. This question has no key points stored, so only the subject was compared.", ""
	}
	if len(covered) == 0 {
		return 1, "You talk about the subject, but these points are missing: " + names(missing) + ".", ""
	}
	r := float64(len(covered)) / float64(min(len(q.Points), 4))
	s := 1
	switch {
	case r >= .75:
		s = 4
	case r >= .5:
		s = 3
	case r >= .34:
		s = 2
	}
	text := "You mention " + names(covered) + "."
	if len(missing) > 0 {
		text += " Not mentioned: " + names(missing) + "."
	}
	return s, text, first
}

// part says which of the four parts a sentence belongs to, or -1.
func (l *lexicon) part(s string, i, n int) int {
	f := flat(s)
	sc := [4]float64{}
	for p := range l.parts {
		sc[p] = float64(hits(f, l.parts[p]))
	}
	if l.action != nil && l.action.MatchString(f) {
		sc[2] += 1.2
	}
	if n > 1 { // people usually tell a story in order
		at := float64(i) / float64(n-1)
		if sc[0] > 0 {
			sc[0] += .6 * (1 - at)
		}
		if sc[3] > 0 {
			sc[3] += .7 + .6*at
		}
	}
	best, at := 0.0, -1
	for p, v := range sc {
		if v > best {
			best, at = v, p
		}
	}
	return at
}

func (l *lexicon) split(ss []string) (parts [4][]string, rest []string) {
	for i, s := range ss {
		p := l.part(s, i, len(ss))
		if p < 0 && i == 0 && len(ss) > 2 && l.past != nil && len(wordsOf(s)) > 6 && l.past.MatchString(flat(s)) {
			p = 0 // a longer opening in the past tense sets the scene
		}
		if p >= 0 {
			parts[p] = append(parts[p], s)
		} else {
			rest = append(rest, s)
		}
	}
	return
}

func (l *lexicon) partsIn(ss []string) (n int) {
	p, _ := l.split(ss)
	for _, x := range p {
		if len(x) > 0 {
			n++
		}
	}
	return
}

func (l *lexicon) structure(q Ask, ss []string, f string) (int, string, string) {
	if q.Kind == "behavioural" {
		p, _ := l.split(ss)
		have, not := []string{}, []string{}
		for i, x := range p {
			if len(x) > 0 {
				have = append(have, strings.ToLower(partNames[i]))
			} else {
				not = append(not, strings.ToLower(partNames[i]))
			}
		}
		quote := ""
		if len(p[3]) > 0 {
			quote = p[3][len(p[3])-1]
		} else if len(p[2]) > 0 {
			quote = p[2][0]
		}
		if len(not) == 0 {
			return 4, "Situation, task, action and result are all there. The result is easy to find.", quote
		}
		if len(have) == 0 {
			return 0, "No story is visible. Say where it was, what you had to do, what you did and what changed.", ""
		}
		return len(have), "Found: " + names(have) + ". Missing: " + names(not) + ".", quote
	}
	why, ex := hits(f, l.reason), hits(f, l.example)
	s := 1
	if len(ss) >= 2 {
		s++
	}
	r := []string{}
	if why > 0 {
		s++
		r = append(r, "You give a reason.")
	} else {
		r = append(r, "Give a reason for what you say.")
	}
	if ex > 0 {
		s++
		r = append(r, "You support it with an example.")
	} else {
		r = append(r, "Support it with one short example.")
	}
	quote := pick(ss, func(x string) int { return hits(flat(x), l.example)*2 + hits(flat(x), l.reason) })
	return min(4, s), strings.Join(r, " "), quote
}

func (l *lexicon) concrete(s string, q Ask) int {
	n := hits(flat(s), l.numbers)
	for i, w := range strings.Fields(s) {
		w = strings.Trim(w, ".,;:!?()\"“”'।")
		if w == "" {
			continue
		}
		r, _ := utf8.DecodeRuneInString(w)
		if anyDigit(w) {
			n += 2
		} else if i > 0 && unicode.IsUpper(r) && !slices.Contains([]string{"I", "I'm", "I've", "I'd", "I'll", "I’m", "I’ve", "I’d", "I’ll"}, w) {
			n++
		}
	}
	return n
}

func (l *lexicon) detail(ss []string, q Ask) (int, string, string) {
	total, num := 0, false
	for _, s := range ss {
		total += l.concrete(s, q)
		num = num || anyDigit(s) || hits(flat(s), l.numbers) > 0
	}
	quote := pick(ss, func(s string) int { return l.concrete(s, q) })
	s := 0
	switch {
	case total >= 6 && num:
		s = 4
	case total >= 3 && num:
		s = 3
	case total >= 2 || num:
		s = 2
	case total == 1:
		s = 1
	}
	switch {
	case s == 0:
		return 0, "There is no number, name or date. A listener cannot picture the size of it.", ""
	case !num:
		return s, "You use names, but no number. Say how many, how much or how long.", quote
	case s < 4:
		return s, "Good start with a number. One more fact would make it easier to believe.", quote
	}
	return s, "Numbers and names make this easy to believe.", quote
}

func (l *lexicon) own(ss []string, f string) (int, string, string) {
	i, we := hits(f, l.mine), hits(f, l.ours)
	quote := pick(ss, func(s string) int { return hits(flat(s), l.ours) - hits(flat(s), l.mine) })
	switch {
	case i == 0 && we == 0:
		return 1, "It is not clear who did this. Say what you did yourself.", ""
	case i >= we*2:
		return 4, "It is clear what you did yourself.", ""
	case i >= we:
		return 3, "Mostly clear. In one place the team hides your own part.", quote
	case i*2 >= we:
		return 2, fmt.Sprintf("We and our appear %d times, I and my %d times. Say which part was yours.", we, i), quote
	}
	return 1, fmt.Sprintf("We and our appear %d times, I and my only %d times. The listener does not learn what you did.", we, i), quote
}

func lengthMark(q Ask, a Said, words int) (int, string) {
	secs := q.Seconds
	if secs <= 0 {
		secs = 120
	}
	var r float64
	var is string
	if a.Spoken && a.Secs > 0 {
		r = float64(a.Secs) / float64(secs)
		is = fmt.Sprintf("You spoke for %s. The suggested time is %s.", clock(a.Secs), clock(secs))
	} else {
		r = float64(words) / (float64(secs) * 2) // about 120 spoken words a minute
		is = fmt.Sprintf("%d words, about %s when spoken. The suggested time is %s.", words, clock(words/2), clock(secs))
	}
	switch {
	case r < .15:
		return 0, is + " Much too short to judge you by."
	case r < .3:
		return 1, is + " Add what you did and why."
	case r < .45:
		return 3, is + " There is room for one more detail."
	case r <= 1.15:
		return 4, is
	case r <= 1.5:
		return 2, is + " Shorten the background."
	}
	return 1, is + " Listeners lose the thread. Cut it by half."
}

func clock(s int) string {
	if s < 60 {
		return fmt.Sprintf("%d seconds", s)
	}
	return fmt.Sprintf("%d:%02d minutes", s/60, s%60)
}

func (l *lexicon) clear(ss []string, f string, words []string) (int, string, string, []string) {
	found, total := []string{}, 0
	for _, c := range l.fillers {
		if n := hits(f, []string{c}); n > 0 {
			total += n
			found = append(found, fmt.Sprintf("%s ×%d", strings.TrimSuffix(c, "_"), n))
		}
	}
	per := float64(total) * 100 / float64(max(30, len(words)))
	s := 4
	switch {
	case per > 8:
		s = 0
	case per > 5:
		s = 1
	case per > 3:
		s = 2
	case per > 1:
		s = 3
	}
	text, quote := "No filler words worth mentioning.", ""
	if total > 0 {
		quote = pick(ss, func(x string) int { return hits(flat(x), l.fillers) })
		text = fmt.Sprintf("%d filler words in %d words: %s.", total, len(words), strings.Join(found, ", "))
		if total == 1 {
			text = fmt.Sprintf("One filler word in %d words: %s.", len(words), found[0])
		}
	}
	if rep := repeated(words, l.stop); rep != "" {
		s = max(0, s-1)
		text += " You repeat “" + rep + "”."
		if quote == "" {
			quote = pick(ss, func(x string) int { return strings.Count(flat(x), " "+rep+" ") })
		}
	}
	return s, text, quote, found
}

// repeated finds a phrase of four words that is said more than once.
func repeated(w []string, stop map[string]bool) string {
	seen := map[string]int{}
	for i := 0; i+4 <= len(w); i++ {
		p, real := w[i:i+4], 0
		for _, x := range p {
			if !stop[x] {
				real++
			}
		}
		k := strings.Join(p, " ")
		if at, ok := seen[k]; ok && i-at >= 4 && real >= 2 {
			return k
		} else if !ok {
			seen[k] = i
		}
	}
	return ""
}

func vocabulary(w []string) (int, string) {
	if len(w) < 25 {
		return 1, "Too few words to show your range."
	}
	n := min(len(w), 100) // compare the same amount of text in short and long answers
	d := map[string]bool{}
	for _, x := range w[:n] {
		d[x] = true
	}
	r := len(d) * 100 / n
	limit := 0
	if n < 100 { // short texts always look more varied
		limit = (100 - n) / 8
	}
	text := fmt.Sprintf("%d different words in the first %d.", len(d), n)
	switch {
	case r >= 66+limit:
		return 4, text + " A good range."
	case r >= 58+limit:
		return 3, text
	case r >= 48+limit:
		return 2, text + " Some words come back often."
	}
	return 1, text + " Try other words for the ones that you repeat."
}

func (l *lexicon) linking(ss []string, f string) (int, string, string) {
	kinds := []string{}
	for _, c := range l.links {
		if hits(f, []string{c}) > 0 {
			kinds = append(kinds, strings.TrimSuffix(c, "_"))
		}
	}
	quote := pick(ss, func(x string) int { return hits(flat(x), l.links) })
	if len(kinds) == 0 {
		return 0, "The sentences stand next to each other. Join them with words such as because or however.", ""
	}
	return min(4, len(kinds)), "Linking words used: " + strings.Join(kinds, ", ") + ".", quote
}

func paceMark(p int) (int, string) {
	t := fmt.Sprintf("%d words per minute.", p)
	switch {
	case p >= 110 && p <= 165:
		return 4, t + " Easy to follow."
	case p >= 95 && p <= 180:
		return 3, t + " Still fine to follow."
	case p > 180:
		return 1 + b2i(p <= 200), t + " Slow down at the important sentence."
	}
	return 1 + b2i(p >= 75), t + " Long pauses are normal while you practise. Try the answer a second time."
}

func b2i(b bool) int {
	if b {
		return 1
	}
	return 0
}

func overlap(a, b map[string]bool) float64 {
	if len(a) == 0 || len(b) == 0 {
		return 0
	}
	n := 0
	for w := range a {
		if b[w] {
			n++
		}
	}
	return float64(n) / float64(min(len(a), len(b)))
}

var openers = regexp.MustCompile(`(?i)^(?:(?:so|well|and|but|okay|ok|then|yeah|yes)[,\s]+)+`)

// clean removes filler words and a weak opening from a sentence. It never adds a word.
func (l *lexicon) clean(s string) string {
	for _, c := range l.fillers {
		w := regexp.QuoteMeta(strings.TrimSuffix(c, "_"))
		s = regexp.MustCompile(`(?i)(^|[\s,])`+w+`([\s,.!?]|$)`).ReplaceAllStringFunc(s, func(m string) string {
			if e := m[len(m)-1]; e == '.' || e == '!' || e == '?' {
				return string(e)
			}
			return " "
		})
	}
	s = strings.TrimSpace(openers.ReplaceAllString(strings.TrimSpace(s), ""))
	s = regexp.MustCompile(`\s+([,.!?])`).ReplaceAllString(regexp.MustCompile(`\s+`).ReplaceAllString(s, " "), "$1")
	s = regexp.MustCompile(`,+([,.!?])`).ReplaceAllString(strings.TrimLeft(s, ", "), "$1")
	if s == "" {
		return ""
	}
	r, n := utf8.DecodeRuneInString(s)
	s = string(unicode.ToUpper(r)) + s[n:]
	if last, _ := utf8.DecodeLastRuneInString(s); !strings.ContainsRune(".!?।\"”", last) {
		s = strings.TrimRight(s, ", ") + "."
	}
	return s
}

func (l *lexicon) tidy(ss []string) string {
	out := []string{}
	for _, s := range ss {
		if c := l.clean(s); c != "" && !slices.Contains(out, c) {
			out = append(out, c)
		}
	}
	return strings.Join(out, " ")
}

var partGaps = [4]string{"Where and when was this? One sentence.", "What did you have to achieve, and by when?", "What did you do yourself? Name the first two steps.", "What changed? Give a number, or say what somebody told you."}

// better rebuilds the answer from the person's own sentences. Missing facts become gaps to fill in.
func (l *lexicon) better(q Ask, ss []string, missing []string) []Line {
	out := []Line{}
	if q.Kind == "behavioural" {
		known, _ := l.split(ss)
		p, at := [4][]string{}, 0
		for _, s := range ss { // an unclear sentence stays with the one before it
			for i := range known {
				if slices.Contains(known[i], s) {
					at = i
				}
			}
			p[at] = append(p[at], s)
		}
		for i := range p {
			ln := Line{Part: partNames[i], Text: l.tidy(p[i]), From: "answer"}
			if len(known[i]) == 0 {
				ln.Gap = partGaps[i]
			} else if i == 3 && !anyDigit(ln.Text) && hits(flat(ln.Text), l.numbers) == 0 {
				ln.Gap = "Add a number: how much, how many or how long?"
			}
			out = append(out, ln)
		}
	} else {
		direct, ex, rest := []string{}, []string{}, []string{}
		for _, s := range ss {
			f, point := flat(s), false
			for _, p := range q.Points {
				point = point || hits(f, p.Cues) > 0
			}
			switch {
			case hits(f, l.example) > 0:
				ex = append(ex, s)
			case point:
				direct = append(direct, s)
			default:
				rest = append(rest, s)
			}
		}
		if len(direct) == 0 {
			direct, rest = rest, nil
		}
		first := Line{Part: "Answer first", Text: l.tidy(direct), From: "answer"}
		if first.Text == "" {
			first.Gap = "Answer the question in one sentence."
		}
		out = append(out, first)
		if t := l.tidy(rest); t != "" {
			out = append(out, Line{Part: "Then explain", Text: t, From: "answer"})
		}
		e := Line{Part: "Example", Text: l.tidy(ex), From: "answer"}
		if e.Text == "" {
			e.Gap = "One short example from your own work or studies."
		}
		out = append(out, e)
		if len(missing) > 0 && q.Kind != "language" {
			out = append(out, Line{Part: "Still open", Gap: "Say something about " + names(missing[:min(3, len(missing))]) + ".", From: "answer"})
		}
	}
	if s := cvLine(q, ss); s != "" {
		out = append(out, Line{Part: "From your CV", Text: s, From: "cv"})
	}
	return out
}

// cvLine finds a line of the CV with a number that fits the question and was not used.
func cvLine(q Ask, ss []string) string {
	text := strings.Join(ss, " ")
	want, said := content(q.Text+" "+text, q.Lang), flat(text)
	best, line := 1, ""
	for _, s := range strings.Split(q.CV, "\n") {
		s = strings.TrimSpace(strings.TrimLeft(strings.TrimSpace(s), "-•*·–"))
		if n := len(wordsOf(s)); n < 5 || n > 45 || !anyDigit(s) {
			continue
		}
		c, n := content(s, q.Lang), 0
		if overlap(c, content(said, q.Lang)) > .7 {
			continue
		}
		for w := range c {
			if want[w] {
				n++
			}
		}
		if n > best {
			best, line = n, s
		}
	}
	return line
}

// Follow-up rules, used when no model is connected.
type follow struct{ Text, Why string }

// followUp returns the question that a careful interviewer would add, or nothing.
func followUp(q Ask, a Said, v Verdict, own []string) follow {
	if v.Words == 0 {
		return follow{}
	}
	get := func(k string) int {
		for _, m := range v.Marks {
			if m.Key == k {
				return m.Score
			}
		}
		return 4
	}
	t, ok := followText[q.Lang]
	if !ok {
		t = followText["en"]
	}
	switch {
	case !v.Answered || v.Words < 18:
		return follow{t["more"], "The answer was too short or missed the question."}
	case q.Kind == "behavioural" && !l4(q, a, 3):
		return follow{t["result"], "The answer had no result."}
	case q.Kind == "behavioural" && !l4(q, a, 2):
		return follow{t["action"], "It was not clear what you did."}
	case get("own") <= 1:
		return follow{t["own"], "The answer spoke about the team, not about you."}
	case len(own) > 0 && get("answer") <= 3:
		return follow{own[0], "This question belongs to the previous one."}
	case get("detail") <= 1:
		return follow{t["number"], "The answer had no number, name or date."}
	}
	return follow{}
}

func l4(q Ask, a Said, part int) bool {
	p, _ := lex(q.Lang).split(sentences(a.Text))
	return len(p[part]) > 0
}

var followText = map[string]map[string]string{
	"en": {"more": "Can you tell me more about that, with one example?", "result": "What came out of it in the end?", "action": "What exactly did you do yourself, step by step?", "own": "Which part of that was your own work?", "number": "Can you put a number on that? How many, how much or how long?"},
	"es": {"more": "¿Puede contarme un poco más, con un ejemplo?", "result": "¿Cuál fue el resultado al final?", "action": "¿Qué hizo usted exactamente, paso a paso?", "own": "¿Qué parte de eso hizo usted?", "number": "¿Puede darme una cifra? ¿Cuánto, cuántos o cuánto tiempo?"},
	"bn": {"more": "একটা উদাহরণ দিয়ে আরেকটু বলবেন?", "result": "শেষ পর্যন্ত ফল কী হলো?", "action": "আপনি নিজে ঠিক কী কী করেছিলেন, ধাপে ধাপে বলুন।", "own": "এর মধ্যে কোন অংশটা আপনার নিজের কাজ ছিল?", "number": "একটা সংখ্যা দিয়ে বলতে পারবেন? কত জন, কত টাকা বা কত দিন?"},
}
