package identityhttp

import (
	"encoding/json"
	"io"
	"mime"
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
	"strings"

	"github.com/celikbros/kapsora/internal/platform/httpx"
)

// decodeLoginRequest keeps the representation and origin rules local to login.
func (h *Handler) decodeLoginRequest(w http.ResponseWriter, r *http.Request) (loginRequest, bool) {
	contentTypes := r.Header.Values("Content-Type")
	if len(contentTypes) != 1 {
		loginProblem(w, r, http.StatusUnsupportedMediaType, "UNSUPPORTED_MEDIA_TYPE", "Desteklenmeyen içerik türü", "identity/unsupported-media-type")
		return loginRequest{}, false
	}
	media, params, err := mime.ParseMediaType(contentTypes[0])
	if err != nil || media != "application/json" || len(params) > 1 {
		loginProblem(w, r, http.StatusUnsupportedMediaType, "UNSUPPORTED_MEDIA_TYPE", "Desteklenmeyen içerik türü", "identity/unsupported-media-type")
		return loginRequest{}, false
	}
	// JSON is UTF-8 on this endpoint; accept the conventional explicit charset.
	for name, value := range params {
		if name != "charset" || !strings.EqualFold(value, "utf-8") {
			loginProblem(w, r, http.StatusUnsupportedMediaType, "UNSUPPORTED_MEDIA_TYPE", "Desteklenmeyen içerik türü", "identity/unsupported-media-type")
			return loginRequest{}, false
		}
	}
	if !loginOriginAllowed(r, h.cookies.Secure) {
		loginProblem(w, r, http.StatusForbidden, "LOGIN_ORIGIN_REJECTED", "Giriş kaynağı reddedildi", "identity/login-origin-rejected")
		return loginRequest{}, false
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxAuthBodyBytes))
	dec.DisallowUnknownFields()
	var in *loginWireRequest
	if err := dec.Decode(&in); err != nil || in == nil || in.Username == nil || in.Password == nil {
		invalidLoginBody(w, r)
		return loginRequest{}, false
	}
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		invalidLoginBody(w, r)
		return loginRequest{}, false
	}
	return loginRequest{Username: *in.Username, Password: *in.Password}, true
}

// Pointers distinguish missing/null fields from present empty strings; the latter
// continue through the existing credential validation path.
type loginWireRequest struct {
	Username *string `json:"username"`
	Password *string `json:"password"`
}

func invalidLoginBody(w http.ResponseWriter, r *http.Request) {
	loginProblem(w, r, http.StatusBadRequest, "INVALID_REQUEST_BODY", "İstek gövdesi geçersiz", "generic/invalid-request-body")
}

func loginProblem(w http.ResponseWriter, r *http.Request, status int, code, title, kind string) {
	httpx.WriteProblem(w, r, httpx.Problem{
		Type: httpx.ProblemTypeBase + kind, Title: title, Status: status, Code: code,
	})
}

func loginOriginAllowed(r *http.Request, secureCookie bool) bool {
	fetchSites := r.Header.Values("Sec-Fetch-Site")
	if len(fetchSites) > 1 || (len(fetchSites) == 1 && fetchSites[0] != "none" && fetchSites[0] != "same-origin") {
		return false
	}
	origins := r.Header.Values("Origin")
	if len(origins) == 0 {
		return true // direct non-browser JSON clients may omit browser metadata
	}
	if len(origins) != 1 {
		return false
	}
	if len(fetchSites) == 1 && fetchSites[0] != "same-origin" {
		return false
	}
	scheme := "http"
	if r.TLS != nil || secureCookie {
		scheme = "https"
	}
	client, ok := parseLoginOrigin(origins[0])
	if !ok {
		return false
	}
	request, ok := parseLoginOrigin(scheme + "://" + r.Host)
	return ok && client == request
}

type loginOrigin struct {
	scheme string
	host   string
	port   int
}

func parseLoginOrigin(raw string) (loginOrigin, bool) {
	if raw == "" || raw != strings.TrimSpace(raw) || strings.ContainsAny(raw, " \t\r\n#") {
		return loginOrigin{}, false
	}
	u, err := url.Parse(raw)
	if err != nil || u.Opaque != "" || u.User != nil || u.Host == "" || u.Path != "" || u.RawQuery != "" || u.Fragment != "" || u.ForceQuery {
		return loginOrigin{}, false
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return loginOrigin{}, false
	}
	if strings.HasSuffix(u.Host, ":") || (strings.Contains(u.Hostname(), ":") && !strings.HasPrefix(u.Host, "[")) {
		return loginOrigin{}, false
	}
	host := strings.ToLower(u.Hostname())
	if host == "" || strings.ContainsAny(host, "@/%") {
		return loginOrigin{}, false
	}
	if ip, err := netip.ParseAddr(host); err == nil {
		if ip.Zone() != "" {
			return loginOrigin{}, false
		}
		// Browser origins keep IPv4 and IPv4-mapped IPv6 as distinct hosts.
		host = ip.String()
	} else if !validOriginHostname(host) {
		return loginOrigin{}, false
	}
	port := 80
	if scheme == "https" {
		port = 443
	}
	if rawPort := u.Port(); rawPort != "" {
		port, err = strconv.Atoi(rawPort)
		if err != nil || port < 1 || port > 65535 {
			return loginOrigin{}, false
		}
	}
	return loginOrigin{scheme, host, port}, true
}

func validOriginHostname(host string) bool {
	if len(host) > 253 || strings.Contains(host, ":") {
		return false
	}
	validate := strings.TrimSuffix(host, ".")
	for _, label := range strings.Split(validate, ".") {
		if len(label) == 0 || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
			return false
		}
		for _, ch := range label {
			if ch < 'a' || ch > 'z' {
				if ch < '0' || ch > '9' {
					if ch != '-' {
						return false
					}
				}
			}
		}
	}
	return true
}
