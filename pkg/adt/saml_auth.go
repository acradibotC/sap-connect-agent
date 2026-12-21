package adt

import (
	"bytes"
	"context"
	"crypto/tls"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"golang.org/x/net/html"
)

// CredentialProvider returns fresh credentials for SAML authentication.
// Called on each auth attempt (initial + re-auth on 401).
// Caller zeroes returned byte slices after use.
type CredentialProvider func(ctx context.Context) (username, password []byte, err error)

// formData represents an extracted HTML form with its action URL and input fields.
type formData struct {
	Action string
	Method string
	Fields map[string]string
}

// maxSAMLHops limits the number of form-based POST redirects in the SAML chain.
const maxSAMLHops = 10

// SAMLLogin performs programmatic SAML SSO authentication against SAP S/4HANA via IAS.
//
// The 4-step dance:
//  1. GET SAP target URL → follow redirects → arrive at IdP (IAS) login page
//  2. Parse IAS login form, fill in credentials, POST to IAS
//  3. Parse SAMLResponse form from IAS response
//  4. Follow form POST chain (up to 10 hops) back to SAP → extract session cookies
//
// MFA is not supported — use --browser-auth for MFA-protected systems.
func SAMLLogin(ctx context.Context, sapURL string, credProvider CredentialProvider, insecure, verbose bool) (map[string]string, error) {
	username, password, err := credProvider(ctx)
	if err != nil {
		return nil, fmt.Errorf("credential provider: %w", err)
	}
	defer ZeroBytes(username)
	defer ZeroBytes(password)

	u, err := url.Parse(sapURL)
	if err != nil {
		return nil, fmt.Errorf("invalid SAP URL: %w", err)
	}
	if u.Scheme == "" || u.Host == "" {
		return nil, fmt.Errorf("invalid SAP URL (missing scheme or host): %s", sapURL)
	}

	visitedHosts := map[string]bool{
		canonicalHost(u.Host, u.Scheme): true,
	}

	jar, _ := cookiejar.New(nil)
	client := &http.Client{
		Jar: jar,
		Transport: &http.Transport{
			Proxy: http.ProxyFromEnvironment,
			TLSClientConfig: &tls.Config{
				InsecureSkipVerify: insecure, //nolint:gosec // User-controlled via --insecure flag
			},
		},
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= maxSAMLHops {
				return fmt.Errorf("SAML redirect loop: exceeded %d hops", maxSAMLHops)
			}
			// Block HTTPS→HTTP downgrade on redirects to prevent credential/assertion leakage.
			if len(via) > 0 {
				prev := via[len(via)-1].URL
				if prev.Scheme == "https" && req.URL.Scheme == "http" {
					return fmt.Errorf("refusing HTTPS→HTTP redirect downgrade: %s", sanitizeURLForLog(req.URL.String()))
				}
			}
			visitedHosts[canonicalHost(req.URL.Host, req.URL.Scheme)] = true
			if verbose {
				fmt.Fprintf(os.Stderr, "[SAML-AUTH] Redirect → %s\n", sanitizeURLForLog(req.URL.String()))
			}
			return nil
		},
		Timeout: 60 * time.Second,
	}

	// Target the ADT root — requires authentication, triggers SAML redirect.
	target := *u
	target.Path = "/sap/bc/adt/"
	target.RawQuery = ""
	target.Fragment = ""

	if verbose {
		fmt.Fprintf(os.Stderr, "[SAML-AUTH] Step 1: GET %s\n", target.String())
	}

	// Step 1: GET SAP target → HTTP client follows redirects → arrives at IdP login page.
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target.String(), nil)
	if err != nil {
		return nil, fmt.Errorf("creating step 1 request: %w", err)
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("SAML step 1 (GET target): %w", err)
	}
	body, err := io.ReadAll(resp.Body)
	resp.Body.Close()
	if err != nil {
		return nil, fmt.Errorf("reading step 1 response: %w", err)
	}
	if resp.Request != nil && resp.Request.URL != nil {
		visitedHosts[canonicalHost(resp.Request.URL.Host, resp.Request.URL.Scheme)] = true
	}

	followLoginLocation := func(location string) error {
		next, err := resp.Request.URL.Parse(location)
		if err != nil {
			return fmt.Errorf("invalid login redirect: %w", err)
		}
		if resp.Request.URL.Scheme == "https" && next.Scheme != "https" {
			return fmt.Errorf("refusing login redirect to insecure URL")
		}
		visitedHosts[canonicalHost(next.Host, next.Scheme)] = true
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, next.String(), nil)
		if err != nil {
			return err
		}
		nextResp, err := client.Do(req)
		if err != nil {
			return err
		}
		defer nextResp.Body.Close()
		nextBody, err := io.ReadAll(nextResp.Body)
		if err != nil {
			return err
		}
		if nextResp.Request != nil && nextResp.Request.URL != nil {
			visitedHosts[canonicalHost(nextResp.Request.URL.Host, nextResp.Request.URL.Scheme)] = true
		}
		resp, body = nextResp, nextBody
		return nil
	}

	extractAndFollowJSRedirect := func(stepLabel string) (bool, error) {
		if !bytes.Contains(body, []byte(`location="`)) {
			return false, nil
		}
		cookieRe := regexp.MustCompile(`document\.cookie="([^"]+)"`)
		cookieMatches := cookieRe.FindAllSubmatch(body, -1)
		var jsCookies []*http.Cookie
		for _, m := range cookieMatches {
			cookieStr := string(m[1])
			parts := strings.Split(cookieStr, ";")
			if len(parts) > 0 {
				kv := strings.SplitN(strings.TrimSpace(parts[0]), "=", 2)
				if len(kv) == 2 {
					val := kv[1]
					// BTP Approuter sets:
					// document.cookie="locationAfterLogin="+encodeURIComponent(location.href.split('#')[0].split(location.host)[1])+";..."
					// and signs that value in the "signature" cookie. If locationAfterLogin is left empty,
					// /login/callback rejects the OAuth callback with HTTP 400.
					if kv[0] == "locationAfterLogin" && val == "" && resp.Request != nil && resp.Request.URL != nil {
						val = strings.ReplaceAll(url.QueryEscape(resp.Request.URL.RequestURI()), "+", "%20")
					}
					jsCookies = append(jsCookies, &http.Cookie{
						Name:  kv[0],
						Value: val,
						Path:  "/",
					})
				}
			}
		}
		if len(jsCookies) > 0 && client.Jar != nil {
			client.Jar.SetCookies(resp.Request.URL, jsCookies)
			if verbose {
				fmt.Fprintf(os.Stderr, "[SAML-AUTH] %s: Extracted %d JS cookies\n", stepLabel, len(jsCookies))
			}
		}

		re := regexp.MustCompile(`location="([^"]+)"`)
		matches := re.FindSubmatch(body)
		if len(matches) <= 1 {
			return false, nil
		}
		loc := string(matches[1])
		if verbose {
			fmt.Fprintf(os.Stderr, "[SAML-AUTH] %s: Following JS location redirect → %s\n", stepLabel, sanitizeURLForLog(loc))
		}
		if err := followLoginLocation(loc); err != nil {
			return false, fmt.Errorf("BTP login redirect: %w", err)
		}
		return true, nil
	}

	// Pre-login navigation loop: handle any sequence of SP-initiated SAMLRequest forms,
	// BTP OAuth JS location redirects, and IdP discovery links until we arrive at the
	// credential login form. On BTP ABAP Environment the typical sequence is:
	// JS redirect (Step 1c) -> IdP selection (Step 1d) -> SAMLRequest form (Step 1b).
	for hop := 0; hop < maxSAMLHops; hop++ {
		if candidateForm, ferr := extractFormData(body, resp.Request.URL); ferr == nil {
			if formHasCredentialFields(candidateForm) {
				break
			}
			if _, hasSAMLRequest := candidateForm.Fields["SAMLRequest"]; hasSAMLRequest {
				if spActionURL, perr := url.Parse(candidateForm.Action); perr == nil {
					if resp.Request.URL.Scheme == "https" && spActionURL.Scheme == "http" {
						return nil, fmt.Errorf("SAML step 1b: refusing HTTP downgrade: %s",
							sanitizeURLForLog(candidateForm.Action))
					}
					if spActionURL.Host != "" {
						visitedHosts[canonicalHost(spActionURL.Host, spActionURL.Scheme)] = true
					}
				}
				if verbose {
					fmt.Fprintf(os.Stderr, "[SAML-AUTH] Step 1b: Following SAMLRequest form → %s\n",
						sanitizeURLForLog(candidateForm.Action))
				}
				resp, err = submitForm(ctx, client, candidateForm)
				if err != nil {
					return nil, fmt.Errorf("SAML step 1b (SAMLRequest to IdP): %w", err)
				}
				body, err = io.ReadAll(resp.Body)
				resp.Body.Close()
				if err != nil {
					return nil, fmt.Errorf("reading step 1b response: %w", err)
				}
				if resp.Request != nil && resp.Request.URL != nil {
					visitedHosts[canonicalHost(resp.Request.URL.Host, resp.Request.URL.Scheme)] = true
				}
				continue
			}
		}

		// Step 1c: BTP OAuth JS Redirect
		if followed, jerr := extractAndFollowJSRedirect("Step 1c"); jerr != nil {
			return nil, jerr
		} else if followed {
			continue
		}

		// Step 1d: IdP Discovery / Login Selection
		if bytes.Contains(body, []byte(`saml-login-link`)) {
			links := extractSAMLLoginLinks(body)
			var targetLoc string
			// Prefer custom corporate IAS tenant (accounts.ondemand.com or accounts.cloud.sap) first,
			// which holds corporate user credentials (e.g. @example.com), then fall back to accounts.sap.com.
			for _, loc := range links {
				if strings.Contains(loc, "accounts.ondemand.com") || strings.Contains(loc, "accounts.cloud.sap") {
					targetLoc = loc
					break
				}
			}
			if targetLoc == "" {
				for _, loc := range links {
					if strings.Contains(loc, "accounts.sap.com") {
						targetLoc = loc
						break
					}
				}
			}
			if targetLoc == "" && len(links) > 0 {
				targetLoc = links[0]
			}
			if targetLoc != "" {
				if verbose {
					fmt.Fprintf(os.Stderr, "[SAML-AUTH] Step 1d: Following IdP discovery link → %s\n", sanitizeURLForLog(targetLoc))
				}
				if err := followLoginLocation(targetLoc); err != nil {
					return nil, fmt.Errorf("identity provider selection: %w", err)
				}
				continue
			}
		}

		break
	}

	// Step 2: Parse IdP login form and fill in credentials.
	form, err := extractFormData(body, resp.Request.URL)
	if err != nil {
		return nil, fmt.Errorf("SAML step 1: no login form found in IdP response (status %d from %s): %w",
			resp.StatusCode, sanitizeURLForLog(resp.Request.URL.String()), err)
	}

	loginPageURL := *resp.Request.URL
	if verbose {
		fmt.Fprintf(os.Stderr, "[SAML-AUTH] Step 2: Found login form → %s (%d fields)\n",
			sanitizeURLForLog(form.Action), len(form.Fields))
	}

	// Validate that credentials are sent to the same host as the IdP page
	// to prevent exfiltration via a crafted form action.
	// Use canonicalHost for case-insensitive, port-normalized comparison
	// (consistent with validateFormAction in Steps 3-4).
	actionURL, err := url.Parse(form.Action)
	if err != nil {
		return nil, fmt.Errorf("invalid login form action URL: %w", err)
	}
	if actionURL.Host != "" {
		actionScheme := actionURL.Scheme
		if actionScheme == "" {
			actionScheme = resp.Request.URL.Scheme
		}
		if canonicalHost(actionURL.Host, actionScheme) != canonicalHost(resp.Request.URL.Host, resp.Request.URL.Scheme) {
			return nil, fmt.Errorf("refusing to send credentials to different host (%s vs %s)",
				sanitizeURLForLog(form.Action), sanitizeURLForLog(resp.Request.URL.String()))
		}
	}
	if resp.Request.URL.Scheme == "https" && actionURL.Scheme == "http" {
		return nil, fmt.Errorf("refusing to send credentials over HTTP downgrade: %s",
			sanitizeURLForLog(form.Action))
	}

	// Build form values with credentials.
	// accounts.sap.com uses a TWO-STEP login:
	//   Step 2a: Submit username only (form has j_username but NOT j_password)
	//   Step 2b: Parse password form from response, submit password
	// Other IdPs (SAP IAS) use single-step (form has both j_username and j_password).
	_, hasJUser := form.Fields["j_username"]
	_, hasJPass := form.Fields["j_password"]
	_, hasEmail := form.Fields["email"]
	_, hasUsername := form.Fields["username"]
	_, hasPassword := form.Fields["password"]

	isTwoStep := hasJUser && !hasJPass && !hasPassword

	credValues := url.Values{}
	for k, v := range form.Fields {
		credValues.Set(k, v)
	}

	if isTwoStep {
		// --- Two-step login (accounts.sap.com) ---
		// Step 2a: Submit username only
		credValues.Set("j_username", string(username))
		if verbose {
			fmt.Fprintf(os.Stderr, "[SAML-AUTH] Step 2a: Two-step login detected. Submitting username to %s\n",
				sanitizeURLForLog(form.Action))
		}

		resp, err = submitFormValues(ctx, client, form.Action, credValues)
		if err != nil {
			return nil, fmt.Errorf("SAML step 2a (POST username): %w", err)
		}
		body, err = io.ReadAll(resp.Body)
		resp.Body.Close()
		if err != nil {
			return nil, fmt.Errorf("reading step 2a response: %w", err)
		}

		if verbose {
			fmt.Fprintf(os.Stderr, "[SAML-AUTH] Step 2a result: status=%d url=%s bodyLen=%d\n",
				resp.StatusCode, sanitizeURLForLog(resp.Request.URL.String()), len(body))
		}

		if canonicalHost(resp.Request.URL.Host, resp.Request.URL.Scheme) != canonicalHost(loginPageURL.Host, loginPageURL.Scheme) || (loginPageURL.Scheme == "https" && resp.Request.URL.Scheme != "https") {
			return nil, fmt.Errorf("refusing to send password after login page changed origin")
		}

		// Step 2b: Parse password form and submit password
		passForm, err := extractFormData(body, resp.Request.URL)
		if err != nil {
			return nil, fmt.Errorf("SAML step 2b: no password form found after username submission: %w", err)
		}

		if verbose {
			fmt.Fprintf(os.Stderr, "[SAML-AUTH] Step 2b: Found password form → %s (%d fields)\n",
				sanitizeURLForLog(passForm.Action), len(passForm.Fields))
		}

		passValues := url.Values{}
		for k, v := range passForm.Fields {
			passValues.Set(k, v)
		}
		// Dynamically detect password field name in the second form
		if _, ok := passForm.Fields["j_password"]; ok {
			passValues.Set("j_password", string(password))
		} else if _, ok := passForm.Fields["password"]; ok {
			passValues.Set("password", string(password))
		} else {
			// Fallback: set both
			passValues.Set("j_password", string(password))
			passValues.Set("password", string(password))
		}

		// Also check if there's a button/action parameter that needs to be submitted
		// Some SAP forms require a specific hidden field to indicate "Login" was clicked.
		// However, extractFormData currently ignores "submit" inputs. We might need to just rely on the hidden fields.

		// Validate password form action
		passActionURL, err := url.Parse(passForm.Action)
		if err != nil {
			return nil, fmt.Errorf("invalid password form action URL: %w", err)
		}
		if passActionURL.Host != "" {
			passScheme := passActionURL.Scheme
			if passScheme == "" {
				passScheme = resp.Request.URL.Scheme
			}
			if canonicalHost(passActionURL.Host, passScheme) != canonicalHost(resp.Request.URL.Host, resp.Request.URL.Scheme) {
				return nil, fmt.Errorf("refusing to send password to different host (%s vs %s)",
					sanitizeURLForLog(passForm.Action), sanitizeURLForLog(resp.Request.URL.String()))
			}
		}

		if resp.Request.URL.Scheme == "https" && passActionURL.Scheme == "http" {
			return nil, fmt.Errorf("refusing to send password over HTTP downgrade")
		}

		if verbose {
			fmt.Fprintf(os.Stderr, "[SAML-AUTH] Step 2b: Submitting password to %s (fields: ", sanitizeURLForLog(passForm.Action))
			for k := range passValues {
				if k != "j_password" && k != "password" {
					fmt.Fprintf(os.Stderr, "%s ", k)
				}
			}
			fmt.Fprintln(os.Stderr, ")")
		}

		resp, err = submitFormValues(ctx, client, passForm.Action, passValues)
		if err != nil {
			return nil, fmt.Errorf("SAML step 2b (POST password): %w", err)
		}
		body, err = io.ReadAll(resp.Body)
		resp.Body.Close()
		if err != nil {
			return nil, fmt.Errorf("reading step 2b response: %w", err)
		}

		if verbose {
			fmt.Fprintf(os.Stderr, "[SAML-AUTH] Step 2b result: status=%d url=%s bodyLen=%d\n",
				resp.StatusCode, sanitizeURLForLog(resp.Request.URL.String()), len(body))
		}
	} else {
		// --- Single-step login (SAP IAS, traditional SAML) ---
		if hasJUser && hasJPass {
			credValues.Set("j_username", string(username))
			credValues.Set("j_password", string(password))
		} else if hasEmail {
			credValues.Set("email", string(username))
			credValues.Set("password", string(password))
		} else if hasUsername {
			credValues.Set("username", string(username))
			credValues.Set("password", string(password))
		} else {
			credValues.Set("j_username", string(username))
			credValues.Set("j_password", string(password))
		}

		if verbose {
			fmt.Fprintf(os.Stderr, "[SAML-AUTH] Step 2: Single-step login. Submitting credentials to %s\n",
				sanitizeURLForLog(form.Action))
		}

		resp, err = submitFormValues(ctx, client, form.Action, credValues)
		if err != nil {
			return nil, fmt.Errorf("SAML step 2 (POST credentials to IdP): %w", err)
		}
		body, err = io.ReadAll(resp.Body)
		resp.Body.Close()
		if err != nil {
			return nil, fmt.Errorf("reading step 2 response: %w", err)
		}

		if verbose {
			fmt.Fprintf(os.Stderr, "[SAML-AUTH] Step 2 result: status=%d url=%s bodyLen=%d\n",
				resp.StatusCode, sanitizeURLForLog(resp.Request.URL.String()), len(body))
		}
	}

	// Steps 3-4: Follow SAMLResponse form chain (and any BTP OAuth JS redirects) back to SAP.
	// Allow form actions only to the current page host, the original SAP host, or
	// intermediate SP/broker hosts visited during the login redirect chain (such as BTP XSUAA),
	// and reject HTTPS→HTTP downgrades to prevent assertion exfiltration.
	for i := 0; i < maxSAMLHops; i++ {
		if followed, jerr := extractAndFollowJSRedirect(fmt.Sprintf("Step %d", i+3)); jerr != nil {
			return nil, jerr
		} else if followed {
			continue
		}

		form, err = extractFormData(body, resp.Request.URL)
		if err != nil {
			// No more forms to submit — check cookies below.
			break
		}

		if _, ok := form.Fields["SAMLResponse"]; !ok {
			return nil, fmt.Errorf("identity provider did not issue a SAML response; login needs another step or credentials were rejected")
		}

		// Validate form action host/scheme to prevent SAMLResponse exfiltration.
		if err := validateFormAction(resp.Request.URL, form.Action, u.Host, visitedHosts); err != nil {
			return nil, fmt.Errorf("SAML step %d: %w", i+3, err)
		}

		if verbose {
			fmt.Fprintf(os.Stderr, "[SAML-AUTH] Step %d: Following form → %s\n",
				i+3, sanitizeURLForLog(form.Action))
		}

		resp, err = submitForm(ctx, client, form)
		if err != nil {
			return nil, fmt.Errorf("SAML step %d (POST form): %w", i+3, err)
		}
		body, err = io.ReadAll(resp.Body)
		resp.Body.Close()
		if err != nil {
			return nil, fmt.Errorf("reading step %d response: %w", i+3, err)
		}
	}

	// Extract SAP cookies from the jar.
	sapCookies := extractSAPCookiesFromJar(jar, u)
	if len(sapCookies) == 0 {
		return nil, fmt.Errorf("SAML authentication completed but no SAP cookies received "+
			"(last status: %d from %s)", resp.StatusCode, sanitizeURLForLog(resp.Request.URL.String()))
	}

	hasAuth := false
	var foundCookies []string
	for name := range sapCookies {
		foundCookies = append(foundCookies, name)
		if (matchesSAPAuthCookie(name) && !strings.HasPrefix(name, "JSESSIONID")) || strings.HasPrefix(name, "SAP_JWT") {
			hasAuth = true
			break
		}
	}
	// ABAP Environment behind IAS commonly authenticates with the BTP router
	// session cookies (JSESSIONID/__VCAP_ID__) instead of the classic
	// MYSAPSSO2/SAP_SESSIONID cookies.  JSESSIONID is also created before login,
	// so validate the candidate against ADT before accepting it.  Browser auth
	// already performs this check; password-based SAML must do the same.
	if !hasAuth && hasCookiePrefix(sapCookies, "JSESSIONID") {
		valid, validationErr := validateSAPSession(ctx, sapURL, sapCookies, insecure)
		if valid {
			hasAuth = true
		} else if verbose {
			fmt.Fprintf(os.Stderr, "[SAML-AUTH] BTP JSESSIONID session validation failed: %v\n", validationErr)
		}
	}
	if !hasAuth {
		return nil, fmt.Errorf("SAML authentication completed but no SAP auth cookies "+
			"(MYSAPSSO2/SAP_SESSIONID/SAP_JWT or validated BTP JSESSIONID) found. Cookies received: %v", foundCookies)
	}

	if verbose {
		fmt.Fprintf(os.Stderr, "[SAML-AUTH] Authentication successful — %d cookies extracted\n", len(sapCookies))
		for name := range sapCookies {
			fmt.Fprintf(os.Stderr, "[SAML-AUTH]   cookie: %s\n", name)
		}
	}

	return sapCookies, nil
}

