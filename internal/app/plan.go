package app

import (
	"fmt"
	"slices"
	"sort"
	"strings"
)

// Choice is a value with the name shown to people.
type Choice struct{ Key, Name, Text string }

var kinds = []Choice{
	{"mixed", "Mixed", "Motivation, past behaviour and the subject itself"},
	{"behavioural", "Behavioural", "Tell me about a time when"},
	{"technical", "Technical", "Questions about the subject of the job"},
	{"hr", "HR", "Motivation, plans, practical matters"},
	{"language", "Language speaking test", "Describe, explain, give an opinion"},
	{"visa", "Visa or scholarship", "Purpose, funding, plans"},
}

var levels = []Choice{{"junior", "Entry level", ""}, {"mid", "Experienced", ""}, {"senior", "Senior or lead", ""}}

// style is a neutral type of organisation. It shifts the choice of questions, nothing else.
type style struct {
	Choice
	likes []string // competencies that come up more often
}

var styles = []style{
	{Choice{"balanced", "No special style", "An even mix"}, nil},
	{Choice{"panel", "Structured panel", "The same clear questions for everybody, much about past behaviour"}, []string{"organisation", "integrity", "teamwork", "ownership"}},
	{Choice{"startup", "Small, fast team", "Initiative, learning and change"}, []string{"initiative", "learning", "adaptability", "results"}},
	{Choice{"corporate", "Large company", "Working across teams and through rules"}, []string{"leadership", "teamwork", "analysis", "organisation"}},
	{Choice{"public", "Public service", "Care, fairness and rules"}, []string{"integrity", "service", "organisation", "resilience"}},
	{Choice{"customer", "Close to customers", "Service, pressure and talk"}, []string{"service", "resilience", "teamwork", "initiative"}},
}

func nameOf(cs []Choice, key string) string {
	for _, c := range cs {
		if c.Key == key {
			return c.Name
		}
	}
	return key
}

func styleOf(key string) style {
	for _, s := range styles {
		if s.Key == key {
			return s
		}
	}
	return styles[0]
}

func validChoice(cs []Choice, key string) bool {
	return slices.ContainsFunc(cs, func(c Choice) bool { return c.Key == key })
}

// skills maps a tag of the question bank to the words that name it in a job post or a CV.
var skills = []struct{ Tag, Name, Cues string }{
	{"go", "Go", "golang_|go developer|go_ services|in go_|go and_"}, {"python", "Python", "python"}, {"javascript", "JavaScript", "javascript|typescript|node js|node.js"}, {"java", "Java", "java_"},
	{"react", "React", "react_|react js|vue_|angular"}, {"html", "HTML and CSS", "html|css_"}, {"accessibility", "accessibility", "accessibility|wcag"}, {"sql", "SQL", "sql|postgres|mysql|sqlite|relational database"},
	{"api", "APIs", "api_|apis_|rest_|graphql|web service"}, {"cache", "caching", "redis|cache|caching"}, {"git", "Git", "git_|github|gitlab"}, {"testing", "testing", "unit test|test automation|testing|quality assurance"},
	{"docker", "Docker", "docker|container|kubernetes"}, {"linux", "Linux", "linux|unix"}, {"cloud", "cloud hosting", "aws_|azure|cloud"}, {"security", "security", "security|owasp"},
	{"data", "data analysis", "data anal|analytics|dashboard|reporting|statistics"}, {"excel", "spreadsheets", "excel|spreadsheet"},
	{"accounting", "accounting", "accounting|accountant|accounts payable|accounts receivable|ledger|month end"}, {"bookkeeping", "bookkeeping", "bookkeep"}, {"finance", "finance", "finance|budgeting|financial"},
	{"sales", "sales", "sales|selling|key account"}, {"customer-service", "customer service", "customer service|customer care|customer support|client service|call center|call centre"}, {"retail", "retail", "retail|shop floor|cashier|store assistant"},
	{"nursing", "nursing", "nurse|nursing|ward_|patient"}, {"care", "care", "caregiver|care home|elderly care|care assistant"},
	{"teaching", "teaching", "teacher|teaching|lesson|classroom|tutor"}, {"project-management", "project management", "project manage|project plan|stakeholder|scrum|agile"}, {"management", "leading people", "team lead|lead a team|manage a team|line manage|supervis"},
	{"hospitality", "hospitality", "hotel|hospitality|front desk|restaurant|waiter"}, {"kitchen", "kitchen work", "kitchen|chef|cook_"}, {"office", "office work", "office admin|administrative|assistant to|scheduling|front office"},
	{"scholarship", "a scholarship", "scholarship|fellowship"}, {"study", "studies", "master|bachelor|university|degree programme"},
}

