package crm_test

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/a-h/templ"

	crm "github.com/fastygo/market-crm"
)

// textUI renders components as plain text lines for the tests.
type textUI struct{}

func line(s string) templ.Component {
	return templ.ComponentFunc(func(_ context.Context, w io.Writer) error { _, err := io.WriteString(w, s+"\n"); return err })
}

func (textUI) Page(_ *http.Request, title string, meta []string, body templ.Component) templ.Component {
	return templ.ComponentFunc(func(ctx context.Context, w io.Writer) error {
		_ = line("PAGE "+title+" | "+strings.Join(meta, ", ")).Render(ctx, w)
		return body.Render(ctx, w)
	})
}
func (textUI) Panel(title, lead string, body templ.Component) templ.Component {
	return templ.ComponentFunc(func(ctx context.Context, w io.Writer) error {
		_ = line("PANEL "+title).Render(ctx, w)
		return body.Render(ctx, w)
	})
}
func (textUI) Tabs(_, current string, tabs []crm.Tab) templ.Component {
	s := "TABS " + current
	for _, t := range tabs {
		s += " [" + t.Label + " " + t.Href + "]"
	}
	return line(s)
}
func (textUI) Table(head []string, rows [][]crm.Cell, empty string) templ.Component {
	s := "TABLE " + strings.Join(head, ",")
	if len(rows) == 0 {
		s += "\n" + empty
	}
	for _, r := range rows {
		s += "\nROW"
		for _, c := range r {
			s += " | " + c.Text
			if c.Href != "" {
				s += " <" + c.Href + ">"
			}
		}
	}
	return line(s)
}
func (textUI) Actions(items []crm.Action) templ.Component {
	s := "ACTIONS"
	for _, a := range items {
		s += " [" + a.Label + " " + a.Href + "]"
	}
	return line(s)
}
func (textUI) Copy(title, _, value, _ string) templ.Component {
	return line("COPY " + title + " " + value)
}

func TestRoutesGuardFiltersCustomerCSV(t *testing.T) {
	app := hostApp(t)
	viewer := crm.Viewer{}
	signed := false
	cfg := &crm.Config{Path: "/editor/sales", Roles: []string{"chief_editor"}, UI: textUI{},
		Viewer: func(*http.Request) (crm.Viewer, bool) { return viewer, signed }}
	mux := http.NewServeMux()
	crm.Mount(mux, app, cfg)
	get := func(path string) (int, string, http.Header) {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest("GET", path, nil))
		return rec.Code, rec.Body.String(), rec.Header()
	}
	if code, _, _ := get("/editor/sales"); code != http.StatusSeeOther {
		t.Fatalf("guest %d", code)
	}
	signed, viewer = true, crm.Viewer{Roles: []string{"editor"}}
	if code, body, _ := get("/editor/sales"); code != http.StatusForbidden || !strings.Contains(body, "PAGE crm.denied_title") || !strings.Contains(body, "/account") {
		t.Fatalf("editor %d %s", code, body)
	}
	viewer = crm.Viewer{Roles: []string{"chief_editor"}}
	code, body, hdr := get("/editor/sales")
	if code != 200 || !strings.Contains(body, "PAGE crm.sales.title") || !strings.Contains(body, "| Kit </editor/sales?item=p1>") ||
		hdr.Get("Cache-Control") != "no-store" || !strings.HasPrefix(hdr.Get("Content-Type"), "text/html") {
		t.Fatalf("sales %d %s", code, body)
	}
	_, body, _ = get("/editor/sales?item=p1&state=paid")
	if !strings.Contains(body, "M-1") || strings.Contains(body, "M-2") || !strings.Contains(body, "PANEL crm.sales.freezes") || !strings.Contains(body, "bob@example.com") {
		t.Fatalf("item paid %s", body)
	}
	_, body, _ = get("/editor/sales/customer?email=ann@example.com")
	if !strings.Contains(body, "PAGE ann@example.com") || !strings.Contains(body, "mailto:ann@example.com?subject=") || !strings.Contains(body, "COPY") {
		t.Fatalf("customer %s", body)
	}
	if code, _, _ := get("/editor/sales/customer?email=x"); code != http.StatusSeeOther {
		t.Fatal("bad email")
	}
	code, body, hdr = get("/editor/sales/export.csv?state=unpaid")
	if code != 200 || !strings.HasPrefix(hdr.Get("Content-Type"), "text/csv") || !strings.Contains(body, "M-2") || strings.Contains(body, "M-1") {
		t.Fatalf("csv %d %s", code, body)
	}
	viewer = crm.Viewer{Super: true}
	if code, _, _ := get("/editor/sales"); code != 200 {
		t.Fatal("superuser")
	}
	if len(cfg.Patterns()) != 3 {
		t.Fatal("patterns")
	}
}