// canonicalHost normalizes a host string for comparison: lowercase and strip
// default ports (:443 for HTTPS, :80 for HTTP).
func canonicalHost(host, scheme string) string {
	h := strings.ToLower(host)
	if scheme == "https" && strings.HasSuffix(h, ":443") {
		h = h[:len(h)-4]
	} else if scheme == "http" && strings.HasSuffix(h, ":80") {
		h = h[:len(h)-3]
	}
	return h
}

// validateFormAction checks that a form action URL is safe to POST to.
// It allows the current page host, the original SAP host, and intermediate
// SP/broker hosts visited during the login redirect chain (such as BTP XSUAA),
// and rejects HTTPS→HTTP downgrades. This prevents exfiltration of SAMLResponse
// assertions or other sensitive form data to attacker-controlled hosts.
// Host comparison is case-insensitive and ignores default ports.
func validateFormAction(currentPageURL *url.URL, action string, sapHost string, visitedHosts ...map[string]bool) error {
	a, err := url.Parse(action)
	if err != nil {
		return fmt.Errorf("invalid form action URL: %w", err)
	}
	// Relative URLs (empty host) are safe — they target the current host.
	if a.Host != "" {
		actionScheme := a.Scheme
		if actionScheme == "" {
			actionScheme = currentPageURL.Scheme
		}
		actionHost := canonicalHost(a.Host, actionScheme)
		currentHost := canonicalHost(currentPageURL.Host, currentPageURL.Scheme)
		sapHostNorm := canonicalHost(sapHost, currentPageURL.Scheme)
		allowed := actionHost == currentHost || actionHost == sapHostNorm
		if !allowed && len(visitedHosts) > 0 && visitedHosts[0] != nil {
			allowed = visitedHosts[0][actionHost]
		}
		if !allowed {
			return fmt.Errorf("refusing to POST form to different host (%s vs %s/%s)",
				sanitizeURLForLog(action), sanitizeURLForLog(currentPageURL.String()), sapHost)
		}
	}
	if currentPageURL.Scheme == "https" && a.Scheme == "http" {
		return fmt.Errorf("refusing HTTP downgrade: %s", sanitizeURLForLog(action))
	}
	return nil
}