// Skill is a subject found in the job post, the role or the CV.
type Skill struct {
	Tag, Name string
	Job, CV   int
}

// readSkills counts which known subjects the job post and the CV mention.
func readSkills(role, job, cv string) []Skill {
	out := []Skill{}
	j, c := flat(role+" . "+job), flat(cv)
	for _, k := range skills {
		s := Skill{Tag: k.Tag, Name: k.Name, Job: hits(j, cues(k.Cues)), CV: hits(c, cues(k.Cues))}
		if s.Job > 0 || s.CV > 0 {
			out = append(out, s)
		}
	}
	sort.SliceStable(out, func(a, b int) bool { return out[a].Job*3+out[a].CV > out[b].Job*3+out[b].CV })
	return out
}

// Spec says what kind of interview is wanted.
type Spec struct {
	Role, Level, Lang, Kind, Style, Job, CV string
	Minutes                                 int
}

// Item is one question of a plan.
type Item struct {
	BankID                                               int64
	Text, Kind, Competency, Points, Follow, Tip, Why, By string
	Secs                                                 int
}

func itemOf(b Row, why string) Item {
	return Item{BankID: b.I("id"), Text: b.S("text"), Kind: b.S("kind"), Competency: b.S("competency"), Points: b.S("points"), Follow: b.S("follow"), Tip: b.S("tip"), Secs: int(b.I("secs")), Why: why, By: "rules"}
}

