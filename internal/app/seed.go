package app

import (
	"context"
	"database/sql"
	_ "embed"
	"os"
	"path/filepath"
	"time"

	"github.com/imranbru99/interview-practice-app-source-code/internal/platform"
)

// demoVoice is a computer voice that reads one of the demo answers.
//
//go:embed demo.webm
var demoVoice []byte

const demoVoiceSecs = 42

// demoAnswers holds a weak, a fair and a good answer to some questions of the bank.
var demoAnswers = map[string][3]string{
	"b-customer": {
		"Well, customers are sometimes angry. You just have to stay calm, you know, and basically be friendly and then it is usually fine.",
		"At the shop a customer was angry because his order was late. I said sorry and we sent a new one. He was happy in the end.",
		"In June at the hotel, a couple arrived at eleven at night and their room was already taken. They were tired and quite upset. I had to find them a bed, and the hotel was full. First I listened and said sorry, without looking for excuses. Then I called two hotels in the same street and found a double room for the same price. I paid for the taxi from our cash box and wrote it down for my manager. The next morning they came back for breakfast and thanked us. Since then I check the arrivals list at six every evening, and we had no double booking for the rest of the summer.",
	},
	"b-deadline": {
		"I am good with deadlines. We always kind of finished on time, because we are a good team and we help each other.",
		"Last year at the print shop we had a big order and the machine broke. We were short of time. We split the work and asked another shop for help. We finished it.",
		"Last spring at the print shop we had 900 programmes to deliver by Friday noon, and on Wednesday the cutter broke. I had to find another way to cut them within a day. I called two other shops, split the order between them and drove the paper over myself. I also told the customer the same afternoon that it would be close. All 900 arrived on Friday at ten, two hours early, and the customer ordered again in autumn.",
	},
	"b-conflict": {
		"I do not really have conflicts with colleagues. I get on well with everybody.",
		"A colleague and I disagreed about the shift plan. She wanted early shifts only. We talked about it and found a compromise.",
		"In my last job a colleague wanted to answer every email the same day, and I thought that we should call the urgent ones first. It was up to me to make the plan for our desk. I asked her to sit down with me for ten minutes and listened to her reasons. She was afraid that customers would feel ignored. I suggested a short reply within an hour and a call list for the urgent cases. We tried it for two weeks. In the end the open emails went down from 60 to about 15, and we still work that way.",
	},
	"b-mistake": {
		"Um, I made some mistakes, like everybody. I think it is important to learn from mistakes, you know, and to be careful.",
		"Once I sent an invoice to the wrong customer. I noticed it and called them. Then I corrected it. Now I am more careful with addresses.",
		"Last autumn I sent 40 invitations with the wrong date. It was my mistake, I had copied an old file. I had to correct it before anybody booked a train. I called the eight people who live far away and wrote to the others within an hour. Everybody came on the right day. Since then a second person reads every letter before it goes out, and I wrote a short checklist that the office still uses.",
	},
	"b-team": {
		"We were a good team. We did everything together and we had a good atmosphere, and we always helped our colleagues.",
		"In the call centre we were six people. We had a meeting every morning. I helped new colleagues with the system.",
		"In the call centre we were six people on the evening shift. I was the one who looked after new colleagues. I wrote a two page guide for the first week and sat next to each of them for an hour a day. We shared difficult cases on a board, so that nobody had to solve them alone. New people took their first own call after three days instead of two weeks.",
	},
	"h-intro": {
		"My name is on the CV. I am a friendly person and I like to work with people.",
		"I am working at a hotel at the moment. Before that I worked in a call centre for two years. I am looking for a new job in an office.",
		"At the moment I work at the front desk of a hotel with 80 rooms, where I look after bookings and complaints. Before that I spent two years in a call centre, so I am used to solving problems on the phone. I am looking for this role because I want to work with the same customers over a longer time, for example in your booking team.",
	},
	"h-why": {
		"I need a job and your company looks nice. I think it would be a good opportunity for me.",
		"I want this job because I like to work with customers and I have experience. I would like to learn more about planning.",
		"I want this job because the post says that one person looks after a customer from the first call to the invoice. At the hotel I only see a small part of that. I bring three years of experience with bookings and complaints, and I can work with spreadsheets. Next I would like to learn how you plan the tours, for example how you set prices for groups of 20 or more.",
	},
	"h-strength": {
		"I am motivated, flexible, reliable, friendly and a team player.",
		"I am good at listening. Last month a guest was upset and I helped him, so he stayed.",
		"I am good at staying calm when several things happen at once. Last month 34 guests arrived within an hour while the card machine was down. I sorted the queue by who needed a lift, wrote the payments on a list and entered them later. That helped the team, because nobody had to run between desk and office, and all payments were right in the evening.",
	},
	"h-weak": {
		"I am a perfectionist. Actually I have no real weakness.",
		"I find it difficult to say no. So I now ask when it is needed. It is better than before.",
		"I find it hard to speak in front of a large group. Two years ago I read every word from a paper. So I started to give the short morning briefing for five colleagues, once a week. Now I need only three key words on a card, and last month I spoke in front of 25 people. It still costs me energy, but it no longer stops me.",
	},
	"t-dataquality": {
		"I would look at the numbers and check them again.",
		"First I would ask where the table comes from. Then I would check for duplicates and missing values, because that is a common reason.",
		"First I ask where the export comes from and which period it covers, because two reports often use different dates. Then I look for the usual faults: duplicate rows, empty cells and numbers that are stored as text. After that I compare the total with a second source, for example the cash report of one single day. Last year I found 212 double rows that way. At the end I write a short note about what I corrected, so that others can check it.",
	},
	"t-support": {
		"I would tell the caller to calm down and speak more slowly.",
		"I let the caller finish and then I repeat the problem in my own words. After that I say what I will do.",
		"I let the caller finish and do not interrupt, because people calm down when they feel heard. Then I repeat the problem in my own words and ask if that is right. After that I give a clear next step with a time, for example: I will check with the technician and call you back before three. In the call centre I wrote this sentence on a card for 14 colleagues, and complaints about broken promises became rare.",
	},
}