// formHasCredentialFields reports whether a parsed form contains username or password fields.
func formHasCredentialFields(form *formData) bool {
	if form == nil {
		return false
	}
	for _, key := range []string{"j_username", "username", "email", "j_password", "password"} {
		if _, ok := form.Fields[key]; ok {
			return true
		}
	}
	return false
}

// submitForm submits an HTML form using the method specified in the form data.
func submitForm(ctx context.Context, client *http.Client, form *formData) (*http.Response, error) {
	values := url.Values{}
	for k, v := range form.Fields {
		values.Set(k, v)
	}
	return submitFormValues(ctx, client, form.Action, values)
}

// submitFormValues POSTs URL-encoded form values to the given action URL.
func submitFormValues(ctx context.Context, client *http.Client, action string, values url.Values) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, action, strings.NewReader(values.Encode()))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	return client.Do(req)
}

// extractFormData parses HTML <form> elements from body using the x/net/html tokenizer.
// Resolves relative action URLs against baseURL. Returns all hidden and text/password
// input fields; excludes submit/button/image inputs. When multiple forms exist on a
// page, prefers the form containing SAML or credential fields.
func extractFormData(body []byte, baseURL *url.URL) (*formData, error) {
	tokenizer := html.NewTokenizer(bytes.NewReader(body))

	var forms []*formData
	var current *formData

	for {
		tt := tokenizer.Next()
		switch tt {
		case html.ErrorToken:
			if current != nil {
				forms = append(forms, current)
			}
			if len(forms) == 0 {
				return nil, fmt.Errorf("no HTML form found")
			}
			for _, f := range forms {
				if _, ok := f.Fields["SAMLResponse"]; ok {
					return f, nil
				}
				if _, ok := f.Fields["SAMLRequest"]; ok {
					return f, nil
				}
				if formHasCredentialFields(f) {
					return f, nil
				}
			}
			return forms[0], nil

		case html.StartTagToken, html.SelfClosingTagToken:
			tn, hasAttr := tokenizer.TagName()
			tagName := string(tn)

			if tagName == "form" && hasAttr && current == nil {
				current = &formData{
					Method: "POST",
					Fields: make(map[string]string),
				}
				for {
					key, val, more := tokenizer.TagAttr()
					switch string(key) {
					case "action":
						action := string(val)
						if baseURL != nil {
							if resolved, err := baseURL.Parse(action); err == nil {
								action = resolved.String()
							}
						}
						current.Action = action
					case "method":
						current.Method = strings.ToUpper(string(val))
					}
					if !more {
						break
					}
				}
			}

			if current != nil && tagName == "input" && hasAttr {
				var name, value, inputType string
				for {
					key, val, more := tokenizer.TagAttr()
					switch string(key) {
					case "name":
						name = string(val)
					case "value":
						value = string(val)
					case "type":
						inputType = strings.ToLower(string(val))
					}
					if !more {
						break
					}
				}
				switch inputType {
				case "button", "image", "reset", "submit":
					continue
				}
				if name != "" {
					current.Fields[name] = value
				}
			}

		case html.EndTagToken:
			tn, _ := tokenizer.TagName()
			if string(tn) == "form" && current != nil {
				forms = append(forms, current)
				current = nil
			}
		}
	}
}

