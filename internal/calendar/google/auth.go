package google

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"runtime"
	"time"

	"golang.org/x/oauth2"
	"golang.org/x/oauth2/google"
	calendar "google.golang.org/api/calendar/v3"
	"google.golang.org/api/option"
)

const (
	// OAuth2 scopes for Google Calendar API (read-only)
	scope = calendar.CalendarReadonlyScope
)

var (
	// endpoint is the OAuth endpoint; tests point it at a local server.
	endpoint = google.Endpoint

	oauth2Config *oauth2.Config
)

// OAuthConfig returns the OAuth2 configuration for Google Calendar.
func OAuthConfig(clientID, clientSecret, redirectURL string) *oauth2.Config {
	// Create a new config each time (redirectURL may vary)
	oauth2Config = &oauth2.Config{
		ClientID:     clientID,
		ClientSecret: clientSecret,
		RedirectURL:  redirectURL, // Will be set in Authenticate if empty
		Scopes:       []string{scope},
		Endpoint:     endpoint,
	}

	return oauth2Config
}

// newState returns an unguessable OAuth state value.
func newState() (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("failed to generate state: %w", err)
	}
	return hex.EncodeToString(b), nil
}

// callbackHandler handles the OAuth redirect. It sends exactly one result to
// codeChan or errChan; later requests are answered but not reported.
func callbackHandler(state string, codeChan chan<- string, errChan chan<- error) http.Handler {
	fail := func(err error) {
		select {
		case errChan <- err:
		default:
		}
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/callback" {
			http.NotFound(w, r)
			return
		}
		q := r.URL.Query()

		if subtle.ConstantTimeCompare([]byte(q.Get("state")), []byte(state)) != 1 {
			http.Error(w, "Invalid state parameter", http.StatusBadRequest)
			fail(fmt.Errorf("sign-in response didn't match this request (invalid state); please run `avail auth` again"))
			return
		}

		if e := q.Get("error"); e != "" {
			http.Error(w, "Sign-in was not completed. You can close this window.", http.StatusForbidden)
			if e == "access_denied" {
				fail(fmt.Errorf("access was denied, so avail can't read your calendar; run `avail auth` again and approve the request"))
			} else {
				fail(fmt.Errorf("Google reported a sign-in error: %s", e))
			}
			return
		}

		code := q.Get("code")
		if code == "" {
			http.Error(w, "Missing authorization code", http.StatusBadRequest)
			fail(fmt.Errorf("Google didn't send an authorization code; please try again"))
			return
		}

		w.Header().Set("Content-Type", "text/html")
		w.WriteHeader(http.StatusOK)
		fmt.Fprint(w, `<html><body><h1>Authentication successful!</h1><p>You can close this window and return to the terminal.</p></body></html>`)

		select {
		case codeChan <- code:
		default:
		}
	})
}

// Authenticate performs OAuth2 authentication flow using a local callback server.
// Progress text goes to stderr so stdout stays clean.
func Authenticate(ctx context.Context, config *oauth2.Config) (*oauth2.Token, error) {
	// Listen on the loopback interface only, on a free port.
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, fmt.Errorf("failed to start local server: %w", err)
	}
	defer listener.Close()

	port := listener.Addr().(*net.TCPAddr).Port
	config.RedirectURL = fmt.Sprintf("http://127.0.0.1:%d/callback", port)

	state, err := newState()
	if err != nil {
		return nil, err
	}
	authURL := config.AuthCodeURL(state, oauth2.AccessTypeOffline, oauth2.ApprovalForce)

	codeChan := make(chan string, 1)
	errChan := make(chan error, 1)

	server := &http.Server{
		Handler:      callbackHandler(state, codeChan, errChan),
		ReadTimeout:  5 * time.Second,
		WriteTimeout: 5 * time.Second,
	}
	go func() {
		if err := server.Serve(listener); err != nil && err != http.ErrServerClosed {
			select {
			case errChan <- fmt.Errorf("server error: %w", err):
			default:
			}
		}
	}()
	defer func() {
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		server.Shutdown(shutdownCtx)
	}()

	fmt.Fprintln(os.Stderr, "Opening your browser to sign in to Google...")
	_ = openBrowser(authURL)
	// Always show the link: the browser may not open (SSH, containers, etc.).
	fmt.Fprintf(os.Stderr, "If it doesn't open, visit this URL:\n%s\n\n", authURL)

	select {
	case code := <-codeChan:
		token, err := config.Exchange(ctx, code)
		if err != nil {
			return nil, fmt.Errorf("failed to exchange code for token: %w", err)
		}
		fmt.Fprintln(os.Stderr, "✓ Authentication successful!")
		return token, nil
	case err := <-errChan:
		return nil, err
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-time.After(5 * time.Minute):
		return nil, fmt.Errorf("authentication timeout - please try again")
	}
}

