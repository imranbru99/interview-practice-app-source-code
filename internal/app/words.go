package app

import (
	"regexp"
	"strings"
	"unicode"
)

// Languages with a built-in question bank and reading rules.
var languages = []struct{ Code, Name, Speech string }{{"en", "English", "en-US"}, {"es", "Spanish", "es-ES"}, {"bn", "Bangla", "bn-BD"}}

func langName(code string) string {
	for _, l := range languages {
		if l.Code == code {
			return l.Name
		}
	}
	return "English"
}

func speechCode(code string) string {
	for _, l := range languages {
		if l.Code == code {
			return l.Speech
		}
	}
	return "en-US"
}

// lexicon holds the signal words of one language.
type lexicon struct {
	parts   [4][]string // situation, task, action, result
	action  *regexp.Regexp
	past    *regexp.Regexp // a verb that tells of the past
	fillers []string
	links   []string
	reason  []string
	example []string
	mine    []string
	ours    []string
	lost    []string // the person says that there is no answer
	numbers []string
	stop    map[string]bool
}

func set(s string) map[string]bool {
	m := map[string]bool{}
	for _, w := range strings.Fields(s) {
		m[w] = true
	}
	return m
}

func cues(s string) []string { return strings.Split(s, "|") }

// Cues match at the start of a word. A cue that ends with _ must also end there.
var lexicons = map[string]*lexicon{
	"en": {
		parts: [4][]string{
			cues("when i was|when we|while i|while we|at my|at our|in my previous|in my last|in my first|last year_|last month_|last summer|last spring|last winter|last autumn|two years ago|a year ago|there was|there were|we had_|we were|our team|the company|during|one day|one evening|one morning|at the time|worked at|worked as|worked for|working at|working as|i was working|in 20"),
			cues("my job was|my task|my role was|my goal|my part was|i had to|i needed to|i was responsible|i was asked|i was in charge|the goal|the aim|the target|we needed|we had to|the deadline|was due|asked me to|wanted me to|it was up to me"),
			cues("i decided|first i|then i|so i_|next i|after that i|i started by|i began|i called|i asked|i set up|i built|i wrote|i made a|i split|i offered|i suggested|i explained|i organised|i organized"),
			cues("as a result|in the end|the result|the outcome|resulted in|this led|that led|which led|which meant|led to|reduced|increased|saved|improved|went from|went down|went up|dropped from|dropped to|fell from|fell to|cut the|grew|we finished|i finished|was finished|delivered on|shipped on|since then|we won|the customer thanked|thanked us|no complaints|i learned|i learnt|they renewed|they stayed|now they|now we|now i_|today they"),
		},
		action:  regexp.MustCompile(`\bi (?:also |then |quickly |personally |first )?(?:(?:[a-z]{3,}ed)|built|wrote|made|took|set|began|led|ran|spoke|told|met|found|taught|went|gave|put|sent|kept|drew|chose|sat|split|cut|got|bought|sold|held|brought|showed|paid|left|drove|read|heard)\b`),
		past:    regexp.MustCompile(`\b(?:was|were|had|came|went|got|[a-z]{3,}ed)\b`),
		fillers: cues("um_|umm_|uh_|uhh_|er_|erm_|hmm_|you know_|i mean_|kind of_|sort of_|basically_|literally_|actually_|or something_|and stuff_|you see_"),
		links:   cues("because|however|although|therefore|for example|for instance|on the other hand|in addition|first of all|firstly|secondly|finally|while_|whereas|as a result|in my opinion|instead|unless|even though|besides|that is why|so that|after that|meanwhile"),
		reason:  cues("because|so that|the reason|that is why|that way|in order to|which means|therefore|since_|to avoid|otherwise"),
		example: cues("for example|for instance|such as|like when|in one case|one time|once i|when i was|last year_|in my last|in my previous|at my"),
		mine:    cues("i_|my_|me_|i've_|i'd_|myself_"),
		ours:    cues("we_|our_|us_|we've_|we'd_"),
		lost:    cues("i don't know_|i do not know_|no idea_|not sure what to say_|i can't think of|i cannot think of|i have no example|nothing comes to mind"),
		numbers: cues("two_|three_|four_|five_|six_|seven_|eight_|nine_|ten_|eleven_|twelve_|fifteen_|twenty|thirty|forty|fifty|sixty|seventy|eighty|ninety|hundred|thousand|million|half_|half of|twice_|double|a third_|a quarter_|percent|per cent"),
		stop:    set("a an and are as at be been but by can could did do does for from had has have he her him his how i if in into is it its just like me more most my no not of on one or our out own she should so some than that the their them then there these they this to too up us very was we were what when where which while who why will with would you your about after also any before being both each few get got only other over same such through under until yours tell time describe give example walk talk say make made want work worked working thing things really well much many"),
	},
	"es": {
		parts: [4][]string{
			cues("cuando trabaj|cuando estaba|en mi anterior|en mi trabajo|en mi empresa|el año pasado|hace un año|hace dos|había|teníamos|durante|un día|trabajaba|estaba trabajando"),
			cues("tenía que|tuve que|mi tarea|mi objetivo|mi responsabilidad|me pidieron|debía|el objetivo|la meta|el plazo|era responsable"),
			cues("decidí|primero|luego|después|entonces|hablé|llamé|organicé|propuse|preparé|expliqué|hice|empecé|creé|ofrecí|pregunté|revisé"),
			cues("como resultado|al final|el resultado|logramos|logré|conseguí|conseguimos|reduj|aument|mejor|ahorr|bajó|subió|desde entonces|aprendí|terminamos|gracias a"),
		},
		fillers: cues("eh_|em_|este_|o sea_|digamos_|pues_|bueno_|como que_|básicamente_"),
		links:   cues("porque|sin embargo|aunque|por lo tanto|por ejemplo|además|en primer lugar|finalmente|mientras|en cambio|por eso|a pesar de|para que"),
		reason:  cues("porque|para que|por eso|ya que|así que|de modo que|para evitar"),
		example: cues("por ejemplo|una vez|en mi anterior|el año pasado|cuando trabaj|en mi trabajo"),
		mine:    cues("yo_|mi_|mis_|me_|conmigo_"),
		ours:    cues("nosotros|nuestr|nos_"),
		lost:    cues("no sé qué decir|no lo sé_|no se me ocurre|ni idea_"),
		numbers: cues("dos_|tres_|cuatro_|cinco_|seis_|siete_|ocho_|nueve_|diez_|doce_|quince_|veinte|treinta|cuarenta|cincuenta|cien|mil_|mitad|doble|por ciento"),
		stop:    set("a al algo como con cual cuando cuál de del desde donde el ella en entre era es esa ese eso esta este esto fue ha hace hay la las le les lo los me mi mis muy más ni no nos o para pero por porque que qué se ser si sin sobre su sus te tiene tu tus un una uno y ya yo usted cuénteme hábleme describa trabajo vez"),
	},
	"bn": {
		parts: [4][]string{
			cues("যখন আমি|আগের|গত বছর|গত মাসে|সেই সময়|তখন|একদিন|একবার|আমাদের দোকানে|আমাদের দল|কাজ করতাম|চাকরি করতাম|সময় আমাদের"),
			cues("আমার দায়িত্ব|আমার কাজ ছিল|আমাকে বলা|করতে হতো|করতে হয়েছিল|লক্ষ্য ছিল|সময়সীমা|করতে হবে|দরকার ছিল"),
			cues("আমি প্রথমে|প্রথমে|তারপর|এরপর|সিদ্ধান্ত নি|আমি ঠিক করলাম|কথা বললাম|বলেছি|বললাম|করলাম|তৈরি কর|শুরু কর|ভাগ কর|জানালাম|লিখে রাখ"),
			cues("ফলে|শেষে|শেষ পর্যন্ত|ফলাফল|কমে|বেড়ে|বাড়ল|কমল|সফল|সময়মতো|শিখেছি|শিখলাম|এরপর থেকে|এখন"),
		},
		fillers: cues("মানে_|আসলে_|ইয়ে_|আরকি_|ওই যে_|উম_"),
		links:   cues("কারণ|তাই_|কিন্তু|তবে_|যদিও|যেমন_|উদাহরণ|প্রথমত|দ্বিতীয়ত|এছাড়া|অন্যদিকে|যাতে|সুতরাং"),
		reason:  cues("কারণ|যাতে|তাই_|সেজন্য|এজন্য|সুতরাং"),
		example: cues("যেমন_|উদাহরণ|একবার|গত বছর|যখন আমি|আগের"),
		mine:    cues("আমি|আমার|আমাকে|নিজে"),
		ours:    cues("আমরা|আমাদের"),
		lost:    cues("জানি না_|মনে পড়ছে না_|বলতে পারব না_"),
		numbers: cues("দুই|তিন|চার_|পাঁচ|ছয়_|সাত_|আট_|নয়_|দশ|বারো|পনেরো|বিশ|ত্রিশ|চল্লিশ|পঞ্চাশ|একশ|হাজার|লাখ|অর্ধেক|দ্বিগুণ|শতাংশ"),
		stop:    set("আমি আমার আমরা আপনি আপনার এবং ও এই সেই যে যা কি কী না হয় হয়ে ছিল করে করা করি জন্য থেকে সঙ্গে একটি একটা কোন কোনো তার তা বলুন কথা সম্পর্কে কেন কীভাবে কাজ সময়"),
	},
}