// extractSAPCookiesFromJar extracts all cookies for the SAP domain from the cookie jar.
// Queries multiple paths to catch path-scoped cookies (same approach as browser_auth.go).
func extractSAPCookiesFromJar(jar http.CookieJar, sapURL *url.URL) map[string]string {
	result := make(map[string]string)
	paths := []string{"/", "", "/sap/", "/sap/bc/", "/sap/bc/adt/", "/login/", "/login/callback"}
	for _, p := range paths {
		u := *sapURL
		u.Path = p
		u.RawQuery = ""
		u.Fragment = ""
		for _, c := range jar.Cookies(&u) {
			result[c.Name] = c.Value
		}
	}
	return result
}

// IsCloudOrSAMLTarget reports whether the target SAP URL or username indicates
// an IAS/SAML/Cloud password login rather than classic On-Premise HTTP Basic auth.
//
// Signals:
//   - Username is an email address (contains "@"): classic ABAP SY-UNAME is at
//     most 12 characters and never an email address.
//   - Hostname is a known SAP BTP / S/4HANA Cloud domain (*.hana.ondemand.com,
//     *.s4hana.cloud.sap, *.cloud.sap).
func IsCloudOrSAMLTarget(sapURL, username string) bool {
	if strings.Contains(strings.TrimSpace(username), "@") {
		return true
	}
	u, err := url.Parse(sapURL)
	if err != nil {
		return false
	}
	host := strings.ToLower(u.Hostname())
	return strings.HasSuffix(host, ".hana.ondemand.com") ||
		strings.HasSuffix(host, ".s4hana.cloud.sap") ||
		strings.HasSuffix(host, ".cloud.sap")
}

