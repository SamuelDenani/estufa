package api

import (
	"net"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"

	"github.com/SamuelDenani/estufa/server/core/internal/notify"
)

// LoginHeader is set by the HTTPS entrance of the tailnet on every request it
// forwards, in place of whatever the client sent. It means nothing on a port
// that can be reached without going through that entrance, and other containers
// reach every port of this one, so behind the homelab the panel listens on a
// socket that only the entrance has.
const LoginHeader = "Tailscale-User-Login"

// Guard decides who sees the panel.
type Guard struct {
	// Login is the one tailnet login allowed. Empty refuses everyone.
	Login string
	// Hosts are the names the panel answers to, besides *.ts.net and the
	// loopback. Another name is a page that pointed its own DNS here.
	Hosts []string
}

// refuse says why a request may not pass, or "" when it may.
func (g Guard) refuse(r *http.Request) string {
	if !g.hostAllowed(r.Host) {
		return "this name is not served here"
	}
	logins := r.Header.Values(LoginHeader)
	if g.Login == "" || len(logins) != 1 || logins[0] != g.Login {
		return "sign in to the tailnet with the allowed login"
	}
	// The entrance adds the login to every request of the browser, also to the
	// ones another site makes it send.
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		if phoneButton(r) {
			return ""
		}
		if !sameHost(r.Header.Get("Origin"), r.Host) {
			return "writes come from the panel itself"
		}
		return ""
	}
	switch r.Header.Get("Sec-Fetch-Site") {
	case "", "none", "same-origin":
		return ""
	}
	// A link from another page may open the panel, never read its data.
	if r.Header.Get("Sec-Fetch-Mode") == "navigate" && !strings.HasPrefix(r.URL.Path, "/api/") {
		return ""
	}
	return "requests from another page are refused"
}

var buttonPath = regexp.MustCompile(`^/api/requests/[0-9]+/(done|dismiss)$`)

// phoneButton is a write from the ntfy app, which is no browser and sends no
// Origin. A browser always sends one, so no page passes for it. It only gets
// past the origin check: the handler still wants the one-time token.
func phoneButton(r *http.Request) bool {
	return r.Method == http.MethodPost && buttonPath.MatchString(r.URL.Path) &&
		len(r.Header.Values("Origin")) == 0 && r.Header.Get(notify.ActionTokenHeader) != ""
}

func (g Guard) hostAllowed(host string) bool {
	name := strings.ToLower(hostname(host))
	if name == "localhost" || strings.HasSuffix(name, ".ts.net") {
		return true
	}
	if ip := net.ParseIP(name); ip != nil {
		return ip.IsLoopback()
	}
	return slices.Contains(g.Hosts, name)
}

func hostname(host string) string {
	u := url.URL{Host: host}
	return u.Hostname()
}

// sameHost compares the page that sent a write with the host it was sent to.
// A proxy may spell out the default port, which a browser never does.
func sameHost(origin, host string) bool {
	u, err := url.Parse(origin)
	if err != nil || u.Host == "" {
		return false
	}
	bare := func(h string) string {
		return strings.TrimSuffix(strings.TrimSuffix(strings.ToLower(h), ":443"), ":80")
	}
	return bare(u.Host) == bare(host)
}

// Wrap lets only the allowed login through.
func (g Guard) Wrap(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if reason := g.refuse(r); reason != "" {
			w.Header().Set("Cache-Control", "no-store")
			writeError(w, http.StatusForbidden, reason)
			return
		}
		next.ServeHTTP(w, r)
	})
}
