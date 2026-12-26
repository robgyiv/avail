package google

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/robgyiv/avail/internal/config"
	"github.com/zalando/go-keyring"
	"golang.org/x/oauth2"
	"google.golang.org/api/option"
)

func TestStoredCredentials_RoundTripAndOldFormat(t *testing.T) {
	tok := &oauth2.Token{AccessToken: "a", RefreshToken: "r", Expiry: time.Now().Add(time.Hour)}
	s, err := StoredCredentialsToJSON(tok, "id", "secret")
	if err != nil {
		t.Fatal(err)
	}
	got, creds, err := StoredCredentialsFromJSON(s)
	if err != nil || got.RefreshToken != "r" || creds.ClientID != "id" || creds.ClientSecret != "secret" {
		t.Fatalf("got %+v %+v %v", got, creds, err)
	}
	if plain, err := TokenFromJSON(s); err != nil || plain.AccessToken != "a" {
		t.Errorf("TokenFromJSON must read new format: %v", err)
	}
	old, _ := TokenToJSON(tok)
	got, creds, err = StoredCredentialsFromJSON(old)
	if err != nil || got.AccessToken != "a" || creds.ClientID != "" {
		t.Fatalf("old format: %+v %+v %v", got, creds, err)
	}
}

func TestLoadToken_NoToken(t *testing.T) {
	keyring.MockInit()
	err := NewProvider().LoadToken(context.Background())
	if err == nil || !strings.Contains(err.Error(), "avail auth") {
		t.Errorf("want avail auth hint, got %v", err)
	}
}

func TestLoadToken_RefreshUsesSavedClientCredentials(t *testing.T) {
	keyring.MockInit()
	t.Setenv("GOOGLE_CLIENT_ID", "")
	t.Setenv("GOOGLE_CLIENT_SECRET", "")

	var gotID, gotSecret string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.ParseForm()
		gotID, gotSecret = r.Form.Get("client_id"), r.Form.Get("client_secret")
		if u, p, ok := r.BasicAuth(); ok {
			gotID, _ = url.QueryUnescape(u)
			gotSecret, _ = url.QueryUnescape(p)
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{"access_token": "new", "token_type": "Bearer", "expires_in": 3600})
	}))
	defer srv.Close()
	old := endpoint
	endpoint = oauth2.Endpoint{TokenURL: srv.URL, AuthStyle: oauth2.AuthStyleInParams}
	defer func() { endpoint = old }()

	expired := &oauth2.Token{AccessToken: "old", RefreshToken: "r", Expiry: time.Now().Add(-time.Hour)}
	stored, _ := StoredCredentialsToJSON(expired, "saved-id", "saved-secret")
	if err := config.StoreToken(stored); err != nil {
		t.Fatal(err)
	}

	p := NewProvider()
	if err := p.LoadToken(context.Background()); err != nil {
		t.Fatal(err)
	}
	if gotID != "saved-id" || gotSecret != "saved-secret" {
		t.Errorf("refresh sent client %q/%q", gotID, gotSecret)
	}
	if !p.IsAuthenticated() {
		t.Error("expected authenticated after refresh")
	}
}

func TestLoadToken_ExpiredWithoutClientCredentials(t *testing.T) {
	keyring.MockInit()
	t.Setenv("GOOGLE_CLIENT_ID", "")
	t.Setenv("GOOGLE_CLIENT_SECRET", "")
	old, _ := TokenToJSON(&oauth2.Token{AccessToken: "o", RefreshToken: "r", Expiry: time.Now().Add(-time.Hour)})
	config.StoreToken(old)
	err := NewProvider().LoadToken(context.Background())
	if err == nil || !strings.Contains(err.Error(), "avail auth") {
		t.Errorf("want avail auth hint, got %v", err)
	}
}

func eventsServer(t *testing.T, pages []string) (*httptest.Server, *[]string) {
	var tokens []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		pt := r.URL.Query().Get("pageToken")
		tokens = append(tokens, pt)
		idx := 0
		if pt == "p2" {
			idx = 1
		}
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(pages[idx]))
	}))
	t.Cleanup(srv.Close)
	return srv, &tokens
}