// makePlan chooses questions from the bank for the time that is available.
// seen holds the ids of questions that this person answered lately.
func makePlan(sp Spec, bank []Row, seen map[int64]bool) (plan []Item, note string) {
	sk := readSkills(sp.Role, sp.Job, sp.CV)
	job := map[string]Skill{}
	for _, k := range sk {
		job[k.Tag] = k
	}
	st := styleOf(sp.Style)
	type cand struct {
		r     Row
		score int
		why   string
	}
	pool := map[string][]cand{}
	langs := map[string]bool{}
	for _, b := range bank {
		if b.S("lang") == sp.Lang {
			langs[b.S("kind")] = true
		}
	}
	swapped := []string{}
	for _, b := range bank {
		k := b.S("kind")
		if b.S("lang") != sp.Lang && (langs[k] || b.S("lang") != "en") {
			continue
		}
		c := cand{r: b, why: "A standard question of this kind."}
		if b.I("pack_id") > 0 {
			c.score, c.why = c.score+3, "From a question pack of your centre."
		}
		if slices.Contains(st.likes, b.S("competency")) {
			c.score += 3
			c.why = "Typical for the style " + strings.ToLower(st.Name) + "."
		}
		best := 0
		for _, t := range strings.Split(b.S("tags"), ",") {
			if s, ok := job[t]; ok {
				if v := min(s.Job, 3)*3 + min(s.CV, 1)*2; v > best {
					best = v
					switch {
					case s.Job > 0 && s.CV > 0:
						c.why = "The job asks for " + s.Name + " and your CV mentions it."
					case s.Job > 0 && sp.CV != "":
						c.why = "The job asks for " + s.Name + ". Your CV does not mention it."
					case s.Job > 0:
						c.why = "The job asks for " + s.Name + "."
					default:
						c.why = "Your CV mentions " + s.Name + "."
					}
				}
			}
		}
		c.score += best
		if k == "technical" && best == 0 && b.I("pack_id") == 0 {
			c.score -= 8 // a subject that nobody mentioned
		}
		switch lv := b.S("level"); {
		case lv == sp.Level:
			c.score += 2
		case lv == "senior" && sp.Level == "junior":
			c.score -= 6
		case lv == "junior" && sp.Level == "senior":
			c.score -= 3
		}
		if seen[b.I("id")] {
			c.score -= 5
		}
		pool[k] = append(pool[k], c)
	}
	for k := range pool {
		sort.SliceStable(pool[k], func(a, b int) bool { return pool[k][a].score > pool[k][b].score })
	}
	left := sp.Minutes * 60
	used := map[int64]bool{}
	comp := map[string]int{}
	add := func(it Item) bool {
		if len(plan) > 0 && it.Secs > left+20 || used[it.BankID] && it.BankID > 0 {
			return false
		}
		plan, left = append(plan, it), left-it.Secs
		used[it.BankID] = true
		comp[it.Competency]++
		return true
	}
	take := func(kind string) bool {
		best, at := -1000, -1
		for i, c := range pool[kind] {
			if v := c.score - 4*comp[c.r.S("competency")]; !used[c.r.I("id")] && int(c.r.I("secs")) <= left+20 && v > best {
				best, at = v, i
			}
		}
		if at < 0 {
			return false
		}
		if pool[kind][at].r.S("lang") != sp.Lang && !slices.Contains(swapped, kind) {
			swapped = append(swapped, kind)
		}
		return add(itemOf(pool[kind][at].r, pool[kind][at].why))
	}
	opening := func() {
		for _, c := range pool["hr"] {
			if k := c.r.S("key"); strings.HasSuffix(k, "-intro") && c.r.S("lang") == sp.Lang {
				add(itemOf(c.r, "Nearly every interview starts like this."))
			}
		}
	}
	gap := func() { // questions made from the job post and the CV
		if sp.Lang != "en" || sp.Job == "" {
			return
		}
		n := 0
		for _, k := range sk {
			if k.Job == 0 || n == 2 || k.Tag == "study" || k.Tag == "scholarship" {
				continue
			}
			it := Item{Kind: "technical", Competency: k.Tag, Secs: 120, By: "rules", Points: toJSON([]Point{{Label: k.Name, Cues: cues(k.lookup())}, {Label: "an example", Cues: lexicons["en"].example}, {Label: "what you did", Cues: []string{"i "}}})}
			if k.CV > 0 {
				it.Text = "Your CV mentions " + k.Name + ". Walk me through one piece of work where you used it."
				it.Why = fmt.Sprintf("%s appears in the job post and in your CV.", up(k.Name))
			} else if sp.CV != "" {
				it.Text = "The job asks for " + k.Name + ", but I do not see it in your CV. How would you handle that part of the work?"
				it.Why = fmt.Sprintf("%s appears in the job post, not in your CV.", up(k.Name))
				it.Tip = "Say honestly what you know, name something related, and how you would close the gap."
			} else {
				continue
			}
			if add(it) {
				n++
			}
		}
	}
	switch sp.Kind {
	case "mixed":
		opening()
		gap()
		for i, miss := 0, 0; left >= 60 && miss < 3; i++ {
			if take([]string{"behavioural", "technical", "hr"}[i%3]) {
				miss = 0
			} else {
				miss++
			}
		}
	case "technical":
		gap()
		for left >= 60 && take("technical") {
		}
	default:
		if sp.Kind == "hr" {
			opening()
		}
		for left >= 60 && take(sp.Kind) {
		}
	}
	if len(swapped) > 0 && sp.Lang != "en" {
		names := []string{}
		for _, k := range swapped {
			names = append(names, strings.ToLower(nameOf(kinds, k)))
		}
		note = "The built-in bank has no " + strings.Join(names, " or ") + " questions in " + langName(sp.Lang) + ", so those are in English. A question pack or a connected model can add them."
	}
	return plan, note
}

func (k Skill) lookup() string {
	for _, x := range skills {
		if x.Tag == k.Tag {
			return x.Cues
		}
	}
	return k.Name
}

func up(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}
