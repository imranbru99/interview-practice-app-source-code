package app

import (
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/imranbru99/interview-practice-app-source-code/internal/platform"
)

// cents reads an amount of dollars, for example 0.15, as hundredths.
func cents(v string) (int64, bool) {
	if v == "" {
		return 0, true
	}
	x, err := strconv.ParseFloat(v, 64)
	if err != nil || math.IsNaN(x) || x < 0 || x > 100000 {
		return 0, false
	}
	return int64(math.Round(x * 100)), true
}

func dollars(c int64) string { return strconv.FormatFloat(float64(c)/100, 'f', 2, 64) }

// micro writes millionths of a dollar with as many digits as needed.
func micro(n int64) string {
	if n > 0 && n < 10000 {
		return "$" + strconv.FormatFloat(float64(n)/1e6, 'f', 4, 64)
	}
	return platform.Money((n + 5000) / 10000)
}

func (s *service) centreRoutes() {
	a := s.a
	a.Member("GET /app/centre", "owner", func(c *ctx) error {
		set := s.centre(c.WSID())
		used := a.DB.Int("SELECT micros FROM spend_month WHERE workspace_id=? AND month=?", c.WSID(), month())
		log, err := a.DB.All("SELECT * FROM spend WHERE workspace_id=? ORDER BY id DESC LIMIT 12", c.WSID())
		if err != nil {
			return err
		}
		for _, r := range log {
			r["cost"] = micro(r.I("micros"))
		}
		jobs, _ := a.DB.All("SELECT j.id,j.kind,j.status,j.tries,j.note,j.created_at,j.done_at,u.name AS person FROM jobs j JOIN interviews i ON i.id=j.interview_id JOIN users u ON u.id=i.user_id WHERE j.workspace_id=? ORDER BY j.status IN('queued','running') DESC,j.id DESC LIMIT 12", c.WSID())
		people, _ := a.DB.All(`SELECT u.id,u.name,m.role,COUNT(i.id) AS n,(SELECT COUNT(*) FROM takes t WHERE t.user_id=u.id AND t.workspace_id=?1 AND t.gone=0) AS audio FROM users u LEFT JOIN members m ON m.user_id=u.id AND m.workspace_id=?1 JOIN interviews i ON i.user_id=u.id AND i.workspace_id=?1 GROUP BY u.id ORDER BY m.role IS NULL DESC,u.name`, c.WSID())
		return c.Render("centre", Row{"Title": "Centre settings", "Set": set, "In": dollars(set.I("price_in")), "Out": dollars(set.I("price_out")), "Hear": dollars(set.I("hear_price")), "Budget": dollars(set.I("budget")), "Used": micro(used), "Share": min(100, used/max(1, set.I("budget")*100)), "HasKey": c.WS.S("llm_key") != "", "HasHearKey": set.S("hear_key") != "", "Ready": s.model(c.WSID()).Ready(), "EarReady": s.ear(c.WSID()).Ready(), "Log": log, "Jobs": jobs, "People": people,
			"Waiting": a.DB.Int("SELECT COUNT(*) FROM jobs WHERE workspace_id=? AND status IN('queued','running')", c.WSID())})
	})
	a.Member("POST /app/centre", "owner", func(c *ctx) error {
		days := num(c.F("audio_days"))
		if !slices.Contains([]int64{0, 7, 30, 90}, days) {
			return oops("Choose how long recordings are kept.")
		}
		p := map[string]int64{}
		for _, k := range []string{"price_in", "price_out", "hear_price", "budget"} {
			v, ok := cents(c.F(k))
			if !ok {
				return oops("Enter prices and the budget as amounts, for example 0.15.")
			}
			p[k] = v
		}
		set := s.centre(c.WSID())
		place := func(field, old, sealed, keyField, clear string) (string, string, error) {
			b := strings.TrimRight(c.F(field), "/")
			if b != "" && !strings.HasPrefix(b, "https://") && !strings.HasPrefix(b, "http://") {
				return "", "", oops("An address must start with http:// or https://.")
			}
			if b != old || c.F(clear) == "1" {
				sealed = "" // a stored key is never sent to another address
			}
			if v := c.F(keyField); v != "" {
				sealed = a.Seal(v)
			}
			return b, sealed, nil
		}
		base, key, err := place("llm_base", c.WS.S("llm_base"), c.WS.S("llm_key"), "llm_key", "llm_clear")
		if err != nil {
			return err
		}
		ear, earKey, err := place("hear_base", set.S("hear_base"), set.S("hear_key"), "hear_key", "hear_clear")
		if err != nil {
			return err
		}
		if _, err := a.DB.Run("UPDATE workspaces SET llm_base=?,llm_model=?,llm_key=? WHERE id=?", base, cut(120, c.F("llm_model")), key, c.WSID()); err != nil {
			return err
		}
		if _, err := a.DB.Run(`INSERT INTO centre(workspace_id,audio_days,use_model,price_in,price_out,free_model,budget,hear_base,hear_model,hear_key,hear_price) VALUES(?,?,?,?,?,?,?,?,?,?,?) ON CONFLICT(workspace_id) DO UPDATE SET audio_days=excluded.audio_days,use_model=excluded.use_model,price_in=excluded.price_in,price_out=excluded.price_out,free_model=excluded.free_model,budget=excluded.budget,hear_base=excluded.hear_base,hear_model=excluded.hear_model,hear_key=excluded.hear_key,hear_price=excluded.hear_price`,
			c.WSID(), days, b2i(c.F("use_model") == "1"), p["price_in"], p["price_out"], b2i(c.F("free_model") == "1"), p["budget"], ear, cut(120, c.F("hear_model")), earKey, p["hear_price"]); err != nil {
			return err
		}
		// a shorter period also counts for what is already stored
		if _, err := a.DB.Run("UPDATE takes SET keep=MIN(keep,?1),delete_at=MIN(delete_at,created_at+MAX(2,?1)*86400) WHERE workspace_id=?2 AND gone=0", days, c.WSID()); err != nil {
			return err
		}
		c.Audit("centre.settings", "recordings "+strconv.FormatInt(days, 10)+" days, budget "+dollars(p["budget"]))
		msg := "Settings saved."
		if base != "" && c.F("use_model") == "1" && !s.model(c.WSID()).Ready() {
			msg = "Saved. The model stays off until its name and both prices are set, because the budget cannot be kept without them."
		}
		return c.Go("/app/centre", msg)
	})
	a.Member("POST /app/centre/erase", "owner", func(c *ctx) error {
		id := num(c.F("person"))
		if c.F("word") != "ERASE" {
			return oops("Type ERASE to confirm.")
		}
		if err := s.eraseUser(c.WSID(), id); err != nil {
			return err
		}
		c.Audit("data.erase", "practice data of user "+strconv.FormatInt(id, 10))
		return c.Go("/app/centre", "The practice data of this person is deleted.")
	})
}