// BodyLooksLikeLoginChallenge reports whether an HTTP response body and
// Content-Type represent an HTML SAML/OAuth/IAS login or redirect page rather
// than an ADT API payload. SAP BTP routers commonly return 200 OK on the same
// host with an HTML/JS redirect when a session cookie expires.
func BodyLooksLikeLoginChallenge(contentType string, body []byte) bool {
	ct := strings.ToLower(contentType)
	if !strings.Contains(ct, "text/html") && !bytes.Contains(body, []byte("<html")) && !bytes.Contains(body, []byte("<!DOCTYPE html")) {
		return false
	}
	return bytes.Contains(body, []byte("SAMLRequest")) ||
		bytes.Contains(body, []byte("SAMLResponse")) ||
		bytes.Contains(body, []byte("saml-login-link")) ||
		bytes.Contains(body, []byte("oauth/authorize")) ||
		bytes.Contains(body, []byte(`name="j_username"`)) ||
		bytes.Contains(body, []byte(`name="j_password"`)) ||
		(bytes.Contains(body, []byte("document.cookie=")) && bytes.Contains(body, []byte(`location="`)))
}

// ProbeAuthRequirement sends an unauthenticated request to /sap/bc/adt/core/discovery
// (without credentials, so it never increments SAP failed-logon counters) to detect
// whether a custom-domain SAP server challenges with SAML/OAuth redirect instead of
// HTTP Basic authentication.
func ProbeAuthRequirement(ctx context.Context, sapURL, sapClient string, insecure bool) bool {
	u, err := url.Parse(sapURL)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return false
	}
	host := strings.ToLower(u.Hostname())
	// Skip network probe for reserved RFC 2606 example/test domains.
	if strings.HasSuffix(host, ".example.org") || strings.HasSuffix(host, ".example.com") ||
		strings.HasSuffix(host, ".example.net") || strings.HasSuffix(host, ".example") ||
		strings.HasSuffix(host, ".invalid") || host == "example.org" || host == "example.com" {
		return false
	}

	probeURL := *u
	probeURL.Path = "/sap/bc/adt/core/discovery"
	q := url.Values{}
	if sapClient != "" {
		q.Set("sap-client", sapClient)
	}
	probeURL.RawQuery = q.Encode()
	probeURL.Fragment = ""

	probeCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(probeCtx, http.MethodGet, probeURL.String(), nil)
	if err != nil {
		return false
	}
	req.Header.Set("Accept", "application/atomsvc+xml")

	transport := http.DefaultTransport.(*http.Transport).Clone()
	if insecure {
		transport.TLSClientConfig = &tls.Config{InsecureSkipVerify: true} //nolint:gosec // User-controlled via --insecure flag
	}
	client := &http.Client{
		Transport: transport,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			return http.ErrUseLastResponse
		},
		Timeout: 4 * time.Second,
	}

	resp, err := client.Do(req)
	if err != nil {
		return false
	}
	defer resp.Body.Close()

	// A 3xx redirect on /sap/bc/adt/core/discovery means an IdP/SAML login gate.
	if resp.StatusCode >= 300 && resp.StatusCode < 400 {
		return true
	}
	// A 401 with WWW-Authenticate: Basic is classic On-Premise HTTP Basic auth.
	if resp.StatusCode == http.StatusUnauthorized {
		return false
	}
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 8192))
	return BodyLooksLikeLoginChallenge(resp.Header.Get("Content-Type"), body)
}

