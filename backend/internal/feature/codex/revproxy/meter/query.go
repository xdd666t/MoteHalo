package meter

import (
	"database/sql"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

type Filter struct {
	Outcome, Model, AccountID, ClientID, Search, BeforeID string
	From, To, Before, MinLatency                          int64
	MissOnly                                              bool
	Limit                                                 int
}
type Page struct {
	Items   []RequestLogRecord `json:"items"`
	Total   int                `json:"total"`
	HasMore bool               `json:"hasMore"`
}

func (f Filter) where() (string, []any) {
	clause := " WHERE 1"
	var args []any
	for k, v := range map[string]string{"outcome": f.Outcome, "account": f.AccountID, "client": f.ClientID, "model": f.Model} {
		if v == "" || v == "all" {
			continue
		}
		if k == "outcome" && v == "failed" {
			clause += " AND outcome NOT IN ('ok','canceled')"
			continue
		}
		clause += " AND " + k + "=?"
		args = append(args, v)
	}
	for k, v := range map[string]int64{"ts>=": f.From, "ts<": f.To, "latency>=": f.MinLatency} {
		if v > 0 {
			clause += " AND " + k + "?"
			args = append(args, v)
		}
	}
	if f.MissOnly {
		clause += " AND hit=0"
	}
	if q := strings.TrimSpace(f.Search); q != "" {
		clause += " AND (instr(lower(id),?)>0 OR instr(lower(model),?)>0 OR instr(lower(account),?)>0 OR instr(lower(json_extract(CAST(data AS TEXT), '$.accountLabel')),?)>0)"
		q = strings.ToLower(q)
		args = append(args, q, q, q, q)
	}
	return clause, args
}

func (l *Log) Query(f Filter) (Page, error) {
	p := Page{Items: []RequestLogRecord{}}
	if err := l.Prune(time.Now()); err != nil {
		return p, err
	}
	db, err := l.open()
	if err != nil {
		return p, err
	}
	clause, args := f.where()
	if f.Before == 0 {
		if err = db.QueryRow("SELECT count(*) FROM requests"+clause, args...).Scan(&p.Total); err != nil {
			return p, err
		}
	} else {
		clause += " AND (ts,id)<(?,?)"
		args = append(args, f.Before, f.BeforeID)
	}
	if f.Limit <= 0 || f.Limit > 500 {
		f.Limit = 80
	}
	rows, err := db.Query("SELECT data FROM requests"+clause+" ORDER BY ts DESC,id DESC LIMIT ?", append(args, f.Limit+1)...)
	if err != nil {
		return p, err
	}
	defer rows.Close()
	for rows.Next() {
		if len(p.Items) == f.Limit {
			p.HasMore = true
			break
		}
		var data []byte
		var r RequestLogRecord
		if err = rows.Scan(&data); err != nil {
			return p, err
		}
		if err = json.Unmarshal(data, &r); err != nil {
			return p, err
		}
		p.Items = append(p.Items, r)
	}
	return p, rows.Err()
}

type Totals struct {
	N        int64   `json:"n"`
	Errors   int64   `json:"errors"`
	Canceled int64   `json:"canceled"`
	Tokens   int64   `json:"tokens"`
	Input    int64   `json:"input"`
	Cached   int64   `json:"cached"`
	Output   int64   `json:"output"`
	Latency  int64   `json:"latency"`
	Cost     float64 `json:"cost"`
	Saved    float64 `json:"saved"`
	Last     int64   `json:"last"`
	P50      int64   `json:"p50"`
	P95      int64   `json:"p95"`
	TotalP50 int64   `json:"totalP50"`
	TotalP95 int64   `json:"totalP95"`
}

type Report struct {
	Total    Totals             `json:"total"`
	Today    Totals             `json:"today"`
	Series   map[int64]*Totals  `json:"series"`
	Models   map[string]*Totals `json:"models"`
	Accounts map[string]*Totals `json:"accounts"`
	Clients  map[string]*Totals `json:"clients"`
	Outcomes map[string]*Totals `json:"outcomes"`
	Since    int64              `json:"since"`
	Bytes    int64              `json:"bytes"`
	Step     int64              `json:"step"`
}

func addTo[K comparable](m map[K]*Totals, k K, v Totals) {
	if m[k] == nil {
		m[k] = &Totals{}
	}
	m[k].add(v)
}
func (t *Totals) add(v Totals) {
	t.N += v.N
	t.Errors += v.Errors
	t.Canceled += v.Canceled
	t.Tokens += v.Tokens
	t.Input += v.Input
	t.Cached += v.Cached
	t.Output += v.Output
	t.Cost += v.Cost
	t.Saved += v.Saved
	t.Latency += v.Latency
	t.Last = max(t.Last, v.Last)
}

func (l *Log) Report(f Filter, summary bool) (Report, error) {
	r := Report{Series: map[int64]*Totals{}, Models: map[string]*Totals{}, Accounts: map[string]*Totals{}, Clients: map[string]*Totals{}, Outcomes: map[string]*Totals{}}
	if err := l.Prune(time.Now()); err != nil {
		return r, err
	}
	db, err := l.open()
	if err != nil {
		return r, err
	}
	for _, suffix := range []string{"", "-wal", "-shm"} {
		if stat, e := os.Stat(filepath.Join(l.root, "usage.sqlite"+suffix)); e == nil {
			r.Bytes += stat.Size()
		}
	}
	if err = db.QueryRow("SELECT coalesce(min(ts),0) FROM buckets WHERE grain=1440 AND n>0").Scan(&r.Since); err != nil {
		return r, err
	}
	if f.To == 0 {
		f.To = time.Now().UnixMilli() + 1
	}
	span := f.To - f.From
	grain := int64(1)
	switch {
	case summary || span > 30*86400000:
		grain = 1440
	case span > 86400000 || f.From < time.Now().AddDate(0, 0, -30).UnixMilli():
		grain = 60
	}
	r.Step = grain * 60000
	if grain == 1440 {
		f.From = dayStart(f.From)
	} else {
		f.From -= f.From % r.Step
	}
	if grain == 1 && span > 3*3600000 {
		r.Step = 15 * 60000
	}
	if grain == 60 && span > 7*86400000 {
		r.Step = 86400000
	}
	clause, args := f.where()
	rows, err := db.Query(`SELECT ts,outcome,client,account,model,n,input,cached,output,tokens,cost,latency,saved,last
 FROM buckets`+clause+" AND grain=? AND n>0", append(args, grain)...)
	if err != nil {
		return r, err
	}
	err = r.collect(rows, dayStart(time.Now().UnixMilli()))
	rows.Close()
	if err == nil && !summary && grain != 1440 {
		err = r.percentiles(db, f)
	}
	return r, err
}
func (r *Report) bucket(ts int64) int64 {
	if r.Step == 86400000 {
		return dayStart(ts)
	}
	return ts / r.Step * r.Step
}

func (r *Report) collect(rows *sql.Rows, today int64) error {
	for rows.Next() {
		var ts int64
		var outcome, client, account, model string
		var v Totals
		if err := rows.Scan(&ts, &outcome, &client, &account, &model, &v.N, &v.Input, &v.Cached, &v.Output, &v.Tokens, &v.Cost, &v.Latency, &v.Saved, &v.Last); err != nil {
			return err
		}
		if outcome == "canceled" {
			v.Canceled = v.N
		} else if outcome != "ok" {
			v.Errors = v.N
		}
		r.Total.add(v)
		if ts >= today {
			r.Today.add(v)
		}
		addTo(r.Series, r.bucket(ts), v)
		addTo(r.Models, model, v)
		addTo(r.Accounts, account, v)
		addTo(r.Clients, client, v)
		addTo(r.Outcomes, outcome, v)
	}
	return rows.Err()
}

type samples struct{ first, total []int64 }

func percentile(values []int64, p int) int64 {
	if len(values) == 0 {
		return 0
	}
	return values[(len(values)*p+99)/100-1]
}

func (r *Report) percentiles(db *sql.DB, f Filter) error {
	clause, args := f.where()
	rows, err := db.Query("SELECT ts,account,ttft,latency FROM requests"+clause+" AND outcome='ok'", args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	groups := map[*Totals]*samples{}
	for rows.Next() {
		var ts, first, total int64
		var account string
		if err = rows.Scan(&ts, &account, &first, &total); err != nil {
			return err
		}
		for _, t := range []*Totals{&r.Total, r.Series[r.bucket(ts)], r.Accounts[account]} {
			if t == nil {
				continue
			}
			if groups[t] == nil {
				groups[t] = &samples{}
			}
			s := groups[t]
			if first > 0 {
				s.first = append(s.first, first)
			}
			if total > 0 {
				s.total = append(s.total, total)
			}
		}
	}
	for t, s := range groups {
		slices.Sort(s.first)
		slices.Sort(s.total)
		t.P50, t.P95 = percentile(s.first, 50), percentile(s.first, 95)
		t.TotalP50, t.TotalP95 = percentile(s.total, 50), percentile(s.total, 95)
	}
	return rows.Err()
}
