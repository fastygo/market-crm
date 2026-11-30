package crm

import (
	"context"
	"encoding/csv"
	"io"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"
)

// The store reads the host tables of fastygo/market by name: orders,
// order_items, entitlements, downloads, consents, users, price_freezes,
// price_freeze_items, products, plus its own mail_events.

// Item is a product with its sales counters.
type Item struct {
	ID, Slug, Title       string
	Orders, Paid, Freezes int
}

// Mail is one journal row.
type Mail struct {
	ID, To, Topic, Subject, Channel, Provider, Status, MessageID, Response string
	RefType, RefID                                                         string
	At                                                                     time.Time
}

// Sale is one order line of an item (or of a customer).
type Sale struct {
	OrderID, Number, Email, Status, Product, Title, License string
	Total                                                   int64
	Currency                                                string
	Created, PaidAt                                         time.Time
	Licensed                                                bool
	Downloads                                               int
	LastDownload                                            time.Time
	Marketing                                               bool
	Mails                                                   []Mail
}

// Paid reports whether the order is paid.
func (s Sale) Paid() bool { return s.Status == "paid" || s.Status == "fulfilled" }

// Freeze is a price freeze of an email.
type Freeze struct {
	ID, Email, Status, Product, Title string
	Price                             int64
	Currency                          string
	Marketing                         bool
	Created, Confirmed, Used          time.Time
}

// Event is one timeline entry of a customer.
type Event struct {
	At         time.Time
	Kind, Text string // kind: order, paid, download, freeze, freeze_confirmed, mail
	Status     string // mail: queued, sent, failed
}

// Customer is the card of one email.
type Customer struct {
	Email     string
	Marketing bool
	Sales     []Sale
	Freezes   []Freeze
	Mails     []Mail
	Timeline  []Event
}

// Filter narrows the sales list.
type Filter struct {
	Product string // product id; "" all
	State   string // "", "paid", "unpaid", "not_downloaded"
	Consent bool   // only buyers with marketing consent
	Limit   int
}

// Filter states.
const (
	StatePaid          = "paid"
	StateUnpaid        = "unpaid"
	StateNotDownloaded = "not_downloaded"
)

// Store reads the CRM data.
type Store struct{ App core.App }

func pbTime(s string) time.Time {
	for _, l := range []string{"2006-01-02 15:04:05.000Z", "2006-01-02 15:04:05Z", time.RFC3339} {
		if t, err := time.Parse(l, s); err == nil {
			return t
		}
	}
	return time.Time{}
}

// Items lists products with orders or freezes, most orders first.
func (s Store) Items(ctx context.Context) ([]Item, error) {
	var rows []Item
	err := s.App.DB().NewQuery(`SELECT p.id AS id, p.slug AS slug, p.title AS title,
		(SELECT COUNT(DISTINCT i.` + "`order`" + `) FROM order_items i WHERE i.product = p.id) AS orders,
		(SELECT COUNT(DISTINCT i.` + "`order`" + `) FROM order_items i JOIN orders o ON o.id = i.` + "`order`" + `
			WHERE i.product = p.id AND o.status IN ('paid', 'fulfilled')) AS paid,
		(SELECT COUNT(*) FROM price_freeze_items fi JOIN price_freezes f ON f.id = fi.freeze
			WHERE fi.product = p.id AND f.status IN ('active', 'used')) AS freezes
		FROM products p ORDER BY orders DESC, freezes DESC, p.title LIMIT 500`).WithContext(ctx).All(&rows)
	out := rows[:0]
	for _, r := range rows {
		if r.Orders > 0 || r.Freezes > 0 {
			out = append(out, r)
		}
	}
	return out, err
}

type saleRow struct {
	OrderID   string `db:"order_id"`
	Number    string `db:"number"`
	Email     string `db:"email"`
	Status    string `db:"status"`
	Product   string `db:"product"`
	Title     string `db:"title"`
	License   string `db:"license"`
	Total     int64  `db:"total"`
	Currency  string `db:"currency"`
	Created   string `db:"created"`
	PaidAt    string `db:"paid_at"`
	Licensed  int    `db:"licensed"`
	Downloads int    `db:"downloads"`
	LastDl    string `db:"last_dl"`
	Marketing int    `db:"marketing"`
}