// NewPasswordAuthProvider creates a session-cached, auto-reauthenticating login
// provider for Cloud/SAML/IAS password authentication.
//
// Workflow:
//  1. Checks ~/.asp/sso/ cache for an existing session for this host+client and
//     verifies it against /sap/bc/adt/core/discovery. If still alive, reuses it
//     immediately (<200ms startup).
//  2. Otherwise performs HTTP SAMLLogin first (fast, headless-free) and falls
//     back to HeadlessBrowserLogin if the IdP requires JavaScript execution.
//  3. Caches the resulting session cookies to disk (mode 0600) and returns a
//     reauthFunc that repeats step 2+3 whenever the session expires.
func NewPasswordAuthProvider(ctx context.Context, sapURL, sapClient string, credProvider CredentialProvider, insecure, verbose bool, browserExec string) (map[string]string, func(context.Context) (map[string]string, error), error) {
	return NewPasswordAuthProviderForSystem(ctx, sapURL, sapClient, credProvider, insecure, verbose, browserExec, "")
}

// NewPasswordAuthProviderForSystem is NewPasswordAuthProvider with an
// additional cache namespace. Managed multi-system servers use the connection
// ID so two SAP logons for the same host and client never share a cookie file.
func NewPasswordAuthProviderForSystem(ctx context.Context, sapURL, sapClient string, credProvider CredentialProvider, insecure, verbose bool, browserExec, cacheNamespace string) (map[string]string, func(context.Context) (map[string]string, error), error) {
	sapURL = strings.TrimSpace(sapURL)
	if sapURL != "" && !strings.Contains(sapURL, "://") {
		sapURL = "https://" + sapURL
	}
	u, err := url.Parse(sapURL)
	if err != nil || u.Host == "" {
		return nil, nil, fmt.Errorf("invalid SAP URL: %s", sapURL)
	}
	host := u.Hostname()
	cacheKey := "pwd-" + host
	if strings.TrimSpace(cacheNamespace) != "" {
		cacheKey = "pwd-" + sanitizeHostForPath(cacheNamespace) + "-" + host
	}
	if sapClient != "" {
		cacheKey += "-" + sapClient
	}
	cachePath, _ := SSOCachePath(cacheKey)

	reauth := func(authCtx context.Context) (map[string]string, error) {
		cookies, samlErr := SAMLLogin(authCtx, sapURL, credProvider, insecure, verbose)
		if samlErr != nil {
			if verbose {
				fmt.Fprintf(os.Stderr, "[SAML-AUTH] HTTP SAML login did not complete (%v); falling back to headless browser\n", samlErr)
			}
			user, pass, cerr := credProvider(authCtx)
			if cerr != nil {
				return nil, cerr
			}
			defer ZeroBytes(user)
			defer ZeroBytes(pass)

			var browserErr error
			cookies, browserErr = HeadlessBrowserLogin(authCtx, sapURL, user, pass, insecure, 90*time.Second, browserExec, verbose)
			if browserErr != nil {
				return nil, fmt.Errorf("password login via HTTP (%v) and background browser (%w) could not establish an ADT session; MFA or an unsupported identity-provider flow may require interactive login", samlErr, browserErr)
			}
		}
		if cachePath != "" {
			if saveErr := SaveSSOSession(cachePath, host, cookies); saveErr != nil && verbose {
				fmt.Fprintf(os.Stderr, "[SAML-AUTH] warning: failed to cache session: %v\n", saveErr)
			}
		}
		return cookies, nil
	}

	// Check if we already have a live cached session on disk.
	if cachePath != "" {
		if sess, loadErr := LoadSSOSession(cachePath); loadErr == nil && sess != nil && len(sess.Cookies) > 0 {
			if valid, _ := validateSAPSession(ctx, sapURL, sess.Cookies, insecure); valid {
				if verbose {
					fmt.Fprintf(os.Stderr, "[SAML-AUTH] Reusing live cached session (%s old) from %s\n",
						sess.Age().Truncate(time.Second), cachePath)
				}
				return sess.Cookies, reauth, nil
			} else if verbose {
				fmt.Fprintf(os.Stderr, "[SAML-AUTH] Cached session expired; acquiring fresh session...\n")
			}
		}
	}

	// Also check legacy ~/.vsp/cookies/<host>.txt if present and valid.
	if homeDir, herr := os.UserHomeDir(); herr == nil && homeDir != "" {
		legacyCookieFile := filepath.Join(homeDir, ".vsp", "cookies", strings.ReplaceAll(u.Host, ":", "_")+".txt")
		if legacyCookies, lerr := LoadCookiesFromFile(legacyCookieFile); lerr == nil && len(legacyCookies) > 0 {
			if valid, _ := validateSAPSession(ctx, sapURL, legacyCookies, insecure); valid {
				if cachePath != "" {
					_ = SaveSSOSession(cachePath, host, legacyCookies)
				}
				if verbose {
					fmt.Fprintf(os.Stderr, "[SAML-AUTH] Reusing live session from %s\n", legacyCookieFile)
				}
				return legacyCookies, reauth, nil
			}
		}
	}

	cookies, err := reauth(ctx)
	if err != nil {
		return nil, nil, err
	}
	return cookies, reauth, nil
}

// extractSAMLLoginLinks extracts href attributes from <a ... class="...saml-login-link..."> elements
// regardless of HTML attribute order.
func extractSAMLLoginLinks(body []byte) []string {
	doc, err := html.Parse(bytes.NewReader(body))
	if err != nil {
		return nil
	}
	var links []string
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.ElementNode && n.Data == "a" {
			var href, classAttr string
			for _, a := range n.Attr {
				switch strings.ToLower(a.Key) {
				case "href":
					href = a.Val
				case "class":
					classAttr = a.Val
				}
			}
			if href != "" && strings.Contains(classAttr, "saml-login-link") {
				links = append(links, href)
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(doc)
	return links
}

// ZeroBytes overwrites a byte slice with zeros to prevent credential leakage.
func ZeroBytes(b []byte) {
	for i := range b {
		b[i] = 0
	}
}

func zeroBytes(b []byte) {
	ZeroBytes(b)
}
