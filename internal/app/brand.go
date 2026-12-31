// Package app contains the product modules.
package app

import "github.com/imranbru99/interview-practice-app-source-code/internal/platform"

// Brand is the product description used on every page.
var Brand = platform.Brand{
	Name: "Saywell", Tagline: "Mock interview practice with honest feedback",
	Description: "Saywell is a self-hosted interview practice app. Mock interviews from your job post and CV, answered by text or voice, with feedback that points at your own sentences.",
	Repo:        "https://github.com/imranbru99/interview-practice-app-source-code",
	Features: []platform.Feature{
		{Icon: "file", Title: "Questions from your job post", Text: "Paste a job post and a CV, or attach TXT, DOCX or PDF. Each question says why it was chosen, and you can change the plan before you start."},
		{Icon: "mic", Title: "A calm interview room", Text: "One question at a time with a timer. Type, dictate or record. Pause, skip, or have the question read out again. A lost connection does not cost you an answer."},
		{Icon: "list", Title: "Feedback with a place", Text: "Every remark comes with a reason and the sentence it is about. You see which remarks come from fixed rules and which from a language model."},
		{Icon: "book", Title: "A stronger version, nothing invented", Text: "Your own sentences in a better order. Where a fact is missing you get a gap to fill in, never a made-up number."},
		{Icon: "clock", Title: "Weak questions come back", Text: "A question that went badly returns tomorrow, a good one after days or weeks. A drill of five questions takes three minutes."},
		{Icon: "folder", Title: "Your stories in one place", Text: "Keep your own examples with situation, task, action and result, and see which subjects have no story yet."},
		{Icon: "users", Title: "Classes for coaches", Text: "Assign interviews with a due date, comment at a second of the recording or at a sentence, and see who needs help with what."},
		{Icon: "chat", Title: "Live mock interviews", Text: "The coach asks and scores while the candidate answers. Both pages stay in step."},
		{Icon: "shield", Title: "Recordings on your terms", Text: "Nothing is recorded without consent. Everybody chooses how long a recording is kept, can export everything and can erase it."},
	},
	FAQ: []platform.QA{
		{Q: "Do I need a language model or an API key?", A: "No. The question bank, the feedback, the follow-up questions and the practice plan work with built-in rules. The owner of a workspace can connect any OpenAI-compatible model for deeper feedback, with a monthly spending limit."},
		{Q: "How is the score made?", A: "Each answer is read for key points, structure, concrete detail, length, clear wording and, in recordings, speaking pace. Each line has 0 to 4 points and a weight that you can see. The same answer always gets the same result from the rules."},
		{Q: "Does it judge my accent or how I look?", A: "No. There is no video. Accent, voice, face, gender, age and emotions are never judged. Remarks of a connected model about any of these are thrown away."},
		{Q: "Can the rules be wrong?", A: "Yes. They look for words and patterns and do not understand an answer as a person does. An unusual but good answer can score too low. That is why every remark shows its reason."},
		{Q: "Which languages are there?", A: "Questions and rules in English, and a smaller set in Spanish and Bangla. The menus are in English. Coaches can add their own questions in all three."},
		{Q: "Are these real questions of real companies?", A: "No. All questions were written for this project. The styles describe types of organisations, not companies."},
		{Q: "Who can read my practice?", A: "Only you. A coach sees interviews that were assigned, live interviews, and those that you choose to show."},
		{Q: "What does the certificate say?", A: "How many hours somebody practised, and when. It says nothing about ability."},
	},
	Plans: []platform.Plan{
		{Key: "free", Name: "Solo", Blurb: "For one person before an interview.", Limits: map[string]int64{"interviews": 10, "seats": 2}, Perks: []string{"10 interviews a month", "Unlimited drills and weak questions", "2 seats"}},
		{Key: "coach", Name: "Coach", Blurb: "For career coaches and small groups.", Price: 1900, Limits: map[string]int64{"interviews": 200, "seats": 25}, Perks: []string{"200 interviews a month", "Classes, packs and live rooms", "25 seats"}},
		{Key: "centre", Name: "Centre", Blurb: "For training centres and colleges.", Price: 5900, Limits: map[string]int64{"interviews": -1, "seats": -1}, Perks: []string{"Unlimited interviews", "Unlimited seats", "Everything in Coach"}},
	},
	Nav: []platform.NavItem{
		{Href: "/app/interviews", Label: "Interviews", Icon: "mic", Min: "editor"},
		{Href: "/app/practice", Label: "Practice", Icon: "clock", Min: "editor"},
		{Href: "/app/stories", Label: "Stories", Icon: "book", Min: "editor"},
		{Href: "/app/progress", Label: "Progress", Icon: "chart", Min: "editor"},
		{Href: "/app/mocks", Label: "Live rooms", Icon: "chat", Min: "editor"},
		{Href: "/app/certificates", Label: "Certificates", Icon: "check", Min: "editor"},
		{Href: "/app/my-data", Label: "My data", Icon: "shield", Min: "editor"},
		{Href: "/app/classes", Label: "Classes", Icon: "users", Min: "viewer", Not: "editor"},
		{Href: "/app/packs", Label: "Question packs", Icon: "folder", Min: "manager"},
		{Href: "/app/centre", Label: "Centre settings", Icon: "gear", Min: "owner"},
	},
	Metrics: map[string]string{"interviews": "interviews"},
	Roles:   map[string]string{"owner": "Owner", "manager": "Coach", "editor": "Candidate", "viewer": "Viewer"},
	RoleInfo: []platform.QA{
		{Q: "Owner", A: "Runs the centre: everything a coach can do, plus billing, the model connection, the spending limit, how long recordings are kept, and erasing a person's data."},
		{Q: "Coach", A: "Classes, assignments, question packs, live rooms, comments and invitations. Reads assigned and live interviews and those a candidate chose to show, not private practice."},
		{Q: "Candidate", A: "Own practice only: interviews, weak questions, stories, progress and certificates. Sees no other candidate."},
		{Q: "Viewer", A: "Class reports only: who finished what and with which score. No answers and no recordings."},
	},
	Privacy: []platform.QA{
		{Q: "Recordings", A: "A recording starts only after the person agreed to it. It is stored on this server for the time the person chose, up to the limit of the centre, and is then deleted. Consent can be taken back at any time, which deletes all recordings at once."},
		{Q: "Speech recognition in the browser", A: "Dictation uses the speech recognition of the browser. Some browsers send the sound to their maker for this. The page says so before it starts. Recording without dictation does not do this."},
		{Q: "Language model", A: "If the owner of a workspace connects a model, answers, the job post and the CV of an interview are sent to that service to write feedback. A connected transcription service receives the recordings."},
		{Q: "What is not judged", A: "Accent, voice, face, gender, age and emotions are not analysed."},
		{Q: "Export and erase", A: "Under My data a person can download everything, recordings included, and erase it. An owner can erase the data of somebody who left."},
	},
	Post: platform.Post{Title: "Three examples are enough for most interviews", Summary: "Prepare a few stories well instead of forty answers badly.",
		Body: "Most people prepare for an interview by reading long lists of questions. A better use of the evening is to write down three things that really happened to you: a problem you solved, a mistake you repaired, and something you did together with others.\n\nFor each one, note where it was, what you had to do, what you did yourself, and what changed. Look for one number. How many people waited? How many hours did it save?\n\nThen say each story aloud in under two minutes. You will notice that the first version is too long at the beginning and too short at the end. Cut the background, and say the result in one sentence.\n\nMany questions about past behaviour fit one of these three stories. In Saywell, the story bank shows you which subjects are still open."},
	About:     []string{"Saywell is for people who have an interview next week, and for those who help them prepare. It lets you practise aloud, shows you the exact sentence that was weak, and asks the same question again when you have had time to think.", "It is honest about what software can judge. Fixed rules can count, compare and find a missing result. They cannot tell whether you are the right person for a job, and they do not pretend to."},
	DocsIntro: "Read class reports, assign interviews, fill question packs and evaluate an answer from your own software.",
}