type demo struct {
	s       *service
	ws      int64
	bank    map[string]Row
	created map[string]int64
}

// run stores a finished interview of the past, evaluated by the same code as a real one.
func (d *demo) run(user int64, sp Spec, ago time.Duration, extra Row, level int, keys ...string) (int64, error) {
	s := d.s
	plan := []Item{}
	secs := 0
	for _, k := range keys {
		it := itemOf(d.bank[k], "A standard question of this kind.")
		plan, secs = append(plan, it), secs+it.Secs
	}
	sp.Minutes = max(sp.Minutes, secs/60)
	id, err := s.store(d.ws, user, sp, plan, "", extra)
	if err != nil {
		return 0, err
	}
	end := time.Now().Add(-ago).Unix()
	used := int64(0)
	for i, q := range s.asked(id) {
		lv := level
		if i%3 == 2 && lv < 2 {
			lv++
		}
		text := demoAnswers[keys[i]][lv]
		u := int64(30 + len(wordsOf(text))*2/3)
		used += u
		if _, err := s.a.DB.Run("UPDATE asked SET status='answered',answer=?,source='typed',used=?,state='queued',asked_at=?,answered_at=? WHERE id=?", text, u, end-900, end-600+int64(i)*60, q.I("id")); err != nil {
			return 0, err
		}
	}
	if _, err := s.a.DB.Run("UPDATE interviews SET status='done',clock=?,started_at=?,finished_at=?,created_at=? WHERE id=?", used, end-used, end, end-used-120, id); err != nil {
		return 0, err
	}
	return id, d.assess(id, end)
}

func (d *demo) assess(id, end int64) error {
	iv, err := d.s.a.DB.One("SELECT * FROM interviews WHERE id=?", id)
	if err != nil {
		return err
	}
	for _, q := range d.s.asked(id) {
		if q.S("status") != "answered" {
			continue
		}
		if err := d.s.assess(context.Background(), Row{"tries": int64(maxTries)}, iv, q); err != nil {
			return err
		}
		if _, err := d.s.a.DB.Insert("jobs", Row{"workspace_id": d.ws, "interview_id": id, "asked_id": q.I("id"), "kind": "judge", "status": "done", "tries": 1, "created_at": end, "done_at": end + 1}); err != nil {
			return err
		}
	}
	d.s.settle(id)
	_, err = d.s.a.DB.Run("UPDATE interviews SET ready_at=? WHERE id=?", end+2, id)
	return err
}