func providerFor(srv *httptest.Server) *Provider {
	p := NewProvider()
	p.apiOptions = []option.ClientOption{option.WithEndpoint(srv.URL)}
	svc, _ := NewCalendarService(context.Background(), &oauth2.Config{}, &oauth2.Token{AccessToken: "x", Expiry: time.Now().Add(time.Hour)}, p.apiOptions...)
	p.client = svc
	return p
}

func TestListEvents_PaginatesAndFilters(t *testing.T) {
	page1 := `{"nextPageToken":"p2","items":[
	 {"summary":"A","start":{"dateTime":"2026-03-10T10:00:00Z"},"end":{"dateTime":"2026-03-10T11:00:00Z"}},
	 {"summary":"Transparent","transparency":"transparent","start":{"dateTime":"2026-03-10T12:00:00Z"},"end":{"dateTime":"2026-03-10T13:00:00Z"}}]}`
	page2 := `{"items":[
	 {"summary":"B","start":{"dateTime":"2026-03-11T10:00:00Z"},"end":{"dateTime":"2026-03-11T11:00:00Z"}},
	 {"summary":"Declined","attendees":[{"self":true,"responseStatus":"declined"}],"start":{"dateTime":"2026-03-11T12:00:00Z"},"end":{"dateTime":"2026-03-11T13:00:00Z"}},
	 {"summary":"Accepted","attendees":[{"self":true,"responseStatus":"accepted"}],"start":{"dateTime":"2026-03-11T14:00:00Z"},"end":{"dateTime":"2026-03-11T15:00:00Z"}},
	 {"summary":"AllDay","start":{"date":"2026-03-12"},"end":{"date":"2026-03-13"}}]}`
	srv, tokens := eventsServer(t, []string{page1, page2})
	events, err := providerFor(srv).ListEvents(context.Background(), time.Now(), time.Now().Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	var titles []string
	for _, e := range events {
		titles = append(titles, e.Title)
	}
	if strings.Join(titles, ",") != "A,B,Accepted" {
		t.Errorf("titles = %v", titles)
	}
	if len(*tokens) != 2 || (*tokens)[1] != "p2" {
		t.Errorf("page tokens requested: %v", *tokens)
	}
}

func TestListEvents_BadTimeIsError(t *testing.T) {
	page := `{"items":[{"summary":"Bad","start":{"dateTime":"garbage"},"end":{"dateTime":"2026-03-10T11:00:00Z"}}]}`
	srv, _ := eventsServer(t, []string{page})
	if _, err := providerFor(srv).ListEvents(context.Background(), time.Now(), time.Now().Add(time.Hour)); err == nil {
		t.Error("unparseable event time must be an error")
	}
}

func TestCallbackHandler(t *testing.T) {
	run := func(query string) (string, error) {
		codes, errs := make(chan string, 1), make(chan error, 1)
		h := callbackHandler("good-state", codes, errs)
		h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/callback?"+query, nil))
		select {
		case c := <-codes:
			return c, nil
		case e := <-errs:
			return "", e
		default:
			return "", nil
		}
	}
	if c, err := run("state=good-state&code=abc"); c != "abc" || err != nil {
		t.Errorf("success: %q %v", c, err)
	}
	if _, err := run("state=good-state-x&code=abc"); err == nil {
		t.Error("state must match exactly")
	}
	if _, err := run("code=abc"); err == nil {
		t.Error("missing state must fail")
	}
	_, err := run("state=good-state&error=access_denied")
	if err == nil || !strings.Contains(err.Error(), "denied") {
		t.Errorf("access_denied: %v", err)
	}
}

func TestNewState_Unique(t *testing.T) {
	a, _ := newState()
	b, _ := newState()
	if len(a) < 32 || a == b {
		t.Errorf("states %q %q", a, b)
	}
}