const saleSelect = `SELECT o.id AS order_id, o.number AS number, LOWER(COALESCE(o.buyer_email, '')) AS email, o.status AS status,
	i.product AS product, i.title_snapshot AS title, i.license_type AS license, i.line_minor AS total, i.currency AS currency,
	o.created AS created, COALESCE(o.paid_at, '') AS paid_at,
	(SELECT COUNT(*) FROM entitlements e WHERE e.order_item = i.id AND e.status = 'active') AS licensed,
	(SELECT COUNT(*) FROM downloads d JOIN entitlements e ON e.id = d.entitlement WHERE e.order_item = i.id) AS downloads,
	COALESCE((SELECT MAX(d.at) FROM downloads d JOIN entitlements e ON e.id = d.entitlement WHERE e.order_item = i.id), '') AS last_dl,
	(EXISTS (SELECT 1 FROM consents c WHERE c.document = 'marketing' AND LOWER(c.email) = LOWER(o.buyer_email))
	 OR EXISTS (SELECT 1 FROM price_freezes f WHERE f.marketing_consent = TRUE AND f.email = LOWER(o.buyer_email))) AS marketing
	FROM order_items i JOIN orders o ON o.id = i.` + "`order`"

func (r saleRow) sale() Sale {
	return Sale{OrderID: r.OrderID, Number: r.Number, Email: r.Email, Status: r.Status, Product: r.Product, Title: r.Title,
		License: r.License, Total: r.Total, Currency: r.Currency, Created: pbTime(r.Created), PaidAt: pbTime(r.PaidAt),
		Licensed: r.Licensed > 0, Downloads: r.Downloads, LastDownload: pbTime(r.LastDl), Marketing: r.Marketing > 0}
}

// Sales lists order lines by the filter, newest first, with their mails.
func (s Store) Sales(ctx context.Context, f Filter) ([]Sale, error) {
	where, p := []string{"1 = 1"}, dbx.Params{}
	if f.Product != "" {
		where, p["p"] = append(where, "i.product = {:p}"), f.Product
	}
	switch f.State {
	case StatePaid:
		where = append(where, "o.status IN ('paid', 'fulfilled')")
	case StateUnpaid:
		where = append(where, "o.status NOT IN ('paid', 'fulfilled')")
	case StateNotDownloaded:
		where = append(where, "o.status IN ('paid', 'fulfilled')",
			"NOT EXISTS (SELECT 1 FROM downloads d JOIN entitlements e ON e.id = d.entitlement WHERE e.order_item = i.id)")
	}
	limit := f.Limit
	if limit <= 0 || limit > 5000 {
		limit = 1000
	}
	q := `SELECT * FROM (` + saleSelect + ` WHERE ` + strings.Join(where, " AND ") + `) WHERE 1 = 1`
	if f.Consent {
		q += ` AND marketing`
	}
	q += ` ORDER BY created DESC LIMIT ` + strconv.Itoa(limit)
	var rows []saleRow
	if err := s.App.DB().NewQuery(q).WithContext(ctx).Bind(p).All(&rows); err != nil {
		return nil, err
	}
	out := make([]Sale, 0, len(rows))
	ids := []string{}
	for _, r := range rows {
		out = append(out, r.sale())
		ids = append(ids, r.OrderID)
	}
	mails, err := s.mailsFor(ctx, "order", ids)
	for i := range out {
		out[i].Mails = mails[out[i].OrderID]
	}
	return out, err
}

type mailRow struct {
	ID        string `db:"id"`
	To        string `db:"to"`
	Topic     string `db:"topic"`
	Subject   string `db:"subject"`
	Channel   string `db:"channel"`
	Provider  string `db:"provider"`
	Status    string `db:"status"`
	MessageID string `db:"message_id"`
	Response  string `db:"response"`
	RefType   string `db:"ref_type"`
	RefID     string `db:"ref_id"`
	Created   string `db:"created"`
}