func lex(lang string) *lexicon {
	if l := lexicons[lang]; l != nil {
		return l
	}
	return lexicons["en"]
}

// flat turns text into lower-case words with single spaces around them, ready for cue search.
func flat(s string) string {
	var b strings.Builder
	b.WriteByte(' ')
	sp := true
	for _, r := range strings.ToLower(s) {
		switch {
		case r == '’':
			r = '\''
			fallthrough
		case unicode.IsLetter(r), unicode.IsMark(r), unicode.IsDigit(r), r == '\'', r == '%', r == '+', r == '#':
			b.WriteRune(r)
			sp = false
		default:
			if !sp {
				b.WriteByte(' ')
				sp = true
			}
		}
	}
	if !sp {
		b.WriteByte(' ')
	}
	return b.String()
}

func cueForm(cue string) string {
	if strings.HasSuffix(cue, "_") {
		return " " + strings.ToLower(strings.TrimSuffix(cue, "_")) + " "
	}
	return " " + strings.ToLower(cue)
}

// hits counts how many times the cues occur in flat text.
func hits(f string, cs []string) (n int) {
	for _, c := range cs {
		form := cueForm(c)
		for at := 0; ; {
			i := strings.Index(f[at:], form)
			if i < 0 {
				break
			}
			n++
			at += i + max(1, len(form)-1)
		}
	}
	return n
}