// Seed fills the demo workspace. All people, places and answers are invented.
func Seed(a *platform.App, ws, owner int64) error {
	s := &service{a: a, audio: filepath.Join(a.Cfg.DataDir, "audio"), wake: make(chan struct{}, 1)}
	d := &demo{s: s, ws: ws, bank: map[string]Row{}, created: map[string]int64{}}
	db, now, day := a.DB, platform.Now(), 24*time.Hour
	if _, err := db.Run("UPDATE workspaces SET name='Harbour Street Job Centre' WHERE id=?", ws); err != nil {
		return err
	}
	rs, err := db.All("SELECT * FROM bank WHERE workspace_id=0")
	if err != nil {
		return err
	}
	for _, r := range rs {
		d.bank[r.S("key")] = r
	}
	uid := func(mail string) int64 { return db.Int("SELECT id FROM users WHERE email=?", mail) }
	coach, elena := uid("manager@demo.test"), uid("editor@demo.test")
	people := map[string]int64{"Elena": elena}
	for _, n := range [][2]string{{"Tomas Lindqvist", "tomas"}, {"Amara Nwosu", "amara"}, {"Farid Rahman", "farid"}, {"Julia Brandt", "julia"}, {"Mateo Silva", "mateo"}, {"Priya Menon", "priya"}, {"Sam Whitlock", "sam"}} {
		id, err := a.CreateUser(n[0], n[1]+"@example.com", platform.Token(16), "user")
		if err != nil {
			return err
		}
		if err := a.AddMember(ws, id, "editor"); err != nil {
			return err
		}
		people[n[1]] = id
	}
	// a question pack of the centre
	pack, err := db.Insert("packs", Row{"workspace_id": ws, "name": "Hotel and travel desk", "about": "Written by our coaches for the front desk course.", "created_by": coach, "created_at": now - 40*86400})
	if err != nil {
		return err
	}
	for _, q := range []Row{
		{"kind": "hr", "secs": 90, "competency": "service", "text": "What do you know about working night shifts at a front desk?", "points": toJSON([]Point{{"rest and health", []string{"sleep", "rest", "tired"}}, {"safety", []string{"alone", "safe", "door", "security"}}, {"typical tasks", []string{"check", "report", "breakfast", "late arrival", "close the day"}}}), "follow": "What would you do if a stranger wants to wait inside at three in the morning?", "tip": "Name one task that only the night shift does."},
		{"kind": "behavioural", "secs": 120, "competency": "service", "text": "Tell me about a guest or customer who asked for something impossible.", "points": toJSON([]Point{{"the wish", []string{"wanted", "asked for", "insisted"}}, {"a clear no", []string{"explained", "not possible", "could not", "said no"}}, {"another offer", []string{"instead", "offered", "suggested", "alternative"}}}), "follow": "How did the guest react?", "tip": "The other offer matters more than the no."},
		{"kind": "technical", "secs": 120, "competency": "service", "text": "Two bookings exist for the last free room. Both guests stand in front of you. What do you do?", "points": toJSON([]Point{{"checking the facts", []string{"check", "look", "confirm", "booking number"}}, {"a room elsewhere", []string{"another hotel", "nearby", "other hotel", "partner"}}, {"cost and comfort", []string{"taxi", "pay", "breakfast", "free"}}, {"a note for the team", []string{"note", "manager", "write", "report"}}}), "tip": "Say who you speak to first."},
		{"kind": "choice", "secs": 0, "competency": "service", "text": "A guest calls from the room: the heating does not work. What do you say first?", "options": toJSON([]string{"The technician comes tomorrow.", "I am sorry. I will come up now and have a look, and I bring you a blanket.", "Have you turned the knob?", "You can change the room if you like."}), "correct": 1, "why": "It shows that you act at once and gives something useful for the next minutes."},
	} {
		q["workspace_id"], q["pack_id"], q["created_at"], q["lang"] = ws, pack, now-40*86400, "en"
		if _, err := db.Insert("bank", q); err != nil {
			return err
		}
	}
	if _, err := db.Insert("packs", Row{"workspace_id": ws, "name": "First job after school", "about": "Short questions for young applicants, in preparation.", "created_by": coach, "created_at": now - 6*86400}); err != nil {
		return err
	}
	cv := "Elena Editor\nFront desk assistant, Hotel Seaview (invented), since 2024\n- Bookings, complaints and invoices for 80 rooms\n- Trained 4 new colleagues in the first year\n- Moved the arrivals list to a spreadsheet, which saves 30 minutes a day\nCall centre agent, 2022 to 2024\n- Answered about 60 calls per shift, customer service in English and Spanish\n- Wrote a guide for new colleagues, still used by 14 people\nSkills: spreadsheets, customer service, English, Spanish"
	job := "Booking assistant (m/f/x), invented travel office\n\nYou look after our customers from the first call to the invoice. Your tasks: answer enquiries by phone and email, plan group tours for 20 or more people, keep our booking data clean in Excel and prepare a weekly sales report.\n\nWe expect: experience in customer service, good Excel skills, basic knowledge of data analysis and accounting, friendly and clear communication, reliable planning under deadlines."
	sp := Spec{Role: "Booking assistant", Level: "junior", Lang: "en", Kind: "mixed", Style: "customer", Minutes: 8, Job: job, CV: cv}
	hr := sp
	hr.Kind, hr.Job = "hr", ""
	// Elena's five weeks
	for _, r := range []struct {
		ago   time.Duration
		sp    Spec
		level int
		keys  []string
	}{
		{34 * day, hr, 0, []string{"h-intro", "h-why", "h-weak"}},
		{29 * day, sp, 0, []string{"h-intro", "b-conflict", "b-deadline", "h-strength"}},
		{22 * day, sp, 1, []string{"h-intro", "b-team", "h-why"}},
		{17 * day, sp, 1, []string{"b-mistake", "t-support", "h-strength", "b-conflict"}},
		{9 * day, hr, 1, []string{"h-intro", "h-why", "h-weak"}},
		{4 * day, sp, 2, []string{"b-deadline", "h-strength", "b-conflict"}},
	} {
		if _, err := d.run(elena, r.sp, r.ago, nil, r.level, r.keys...); err != nil {
			return err
		}
	}
	// classes with assignments
	mk := func(name, about string, ago int64, who ...string) (int64, error) {
		k, err := db.Insert("classes", Row{"workspace_id": ws, "name": name, "about": about, "created_by": coach, "created_at": now - ago*86400})
		for _, w := range who {
			if err == nil {
				_, err = db.Insert("class_people", Row{"class_id": k, "user_id": people[w], "created_at": now - ago*86400})
			}
		}
		return k, err
	}
	evening, err := mk("Job start, evening group", "Tuesdays and Thursdays, room 4", 30, "Elena", "tomas", "amara", "farid", "julia", "mateo")
	if err != nil {
		return err
	}
	office, err := mk("Back to the office", "For people who return after a break", 20, "priya", "sam", "julia")
	if err != nil {
		return err
	}
	task := func(class int64, title, kind string, due, made int, note string, pk int64) (int64, error) {
		return db.Insert("assignments", Row{"workspace_id": ws, "class_id": class, "title": title, "note": note, "role": "Customer service", "level": "junior", "lang": "en", "kind": kind, "style": "customer", "minutes": 8, "pack_id": pk, "due": time.Now().AddDate(0, 0, due).Format("2006-01-02"), "created_by": coach, "created_at": now - int64(made)*86400})
	}
	first, err := task(evening, "First round: who are you?", "hr", -12, 20, "Keep each answer under a minute and a half.", 0)
	if err != nil {
		return err
	}
	second, err := task(evening, "Past behaviour", "behavioural", -2, 10, "Think of the four parts: situation, task, action, result.", 0)
	if err != nil {
		return err
	}
	if _, err = task(evening, "At the front desk", "mixed", 5, 1, "Questions from our own pack.", pack); err != nil {
		return err
	}
	back, err := task(office, "Introduce yourself again", "hr", 3, 6, "Say something about the break in one sentence.", 0)
	if err != nil {
		return err
	}
	cust := Spec{Role: "Customer service", Level: "junior", Lang: "en", Kind: "hr", Style: "customer", Minutes: 6}
	past := cust
	past.Kind = "behavioural"
	for _, r := range []struct {
		who   string
		task  int64
		sp    Spec
		ago   time.Duration
		level int
		keys  []string
	}{
		{"Elena", first, cust, 13 * day, 1, []string{"h-intro", "h-why", "h-strength"}},
		{"tomas", first, cust, 14 * day, 0, []string{"h-intro", "h-why", "h-weak"}},
		{"amara", first, cust, 13*day + 5*time.Hour, 2, []string{"h-intro", "h-why", "h-strength"}},
		{"farid", first, cust, 10 * day, 1, []string{"h-intro", "h-strength", "h-weak"}},
		{"julia", first, cust, 15 * day, 1, []string{"h-intro", "h-why", "h-weak"}},
		{"tomas", second, past, 3 * day, 1, []string{"b-customer", "b-deadline"}},
		{"amara", second, past, 4 * day, 2, []string{"b-conflict", "b-mistake"}},
		{"farid", second, past, 3*day + 7*time.Hour, 0, []string{"b-team", "b-customer"}},
		{"julia", second, past, 20 * time.Hour, 1, []string{"b-mistake", "b-team"}},
		{"priya", back, cust, 30 * time.Hour, 1, []string{"h-intro", "h-why"}},
		{"sam", back, cust, 26 * time.Hour, 0, []string{"h-intro", "h-strength"}},
	} {
		if _, err := d.run(people[r.who], r.sp, r.ago, Row{"assignment_id": r.task}, r.level, r.keys...); err != nil {
			return err
		}
	}
	// the interview with a recording, a follow-up and comments
	plan := []Item{itemOf(d.bank["b-customer"], "Typical for the style close to customers."), itemOf(d.bank["b-mistake"], "A standard question of this kind."), itemOf(d.bank["b-team"], "Typical for the style close to customers.")}
	id, err := s.store(ws, elena, past, plan, "", Row{"assignment_id": second})
	if err != nil {
		return err
	}
	qs, end := s.asked(id), now-50*3600
	fill := func(q Row, text, source string, secs, used int64) error {
		_, err := db.Run("UPDATE asked SET status='answered',answer=?,source=?,spoken=?,used=?,state='queued',asked_at=?,answered_at=? WHERE id=?", text, source, secs, used, end-400, end-300, q.I("id"))
		return err
	}
	if err := fill(qs[0], demoAnswers["b-customer"][2], "recorded", demoVoiceSecs, 96); err != nil {
		return err
	}
	if err := fill(qs[1], demoAnswers["b-mistake"][1], "typed", 0, 84); err != nil {
		return err
	}
	if err := fill(qs[2], "So, um, we were six people in the call centre and we always helped each other, you know. We had a board for difficult cases. It was basically a really good team and we did everything together.", "dictated", 0, 71); err != nil {
		return err
	}
	fid, err := db.Insert("asked", Row{"workspace_id": ws, "interview_id": id, "pos": 301, "parent_id": qs[2].I("id"), "text": followText["en"]["own"], "kind": "follow", "competency": "teamwork", "why": "The answer spoke about the team, not about you.", "secs": 60})
	if err != nil {
		return err
	}
	if err := fill(Row{"id": fid}, "I wrote the guide for new colleagues. It had two pages, and I sat next to each of them for an hour a day in the first week.", "typed", 0, 40); err != nil {
		return err
	}
	file := platform.Token(16) + ".webm"
	if err := os.WriteFile(filepath.Join(s.audio, file), demoVoice, 0o600); err != nil {
		return err
	}
	take, err := db.Insert("takes", Row{"workspace_id": ws, "user_id": elena, "interview_id": id, "asked_id": qs[0].I("id"), "file": file, "mime": "audio/webm", "parts": 1, "bytes": len(demoVoice), "secs": demoVoiceSecs, "keep": 30, "delete_at": now + 28*86400, "created_at": end - 380})
	if err != nil {
		return err
	}
	if _, err := db.Run("UPDATE interviews SET status='done',clock=291,started_at=?,finished_at=?,created_at=? WHERE id=?", end-400, end, end-600, id); err != nil {
		return err
	}
	if err := d.assess(id, end); err != nil {
		return err
	}
	for _, m := range []Row{
		{"asked_id": qs[0].I("id"), "take_id": take, "at": 17, "body": "Good that you say sorry first. Leave a short pause here, it gives the sentence weight.", "user_id": coach},
		{"asked_id": qs[0].I("id"), "quote": "Since then I check the arrivals list at six every evening", "body": "This is the best sentence of the answer. Say it a little slower.", "user_id": coach},
		{"asked_id": qs[2].I("id"), "body": "Tell it as in the follow-up: the guide was your idea, so start with that.", "user_id": coach},
		{"asked_id": qs[2].I("id"), "body": "Thank you, I will try it that way tomorrow.", "user_id": elena},
	} {
		m["workspace_id"], m["interview_id"], m["created_at"] = ws, id, now-20*3600
		if _, err := db.Insert("comments", m); err != nil {
			return err
		}
	}
	if _, err := db.Insert("consents", Row{"workspace_id": ws, "user_id": elena, "keep": 30, "version": consentText, "created_at": now - 20*86400}); err != nil {
		return err
	}
	// a live interview that is going on now
	live := cust
	live.Role = "Hotel receptionist"
	lid, err := s.store(ws, elena, live, []Item{itemOf(d.bank["h-intro"], "Opening."), itemOf(d.bank["b-conflict"], "Teamwork."), itemOf(d.bank["h-week"], "Planning."), itemOf(d.bank["h-us"], "Preparation."), itemOf(d.bank["h-start"], "Practical.")}, "", Row{"mode": "live", "status": "running", "coach_id": coach, "follow": 0, "started_at": now - 240, "seen": now})
	if err != nil {
		return err
	}
	lq := s.asked(lid)
	if _, err := db.Run("UPDATE asked SET status='answered',answer=?,source='typed',used=95,state='queued',coach_score=?,coach_note=?,asked_at=?,answered_at=? WHERE id=?", demoAnswers["h-intro"][2], toJSON(map[string]int{"answer": 4, "structure": 4, "detail": 3, "clear": 4}), "Clear and short. Name the hotel’s busiest day next time.", now-230, now-120, lq[0].I("id")); err != nil {
		return err
	}
	if err := s.tx(func(t *sql.Tx) error { return enqueue(t, ws, lid, lq[0].I("id"), "judge") }); err != nil {
		return err
	}
	if _, err := db.Run("UPDATE asked SET status='now',asked_at=?,draft=? WHERE id=?", now-60, "In my last job a colleague wanted to answer every email the same day, and I thought that we should call the urgent ones first. I asked her to sit down with me for ten minutes and", lq[1].I("id")); err != nil {
		return err
	}
	// a planned interview, stories, cards and drills
	bank, err := s.questionsFor(ws, 0)
	if err != nil {
		return err
	}
	next := sp
	next.Minutes, next.Role = 12, "Booking assistant, second round"
	its, note := makePlan(next, bank, map[int64]bool{d.bank["b-customer"].I("id"): true})
	if _, err := s.store(ws, elena, next, its, note, nil); err != nil {
		return err
	}
	for i, st := range []Row{
		{"title": "The double booking in June", "situation": "Hotel, eleven at night, a couple arrived and their room was already taken.", "task": "Find a bed for them although we were full.", "action": "I listened, said sorry, called two hotels in the same street, paid the taxi from the cash box and left a note for my manager.", "result": "They came back for breakfast and thanked us. No double booking for the rest of the summer, because I check the arrivals list at 18:00.", "fits": "service,resilience", "q": "b-customer"},
		{"title": "900 programmes and a broken cutter", "situation": "Print shop, order for a festival, the cutter broke on Wednesday.", "task": "Deliver 900 programmes by Friday noon.", "action": "I called two other shops, split the order, drove the paper over and told the customer on the same day.", "result": "All 900 arrived two hours early.", "fits": "organisation,ownership", "q": "b-deadline"},
		{"title": "A guide for new colleagues", "situation": "Call centre, evening shift with six people. New people were lost in the first weeks.", "task": "Help them to take their own calls sooner.", "action": "I wrote a guide of two pages and sat next to each of them for an hour a day.", "result": "They were quicker on the phone.", "fits": "initiative,teamwork,leadership", "q": "b-idea"},
		{"title": "Speaking in front of people", "situation": "I used to read every word from a paper.", "task": "", "action": "I gave the morning briefing once a week.", "result": "Last month I spoke in front of 25 people.", "fits": "learning", "q": "b-learn"},
	} {
		q := st["q"].(string)
		delete(st, "q")
		st["workspace_id"], st["user_id"], st["created_at"], st["updated_at"] = ws, elena, now-int64(25-i*5)*86400, now-int64(20-i*5)*86400
		sid, err := db.Insert("stories", st)
		if err != nil {
			return err
		}
		if _, err := db.Insert("story_links", Row{"story_id": sid, "bank_id": d.bank[q].I("id")}); err != nil {
			return err
		}
	}
	for _, q := range []string{
		"UPDATE cards SET due=date('now') WHERE id IN(SELECT id FROM cards WHERE user_id=?1 ORDER BY last_score LIMIT 3)",
		"UPDATE cards SET due=date('now','+'||(2+id%9)||' days') WHERE user_id=?1 AND due>date('now')",
		"UPDATE cards SET days=34,reps=4,due=date('now','+21 days') WHERE id=(SELECT id FROM cards WHERE user_id=?1 ORDER BY last_score DESC LIMIT 1)",
	} {
		if _, err := db.Run(q, elena); err != nil {
			return err
		}
	}
	choice, _ := db.All("SELECT id,correct FROM bank WHERE kind='choice' AND workspace_id=0 ORDER BY id")
	for back := 1; back <= 11; back++ {
		if back == 7 {
			continue // a day off
		}
		for i := range drillSize {
			q := choice[(back*3+i)%len(choice)]
			ok := (back+i*2)%4 != 0
			p := q.I("correct")
			if !ok {
				p = (p + 1) % 4
			}
			t := time.Now().AddDate(0, 0, -back)
			if _, err := db.Insert("picks", Row{"workspace_id": ws, "user_id": elena, "day": t.Format("2006-01-02"), "bank_id": q.I("id"), "pick": p, "ok": b2i(ok), "created_at": t.Unix()}); err != nil {
				return err
			}
		}
	}
	if _, err := db.Insert("certificates", Row{"workspace_id": ws, "user_id": people["amara"], "code": platform.Token(10), "name": "Amara Nwosu", "centre": "Harbour Street Job Centre", "minutes": 390, "interviews": 26, "first_day": time.Now().AddDate(0, 0, -75).Format("2006-01-02"), "last_day": time.Now().AddDate(0, 0, -4).Format("2006-01-02"), "issued_by": coach, "created_at": now - 2*86400}); err != nil {
		return err
	}
	if _, err := db.Run("DELETE FROM notifications"); err != nil {
		return err
	}
	for _, n := range []Row{
		{"user_id": elena, "title": "Mahin Manager commented on your answer", "href": at(id), "created_at": now - 20*3600},
		{"user_id": elena, "title": "New interview to practise: At the front desk", "href": "/app/interviews", "created_at": now - 86400},
		{"user_id": coach, "title": "Julia Brandt finished “Past behaviour”", "href": "/app/classes", "created_at": now - 20*3600},
		{"user_id": owner, "title": "Payment received. Your plan is active.", "href": "/app/billing", "created_at": now - 86400},
	} {
		if _, err := db.Insert("notifications", n); err != nil {
			return err
		}
	}
	_, err = db.Run("INSERT INTO usage(workspace_id,metric,month,n) VALUES(?,'interviews',?,?) ON CONFLICT DO UPDATE SET n=excluded.n", ws, month(), 14)
	return err
}