func (r mailRow) mail() Mail {
	return Mail{ID: r.ID, To: r.To, Topic: r.Topic, Subject: r.Subject, Channel: r.Channel, Provider: r.Provider, Status: r.Status,
		MessageID: r.MessageID, Response: r.Response, RefType: r.RefType, RefID: r.RefID, At: pbTime(r.Created)}
}

const mailSelect = "SELECT id, `to`, topic, subject, channel, provider, status, message_id, response, ref_type, ref_id, created FROM mail_events"

func (s Store) mailsFor(ctx context.Context, refType string, ids []string) (map[string][]Mail, error) {
	out := map[string][]Mail{}
	if len(ids) == 0 {
		return out, nil
	}
	p := dbx.Params{"t": refType}
	ph := make([]string, 0, len(ids))
	for i, id := range ids {
		k := "r" + strconv.Itoa(i)
		p[k] = id
		ph = append(ph, "{:"+k+"}")
	}
	var rows []mailRow
	err := s.App.DB().NewQuery(mailSelect + ` WHERE ref_type = {:t} AND ref_id IN (` + strings.Join(ph, ",") + `) ORDER BY created`).
		WithContext(ctx).Bind(p).All(&rows)
	for _, r := range rows {
		out[r.RefID] = append(out[r.RefID], r.mail())
	}
	return out, err
}

// Freezes lists the freezes of a product ("" all) or of an email.
func (s Store) Freezes(ctx context.Context, product, email string) ([]Freeze, error) {
	where, p := []string{"f.status != 'pending'"}, dbx.Params{}
	if product != "" {
		where, p["p"] = append(where, "fi.product = {:p}"), product
	}
	if email != "" {
		where, p["e"] = append(where, "f.email = {:e}"), strings.ToLower(email)
	}
	var rows []struct {
		ID        string `db:"id"`
		Email     string `db:"email"`
		Status    string `db:"status"`
		Product   string `db:"product"`
		Title     string `db:"title"`
		Price     int64  `db:"price_minor"`
		Currency  string `db:"currency"`
		Marketing bool   `db:"marketing_consent"`
		Created   string `db:"created"`
		Confirmed string `db:"confirmed_at"`
		Used      string `db:"used_at"`
	}
	err := s.App.DB().NewQuery(`SELECT f.id, f.email, f.status, fi.product, COALESCE(pr.title, '') AS title, fi.price_minor, fi.currency,
		f.marketing_consent, f.created, COALESCE(f.confirmed_at, '') AS confirmed_at, COALESCE(f.used_at, '') AS used_at
		FROM price_freezes f JOIN price_freeze_items fi ON fi.freeze = f.id LEFT JOIN products pr ON pr.id = fi.product
		WHERE ` + strings.Join(where, " AND ") + ` ORDER BY f.created DESC LIMIT 1000`).WithContext(ctx).Bind(p).All(&rows)
	out := make([]Freeze, 0, len(rows))
	for _, r := range rows {
		out = append(out, Freeze{ID: r.ID, Email: r.Email, Status: r.Status, Product: r.Product, Title: r.Title, Price: r.Price,
			Currency: r.Currency, Marketing: r.Marketing, Created: pbTime(r.Created), Confirmed: pbTime(r.Confirmed), Used: pbTime(r.Used)})
	}
	return out, err
}