func wordsOf(s string) []string { return strings.Fields(flat(s)) }

// content returns the words that carry meaning, cut to a rough stem.
func content(s, lang string) map[string]bool {
	stop, out := lex(lang).stop, map[string]bool{}
	for _, w := range wordsOf(s) {
		w = strings.Trim(w, "'%")
		if r := []rune(w); !stop[w] && len(r) > 2 {
			out[stem(w)] = true
		}
	}
	return out
}

func stem(w string) string {
	for _, e := range []string{"ations", "ation", "ingly", "ments", "ment", "ings", "ing", "ies", "ied", "ers", "ed", "er", "es", "ly", "s", "e", "y"} {
		if t := strings.TrimSuffix(w, e); t != w && len(t) >= 3 {
			w = t
			break
		}
	}
	return w
}

var ends = regexp.MustCompile(`[.!?।]+["”')]*(?:\s+|$)|\n+`)
var turns = regexp.MustCompile(`(?i)\s(?:and then|and so|after that|then i|so i|but then|in the end|as a result)\s`)

// sentences splits an answer. A transcript without full stops is split at the usual turns of speech.
func sentences(s string) []string {
	out, at := []string{}, 0
	add := func(p string) {
		p = strings.TrimSpace(p)
		for len(strings.Fields(p)) > 38 {
			m := turns.FindAllStringIndex(p, -1)
			cut := -1
			for _, x := range m {
				if len(strings.Fields(p[:x[0]])) >= 8 {
					cut = x[0]
					break
				}
			}
			if cut < 0 {
				break
			}
			out = append(out, strings.TrimSpace(p[:cut]))
			p = strings.TrimSpace(p[cut:])
		}
		if len(wordsOf(p)) > 0 {
			out = append(out, p)
		}
	}
	for _, m := range ends.FindAllStringIndex(s, -1) {
		add(s[at:m[1]])
		at = m[1]
	}
	add(s[at:])
	return out
}

func anyDigit(s string) bool { return strings.IndexFunc(s, unicode.IsDigit) >= 0 }