// openBrowser opens the specified URL in the default browser.
func openBrowser(url string) error {
	var cmd string
	var args []string

	switch runtime.GOOS {
	case "windows":
		cmd = "cmd"
		args = []string{"/c", "start"}
	case "darwin":
		cmd = "open"
	default: // "linux", "freebsd", "openbsd", "netbsd"
		cmd = "xdg-open"
	}
	args = append(args, url)

	return exec.Command(cmd, args...).Start()
}

// TokenFromJSON converts a JSON token string to an oauth2.Token. It accepts both
// plain tokens and the format written by StoredCredentialsToJSON.
func TokenFromJSON(jsonToken string) (*oauth2.Token, error) {
	token := &oauth2.Token{}
	if err := json.Unmarshal([]byte(jsonToken), token); err != nil {
		return nil, fmt.Errorf("failed to unmarshal token: %w", err)
	}
	return token, nil
}

// TokenToJSON converts an oauth2.Token to a JSON string.
func TokenToJSON(token *oauth2.Token) (string, error) {
	data, err := json.Marshal(token)
	if err != nil {
		return "", fmt.Errorf("failed to marshal token: %w", err)
	}
	return string(data), nil
}

// clientCredentials are the OAuth client values saved next to the token, so that
// refreshing works without the environment variables.
type clientCredentials struct {
	ClientID     string `json:"client_id,omitempty"`
	ClientSecret string `json:"client_secret,omitempty"`
}

// StoredCredentialsToJSON serialises a token together with the OAuth client
// credentials used to obtain it. The result is still readable by TokenFromJSON.
func StoredCredentialsToJSON(token *oauth2.Token, clientID, clientSecret string) (string, error) {
	data, err := json.Marshal(token)
	if err != nil {
		return "", fmt.Errorf("failed to marshal token: %w", err)
	}
	var fields map[string]any
	if err := json.Unmarshal(data, &fields); err != nil {
		return "", err
	}
	fields["client_id"] = clientID
	fields["client_secret"] = clientSecret
	data, err = json.Marshal(fields)
	if err != nil {
		return "", fmt.Errorf("failed to marshal token: %w", err)
	}
	return string(data), nil
}

// StoredCredentialsFromJSON reads a keyring entry in either the old plain-token
// format or the new one. The client fields are empty for old entries.
func StoredCredentialsFromJSON(stored string) (*oauth2.Token, clientCredentials, error) {
	token, err := TokenFromJSON(stored)
	if err != nil {
		return nil, clientCredentials{}, err
	}
	var creds clientCredentials
	_ = json.Unmarshal([]byte(stored), &creds)
	return token, creds, nil
}

// RefreshToken refreshes an OAuth2 token if it has expired.
func RefreshToken(ctx context.Context, config *oauth2.Config, token *oauth2.Token) (*oauth2.Token, error) {
	if token.Valid() {
		return token, nil
	}

	newToken, err := config.TokenSource(ctx, token).Token()
	if err != nil {
		return nil, fmt.Errorf("failed to refresh token: %w", err)
	}

	return newToken, nil
}

// NewCalendarService creates a Google Calendar service from a token. The config
// must carry the client credentials so that expired tokens can be refreshed.
func NewCalendarService(ctx context.Context, config *oauth2.Config, token *oauth2.Token, opts ...option.ClientOption) (*calendar.Service, error) {
	client := config.Client(ctx, token)
	opts = append([]option.ClientOption{option.WithHTTPClient(client)}, opts...)
	service, err := calendar.NewService(ctx, opts...)
	if err != nil {
		return nil, fmt.Errorf("failed to create calendar service: %w", err)
	}

	return service, nil
}
