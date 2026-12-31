<p align="center"><img src="web/static/icon.svg" width="88" height="88" alt="Saywell icon"></p>
<h1 align="center">Saywell: interview practice app source code in Go</h1>
<p align="center">A self-hosted mock interview app for job seekers, career coaches and training centres. Paste a job post and a CV, answer by text or voice, and see which sentence worked and why.</p>
<p align="center"><img src="docs/screenshots/report.jpg" alt="Mock interview report with a score, marked sentences, points for each line and a recording"></p>

## What it does

Saywell plans a practice interview from a job post and a CV, asks one question at a time, and gives feedback that points at your own sentences. Weak questions come back on later days until they are good.

It works without any language model. A question bank and a rule-based evaluator are part of the program. A workspace may connect an OpenAI-compatible model or transcription service, and each remark then says whether it comes from the rules or from the model.

There is no camera. Accent, voice, face, gender, age and emotions are not judged, and the report says so.

## Screenshots

| Today | Interview plan |
|---|---|
| ![Dashboard of a mock interview app with the weakest question and the daily drill](docs/screenshots/dashboard.jpg) | ![Editable interview question plan made from a job post and a CV](docs/screenshots/interview-plan.jpg) |
| **Interview room** | **Practice with spaced repetition** |
| ![Interview room with timer, question and voice recording](docs/screenshots/interview-room.jpg) | ![Daily interview drill and weak questions that are due](docs/screenshots/practice.jpg) |
| **Story bank** | **Progress** |
| ![STAR story bank for behavioural interview questions](docs/screenshots/stories.jpg) | ![Progress charts of interview scores and minutes per week](docs/screenshots/progress.jpg) |
| **Class report** | **Live mock interview** |
| ![Class report for a career coach with scores and overdue work](docs/screenshots/class-report.jpg) | ![Live mock interview room where the coach asks and scores](docs/screenshots/live-room.jpg) |
| **Home page** | **On a phone** |
| ![Home page of the interview practice app](docs/screenshots/home.jpg) | <img src="docs/screenshots/mobile-report.jpg" width="280" alt="Interview feedback on a phone"> |

## How a practice interview works

1. **Plan.** Enter the job and paste or attach the job post and the CV (TXT, DOCX or PDF, read by Go code in this project). Choose type, level, language, length and a style of organisation. Each question names its reason, for example "The job asks for SQL. Your CV does not mention it." Questions can be moved, reworded, removed or added.
2. **Answer.** One question at a time with a timer. Type, dictate with the speech recognition of the browser, or record. Pause, skip, or have the question read aloud. Text and recordings are sent in small pieces, so a lost connection does not lose the answer.
3. **Follow-up.** When an answer has no result, no own part or no detail, the next question asks for it.
4. **Report.** Points from 0 to 4 for each line of a rubric, with a reason and the exact sentence. A stronger version is built from your own sentences, and missing facts stay visible as gaps. One next exercise.
5. **Repeat.** A question under 65 points becomes a card. It returns after one day, and each good answer makes the pause longer.

The rules check whether the key points of the question are covered, the four STAR parts, numbers and names, "I" against "we", length, filler words, repeated words, and the pace of spoken answers. Word lists exist for English, Spanish and Bengali.

When a model is connected, its answer must be valid JSON, each quote must be found in the real answer, and a stronger version with a number or a name that is neither in the answer nor in the CV is thrown away. What fails the check is replaced by the rules.

## Modules

| Module | What is in it |
|---|---|
| Interviews | Behavioural, technical, HR, language speaking test, visa or scholarship, or a mix |
| Question bank | 123 questions in the database: open questions with rubrics and follow-ups, multiple choice, code reading |
| Practice | Daily drill of 5 questions, spaced repetition of weak questions, days in a row |
| Stories | Examples in the STAR form, linked to questions, shown beside a fitting question in the room |
| Progress | Score of each interview, average of each rubric line, minutes per week |
| Classes | Assigned interviews with due dates and reminders, class report, CSV export |
| Comments | At a sentence or at a time in the recording |
| Question packs | Own questions with key points, CSV import and export |
| Live rooms | The coach asks and scores while the candidate writes |
| Certificates | Hours of practice with a link to check them, and no statement about ability |
| My data | Consent, retention, ZIP export, erasure |
| Centre settings | Longest retention, model connections, monthly budget, evaluation queue, cost log |

## Roles

| Role | Can do |
|---|---|
| Owner | Everything a coach can do, billing, centre settings, erasing a person's practice |
| Coach | Classes, assignments, packs, live rooms. Reads assigned and live interviews and those a candidate chose to show |
| Candidate | Own practice only |
| Viewer | Class reports only, no answers and no recordings |

Private practice stays private, also for the owner of the workspace. The same checks protect pages, audio files, CSV files and the API.

## Public pages and business features

Home page, features, pricing, documentation, blog, status page, contact form, private report links that can be switched off, and certificate checks. Workspaces with invitations and seat limits, plans with monthly interview limits, invoices, bank transfer or Stripe Checkout, support tickets, activity log, API keys and an administration area.

## Real-time features

The live room, the evaluation queue, class reports and notifications update through server-sent events. Evaluation jobs are stored in the database. A job that was running when the server stopped starts again.

## API

Create a key under API keys in the workspace. The rules can be used on their own:

```bash
curl -X POST http://localhost:8080/api/v1/evaluate \
  -H "Authorization: Bearer $API_KEY" \
  -d '{"question": "Tell me about a mistake at work.", "kind": "behavioural",
       "points": ["repairing it = fixed | corrected | apolog"],
       "answer": "Last year I sent 40 letters to the wrong list. I called everybody the same day and corrected the list."}'
```

More calls for class reports, assignments, packs and interviews are described on the `/docs` page.

## Quick start

Go 1.27 or newer is needed. There is no other service to install.

```bash
git clone https://github.com/imranbru99/interview-practice-app-source-code.git
cd interview-practice-app-source-code
go run . -demo
```

Open http://localhost:8080. All demo people, places and answers are invented, and the demo recording is a computer voice. The password of every demo account is `demo-pass-2026`.

| Account | Role |
|---|---|
| owner@demo.test | Owner |
| manager@demo.test | Coach |
| editor@demo.test | Candidate |
| viewer@demo.test | Viewer |
| admin@demo.test | Administration |

## Production

```bash
cp .env.example .env   # set BASE_URL, ADMIN_EMAIL, ADMIN_PASSWORD and the mail server
docker compose up -d
```

Without Docker, run `go build -o saywell .` and start the program with the same variables. Put a reverse proxy with HTTPS in front of it, set `TRUST_PROXY=true`, and switch off response buffering for `/app/live` and `/app/mock/`. Browsers allow the microphone only on HTTPS or localhost. The folder in `DATA_DIR` holds the SQLite database, the recordings and the secret key: back it up as a whole.

A model or a transcription service is connected in the workspace under Centre settings, with prices and a monthly limit. Keys are stored encrypted.

## Technology and folders

Go, SQLite without cgo, HTML templates, plain CSS and JavaScript. No frontend build and no runtime dependency on another server.

```
main.go               start of the server
internal/app          interviews, evaluator, question bank, practice, classes, live room
internal/model        client for OpenAI-compatible services
internal/platform     accounts, workspaces, billing, API keys, administration
web/templates         pages
web/static            styles, scripts, icon
docs/screenshots      pictures of this page
```

## Tests

```bash
go test ./...
```

The tests cover the evaluator, the file readers with a PDF from a real browser, the question plan, spaced repetition, the check of model answers, budgets under simultaneous requests, jobs after a restart, roles and workspace isolation, recordings and their deletion, the live room, export and erasure. They open the pages with the real templates.

## Known limits

- The rules look for words and forms. They cannot tell whether a technical answer is correct, and an unusual but good answer can get too few points.
- The word lists for Spanish and Bengali are shorter than the English one, and the bank has only a few questions in these languages. The interface is in English.
- The PDF reader handles text of ordinary exported files. Scanned pages, encrypted files and rare font encodings are not read.
- Dictation depends on the browser, and some browsers send the sound to their maker. It was not tested with a real voice.
- Recording was tested in Chrome with an artificial microphone, not in Safari or Firefox and not on a phone.
- The live room carries text and points, not sound or video.
- The model and transcription connections were tested with a local test server, not with a real provider.
- Docker, Stripe payments and delivery through a live mail server were not tested.
- The server is made for one process with one SQLite database.

## License

MIT, see [LICENSE](LICENSE).

## 🤝 Let's Connect & Collaborate

I am open to **Senior Remote Full-Stack Roles**, **AI Platform Architecture Contracts**, and **Enterprise Technical Advisory**.

- **Timezone:** UTC+6 (Dhaka / Rangpur, Bangladesh) — Flexible overlap with US, UK, and European business hours.
- **Delivery Mode:** Async-ready, Slack, Discord, Jira, GitHub, and production-first accountability.

| Channel | Address / Handle | Quick Action |
| --- | --- | --- |
| 🌐 **Primary Portfolio** | [imrandev.bd](https://imrandev.bd) | [Visit Site ↗](https://imrandev.bd) |
| 📝 **Contact Page** | [imrandev.bd/contact](https://imrandev.bd/contact) | [Start a Project ↗](https://imrandev.bd/contact) |
| 📦 **Packagist Packages** | [packagist.org/packages/imrandevbd/](https://packagist.org/packages/imrandevbd/) | [View Packages ↗](https://packagist.org/packages/imrandevbd/) |
| 💼 **LinkedIn Profile** | [linkedin.com/in/imranbru99](https://www.linkedin.com/in/imranbru99) | [Connect ↗](https://www.linkedin.com/in/imranbru99) |
| 🐙 **GitHub Profile** | [github.com/imranbru99](https://github.com/imranbru99) | [Follow ↗](https://github.com/imranbru99) |
| 💬 **WhatsApp Direct** | +880 1576-918420 | [Chat Now ↗](https://wa.me/8801576918420) |
| 📧 **Direct Email** | me@imrandev.bd | [Send Email ↗](mailto:me@imrandev.bd) |
| 🐦 **X (Twitter)** | [@imrandev_bd](https://x.com/imrandev_bd) | [Follow ↗](https://x.com/imrandev_bd) |
| 📺 **YouTube Tech** | [@ImranDevBD](https://www.youtube.com/@ImranDevBD) | [Subscribe ↗](https://www.youtube.com/@ImranDevBD) |