// Customer builds the card of one email.
func (s Store) Customer(ctx context.Context, email string) (Customer, error) {
	email = strings.ToLower(strings.TrimSpace(email))
	c := Customer{Email: email}
	var rows []saleRow
	if err := s.App.DB().NewQuery(`SELECT * FROM (` + saleSelect + `) WHERE email = {:e} ORDER BY created DESC LIMIT 500`).
		WithContext(ctx).Bind(dbx.Params{"e": email}).All(&rows); err != nil {
		return c, err
	}
	for _, r := range rows {
		sl := r.sale()
		c.Sales = append(c.Sales, sl)
		c.Marketing = c.Marketing || sl.Marketing
		c.Timeline = append(c.Timeline, Event{At: sl.Created, Kind: "order", Text: sl.Number + " " + sl.Title})
		if !sl.PaidAt.IsZero() {
			c.Timeline = append(c.Timeline, Event{At: sl.PaidAt, Kind: "paid", Text: sl.Number})
		}
	}
	var dls []struct {
		At    string `db:"at"`
		Title string `db:"title"`
	}
	_ = s.App.DB().NewQuery(`SELECT d.at, i.title_snapshot AS title FROM downloads d JOIN entitlements e ON e.id = d.entitlement
		JOIN order_items i ON i.id = e.order_item JOIN orders o ON o.id = i.` + "`order`" + `
		WHERE LOWER(o.buyer_email) = {:e} ORDER BY d.at DESC LIMIT 200`).WithContext(ctx).Bind(dbx.Params{"e": email}).All(&dls)
	for _, d := range dls {
		c.Timeline = append(c.Timeline, Event{At: pbTime(d.At), Kind: "download", Text: d.Title})
	}
	fs, err := s.Freezes(ctx, "", email)
	if err != nil {
		return c, err
	}
	c.Freezes = fs
	for _, f := range fs {
		c.Marketing = c.Marketing || f.Marketing
		c.Timeline = append(c.Timeline, Event{At: f.Created, Kind: "freeze", Text: f.Title})
		if !f.Confirmed.IsZero() {
			c.Timeline = append(c.Timeline, Event{At: f.Confirmed, Kind: "freeze_confirmed", Text: f.Title})
		}
	}
	var mrows []mailRow
	if err := s.App.DB().NewQuery(mailSelect + " WHERE `to` = {:e} ORDER BY created DESC LIMIT 500").
		WithContext(ctx).Bind(dbx.Params{"e": email}).All(&mrows); err != nil {
		return c, err
	}
	for _, r := range mrows {
		m := r.mail()
		c.Mails = append(c.Mails, m)
		c.Timeline = append(c.Timeline, Event{At: m.At, Kind: "mail", Text: or(m.Subject, m.Topic), Status: m.Status})
	}
	n := 0
	_ = s.App.DB().NewQuery(`SELECT COUNT(*) FROM consents WHERE document = 'marketing' AND LOWER(email) = {:e}`).
		Bind(dbx.Params{"e": email}).Row(&n)
	c.Marketing = c.Marketing || n > 0
	sort.SliceStable(c.Timeline, func(i, j int) bool { return c.Timeline[i].At.After(c.Timeline[j].At) })
	return c, nil
}

// CSVHeader is the first CSV row.
var CSVHeader = []string{"order", "email", "status", "item", "license", "total_minor", "currency", "created_utc", "paid_utc",
	"licensed", "downloads", "marketing"}

// WriteCSV writes sales as UTF-8 CSV with a BOM (spreadsheet apps).
func WriteCSV(w io.Writer, sales []Sale) error {
	if _, err := io.WriteString(w, "\ufeff"); err != nil {
		return err
	}
	cw := csv.NewWriter(w)
	if err := cw.Write(CSVHeader); err != nil {
		return err
	}
	ts := func(t time.Time) string {
		if t.IsZero() {
			return ""
		}
		return t.UTC().Format(time.RFC3339)
	}
	for _, s := range sales {
		if err := cw.Write([]string{s.Number, safeCell(s.Email), s.Status, safeCell(s.Title), s.License, strconv.FormatInt(s.Total, 10),
			s.Currency, ts(s.Created), ts(s.PaidAt), strconv.FormatBool(s.Licensed), strconv.Itoa(s.Downloads),
			strconv.FormatBool(s.Marketing)}); err != nil {
			return err
		}
	}
	cw.Flush()
	return cw.Error()
}

// safeCell stops spreadsheet formula injection.
func safeCell(s string) string {
	if s != "" && strings.ContainsRune("=+-@\t\r", rune(s[0])) {
		return "'" + s
	}
	return s
}
