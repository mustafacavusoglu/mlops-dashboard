package access

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"sigs.k8s.io/yaml"
)

// fakeOpenShift answers users/~ for a token that is a known user's name with
// that user's groups, and 401 for any other token.
func fakeOpenShift(t *testing.T, calls, status *atomic.Int64) *httptest.Server {
	t.Helper()
	groups := map[string][]string{
		"ayse":    {"system:authenticated", "mlops-team"},
		"mehmet":  {"system:authenticated", "yonetim"},
		"zeynep":  {"system:authenticated", "platform"},
		"misafir": {"system:authenticated"},
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if code := int(status.Load()); code != 0 {
			http.Error(w, "boom "+r.Header.Get("Authorization"), code)
			return
		}
		if r.Method != http.MethodGet || r.URL.Path != whoAmIPath {
			t.Errorf("request = %s %s", r.Method, r.URL.Path)
		}
		name := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		member, known := groups[name]
		if !known {
			http.Error(w, "Unauthorized", http.StatusUnauthorized)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"kind": "User", "metadata": map[string]string{"name": name}, "groups": member})
	}))
	t.Cleanup(srv.Close)
	return srv
}

// request is what the proxy sends for a signed-in user: their token, and
// their name as X-Forwarded-User and (with the cluster suffix) X-Forwarded-Email.
func request(token string) *http.Request {
	r := httptest.NewRequest(http.MethodGet, "/api/me", nil)
	if token != "" {
		r.Header.Set(tokenHeader, token)
		r.Header.Set(userHeader, token)
		r.Header.Set(emailHeader, token+"@cluster.local")
	}
	return r
}

// policy builds the access file from two comma-separated lists, as a YAML list each.
func policy(t *testing.T, viewers, editors string) Policy {
	t.Helper()
	list := func(key, names string) string {
		out := key + ":\n"
		for _, name := range strings.Split(names, ",") {
			if name = strings.TrimSpace(name); name != "" {
				out += "  - " + name + "\n"
			}
		}
		if out == key+":\n" {
			return key + ": []\n"
		}
		return out
	}
	p, err := ParsePolicy([]byte(list("viewers", viewers) + list("editors", editors)))
	if err != nil {
		t.Fatalf("policy(%q, %q): %v", viewers, editors, err)
	}
	return p
}

func checker(t *testing.T, url, viewers, editors string) *Checker {
	t.Helper()
	return New(url, http.DefaultTransport, policy(t, viewers, editors))
}

func TestParsePolicy(t *testing.T) {
	p, err := ParsePolicy([]byte(`# kim görür, kim düzenler
viewers:
  - yonetim
  - Risk Ekibi      # boşluklu grup adı
  - "a,b"           # virgüllü grup adı
editors:
  - mlops-team
`))
	if err != nil || !p.viewers.names["Risk Ekibi"] || !p.viewers.names["a,b"] || len(p.viewers.names) != 3 || !p.editors.names["mlops-team"] || p.viewers.everyone {
		t.Fatalf("policy = %v, %v", p, err)
	}
	// a leading "---" is one document; names YAML would read as something else are fine in quotes
	if p, err := ParsePolicy([]byte("---\nviewers:\n  - \"yes\"\n  - \"123\"\neditors: []\n")); err != nil || !p.viewers.names["yes"] || !p.viewers.names["123"] {
		t.Errorf("quoted names = %v, %v", p, err)
	}
	// "*" may be written bare or quoted; an empty list admits nobody
	for _, text := range []string{"viewers:\n  - *\neditors: []\n", "viewers:\n- \"*\"   # herkes\neditors:\n- mlops-team\n", "viewers: ['*']\neditors: []", "viewers:\r\n  - *\r\neditors: []\r\n", "viewers:\n  - *\t# herkes\neditors: []\n"} {
		if p, err := ParsePolicy([]byte(text)); err != nil || !p.viewers.everyone || p.editors.everyone {
			t.Errorf("%q = %v, %v", text, p, err)
		}
	}
	tooMany := "viewers:\n" + strings.Repeat("  - g\n", maxGroups+1) + "editors: []\n"
	for name, text := range map[string]string{
		"missing editors":   "viewers:\n  - a\n",
		"misspelled key":    "viewers:\n  - a\neditor:\n  - b\n",
		"unknown key":       "viewers: []\neditors: []\nadmins: [x]\n",
		"star with names":   "viewers:\n  - *\n  - a\neditors: []\n",
		"empty name":        "viewers:\n  - \"\"\neditors: []\n",
		"not a list":        "viewers: yonetim\neditors: []\n",
		"control character": "viewers:\n  - \"a\\nb\"\neditors: []\n",
		"too many":          tooMany,
		"not yaml":          "viewers: [\n",
		"second document":   "viewers:\n  - a\neditors: []\n---\nviewers:\n  - \"*\"\neditors: []\n",
		"upper-case key":    "Viewers:\n  - a\neditors: []\n",
		"both cases":        "viewers:\n  - a\nVIEWERS:\n  - b\neditors: []\n",
		"duplicate key":     "viewers:\n  - a\nviewers:\n  - b\neditors: []\n",
		"bare true":         "viewers:\n  - true\neditors: []\n",
		"bare null":         "viewers:\n  - ~\neditors: []\n",
		"star and comment":  "viewers:\n  - *#herkes\neditors: []\n",
		"star and name":     "viewers:\n  - *yonetim\neditors: []\n",
		"star on next line": "viewers:\n  -\n    *\neditors: []\n",
		"zero-width space":  "viewers:\n  - \"mlops\u200b\"\neditors: []\n",
		"bidi override":     "viewers:\n  - \"a\u202Eb\"\neditors: []\n",
		"alias":             "viewers: &v\n  - a\neditors: *v\n",
		"anchor":            "viewers: &v\n  - a\neditors: []\n",
		"document end":      "viewers:\n  - a\neditors: []\n...\nviewers:\n  - \"*\"\n",
		"bare number":       "viewers:\n  - 123\neditors: []\n",
		"nested entry":      "viewers:\n  - [a, b]\neditors: []\n",
		"null list":         "viewers:\neditors: []\n",
		"empty file":        "",
	} {
		if p, err := ParsePolicy([]byte(text)); err == nil {
			t.Errorf("%s was accepted: %v", name, p)
		}
	}
}

// A changed access file takes effect while the app runs; a broken one does not replace the policy.
func TestAccessFileIsReadAgain(t *testing.T) {
	var calls, status atomic.Int64
	srv := fakeOpenShift(t, &calls, &status)
	path := t.TempDir() + "/access.yaml"
	write := func(text string) {
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("viewers:\n  - yonetim\neditors:\n  - mlops-team\n")
	c, err := FromFile(srv.URL, http.DefaultTransport, path)
	if err != nil || c.Role(request("zeynep")) != "" || c.Role(request("ayse")) != RoleEditor {
		t.Fatalf("first policy: %v", err)
	}
	write("viewers:\n  - yonetim\neditors:\n  - platform\n")
	c.reload(path)
	if c.Role(request("zeynep")) != RoleEditor || c.Role(request("ayse")) != "" {
		t.Fatal("the changed file was not applied (or an old answer was kept)")
	}
	write("viewers: [\n")
	c.reload(path)
	if c.Role(request("zeynep")) != RoleEditor {
		t.Fatal("a broken file replaced the policy")
	}
	if _, err := FromFile(srv.URL, http.DefaultTransport, path); err == nil {
		t.Fatal("the app would start with a broken access file")
	}
	if _, err := FromFile(srv.URL, http.DefaultTransport, path+".missing"); err == nil {
		t.Fatal("the app would start without an access file")
	}
}

// Every combination of "*", a list and one name gives each user the right role.
func TestRolesByGroup(t *testing.T) {
	var calls, status atomic.Int64
	srv := fakeOpenShift(t, &calls, &status)
	for _, tc := range []struct {
		viewers, editors string
		want             map[string]string // token → role ("" = may not open the app)
	}{
		{"yonetim", "mlops-team", map[string]string{"ayse": RoleEditor, "mehmet": RoleViewer, "zeynep": "", "misafir": "", "": "", "bilinmeyen": ""}},
		{"yonetim, platform", "mlops-team", map[string]string{"ayse": RoleEditor, "mehmet": RoleViewer, "zeynep": RoleViewer, "misafir": ""}},
		{"*", "mlops-team", map[string]string{"ayse": RoleEditor, "mehmet": RoleViewer, "misafir": RoleViewer, "": RoleViewer, "bilinmeyen": RoleViewer}},
		{"yonetim", "mlops-team,platform", map[string]string{"ayse": RoleEditor, "zeynep": RoleEditor, "mehmet": RoleViewer, "misafir": ""}},
		{"*", "*", map[string]string{"ayse": RoleEditor, "misafir": RoleEditor, "": RoleEditor}},
		{"yonetim", "*", map[string]string{"misafir": RoleEditor, "": RoleEditor}},
		{"system:authenticated", "mlops-team", map[string]string{"misafir": RoleViewer, "ayse": RoleEditor, "": ""}},
		{"", "mlops-team", map[string]string{"ayse": RoleEditor, "mehmet": "", "": ""}}, // editors only
		{"yonetim", "", map[string]string{"ayse": "", "mehmet": RoleViewer}},            // nobody edits
	} {
		c := checker(t, srv.URL+"/", tc.viewers, tc.editors)
		for token, want := range tc.want {
			if got := c.Role(request(token)); got != want {
				t.Errorf("viewers %q editors %q: %q is %q, want %q", tc.viewers, tc.editors, token, got, want)
			}
		}
	}
}

func TestAnswersAreKeptForAMinuteAndEveryoneNeedsNoQuestion(t *testing.T) {
	var calls, status atomic.Int64
	srv := fakeOpenShift(t, &calls, &status)
	c := checker(t, srv.URL, "yonetim", "mlops-team")
	c.Role(request("ayse"))
	c.Role(request("mehmet"))
	before := calls.Load()
	c.Role(request("ayse"))
	c.Role(request("mehmet"))
	// no token, or one too long to be a token: OpenShift is not asked
	c.Role(request(""))
	c.Role(request(strings.Repeat("x", maxToken+1)))
	if calls.Load() != before {
		t.Fatalf("asked again: %d calls", calls.Load()-before)
	}
	if open := checker(t, srv.URL, "*", "*"); open.Role(request("ayse")) != RoleEditor || calls.Load() != before {
		t.Fatal(`with "*" for both, nothing depends on the user and OpenShift must not be asked`)
	}
}

// When OpenShift cannot answer, the user has only what "*" gives everyone,
// the token is in neither log nor response, and the failure is kept only
// briefly so OpenShift is not asked on every request while it is down.
func TestFailureIsClosedAndQuiet(t *testing.T) {
	var calls, status atomic.Int64
	srv := fakeOpenShift(t, &calls, &status)
	var logs bytes.Buffer
	log.SetOutput(&logs)
	defer log.SetOutput(os.Stderr)

	strict, everyone := checker(t, srv.URL, "yonetim", "mlops-team"), checker(t, srv.URL, "*", "mlops-team")
	status.Store(http.StatusInternalServerError)
	rec := httptest.NewRecorder()
	strict.Me().ServeHTTP(rec, request("ayse"))
	if strict.Role(request("ayse")) != "" || everyone.Role(request("ayse")) != RoleViewer {
		t.Fatal("a failed lookup must give no more than the open setting")
	}
	// "retry": the UI asks again instead of telling the user they have no access
	if !strings.Contains(rec.Body.String(), `"role":""`) || !strings.Contains(rec.Body.String(), `"retry":true`) || strings.Contains(logs.String(), "ayse") || strings.Contains(rec.Body.String(), "Bearer") {
		t.Fatalf("body %s log %s", rec.Body, logs.String())
	}
	before := calls.Load()
	strict.Role(request("ayse"))
	if calls.Load() != before {
		t.Fatal("a failed lookup was repeated at once")
	}
	status.Store(0)
	if checker(t, srv.URL, "yonetim", "mlops-team").Role(request("ayse")) != RoleEditor {
		t.Fatal("the role does not come back when OpenShift does")
	}
	if dead := checker(t, "http://127.0.0.1:1", "yonetim", "mlops-team"); dead.Role(request("ayse")) != "" || strings.Contains(logs.String(), "ayse") {
		t.Fatalf("unreachable API: log %s", logs.String())
	}
}

func TestGuards(t *testing.T) {
	var calls, status atomic.Int64
	srv := fakeOpenShift(t, &calls, &status)
	c := checker(t, srv.URL, "yonetim", "mlops-team")
	inner := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("data")) })
	ok, forbidden := http.StatusOK, http.StatusForbidden

	for token, want := range map[string][2]int{ // {Guard, RequireEditor}
		"ayse": {ok, ok}, "mehmet": {ok, forbidden}, "zeynep": {forbidden, forbidden}, "": {forbidden, forbidden},
	} {
		for i, handler := range []http.Handler{c.Guard(inner), c.RequireEditor(inner)} {
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, request(token))
			if rec.Code != want[i] || (want[i] != ok && strings.Contains(rec.Body.String(), "data")) {
				t.Errorf("token %q guard %d: status %d body %s", token, i, rec.Code, rec.Body)
			}
		}
	}

	rec := httptest.NewRecorder()
	c.Me().ServeHTTP(rec, request("ayse"))
	if got := rec.Body.String(); !strings.Contains(got, `"role":"editor"`) || !strings.Contains(got, `"user":"ayse"`) {
		t.Fatalf("me = %s", got)
	}
	post := httptest.NewRecorder()
	c.Me().ServeHTTP(post, httptest.NewRequest(http.MethodPost, "/api/me", nil))
	if post.Code != http.StatusMethodNotAllowed {
		t.Fatalf("POST /api/me = %d", post.Code)
	}

	// a Checker that was never set up admits nobody
	var off *Checker
	rec = httptest.NewRecorder()
	off.Guard(inner).ServeHTTP(rec, request("ayse"))
	if rec.Code != forbidden || off.Role(request("ayse")) != "" {
		t.Fatalf("nil checker: %d", rec.Code)
	}
}

// A token is accepted only for the user the proxy signed in: someone else's
// token, put into the header by the client, gives nothing.
func TestTokenMustBelongToTheSignedInUser(t *testing.T) {
	var calls, status atomic.Int64
	srv := fakeOpenShift(t, &calls, &status)
	var logs bytes.Buffer
	log.SetOutput(&logs)
	defer log.SetOutput(os.Stderr)

	stolen := request("ayse") // an editor's token ...
	stolen.Header.Set(userHeader, "zeynep")
	stolen.Header.Set(emailHeader, "zeynep@cluster.local") // ... sent by zeynep's session
	if got := checker(t, srv.URL, "yonetim", "mlops-team").Role(stolen); got != "" || !strings.Contains(logs.String(), "does not belong") {
		t.Fatalf("role %q, log %s", got, logs.String())
	}
	withoutEmail := httptest.NewRequest(http.MethodGet, "/api/me", nil)
	withoutEmail.Header.Set(tokenHeader, "ayse")
	withoutEmail.Header.Set(userHeader, "ayse")
	if checker(t, srv.URL, "yonetim", "mlops-team").Role(withoutEmail) != "" {
		t.Error("without the proxy's e-mail header the token cannot be tied to the user")
	}
	for _, tc := range []struct {
		name, email string
		want        bool
	}{
		{"ayse", "ayse@cluster.local", true},
		{"ayse@corp.example", "ayse@corp.example", true},
		{"ayse@corp.example", "ayse@corp.example@cluster.local", false},
		{"ayse", "ayse@evil.example", false},
		{"ayse", "mehmet@cluster.local", false},
		{"ayse", "ayse", true},
		{"ayse", "", false},
	} {
		if got := sameUser(tc.name, tc.email); got != tc.want {
			t.Errorf("sameUser(%q, %q) = %v", tc.name, tc.email, got)
		}
	}
}

// A request that is abandoned while its lookup runs does not spoil the
// answer for the requests that follow.
func TestAbandonedRequestDoesNotSpoilTheAnswer(t *testing.T) {
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		<-release
		_ = json.NewEncoder(w).Encode(map[string]any{"metadata": map[string]string{"name": "ayse"}, "groups": []string{"mlops-team"}})
	}))
	defer srv.Close()
	c := checker(t, srv.URL, "yonetim", "mlops-team")
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan string)
	go func() { done <- c.Role(request("ayse").WithContext(ctx)) }()
	time.Sleep(50 * time.Millisecond)
	cancel() // the browser went away
	close(release)
	if first := <-done; first != RoleEditor {
		t.Fatalf("the lookup was cut short with its request: %q", first)
	}
	if c.Role(request("ayse")) != RoleEditor {
		t.Fatal("the next request did not get the answer")
	}
}

// Many requests with one new token ask OpenShift once; a token OpenShift no
// longer accepts is reported, so the UI can send the user to sign in again.
func TestOneQuestionPerTokenAndExpiredTokens(t *testing.T) {
	var calls, status atomic.Int64
	srv := fakeOpenShift(t, &calls, &status)
	c := checker(t, srv.URL, "yonetim", "mlops-team")
	var wg sync.WaitGroup
	for range 40 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if c.Role(request("ayse")) != RoleEditor {
				t.Error("wrong role under load")
			}
		}()
	}
	wg.Wait()
	if calls.Load() != 1 {
		t.Fatalf("40 requests with one token made %d lookups", calls.Load())
	}

	for token, signin := range map[string]bool{
		"suresi-dolmus": true,  // OpenShift answers 401 for it
		"zeynep":        false, // a valid token of a user in no listed group
	} {
		rec := httptest.NewRecorder()
		c.Me().ServeHTTP(rec, request(token))
		if got := rec.Body.String(); !strings.Contains(got, `"role":""`) || !strings.Contains(got, fmt.Sprintf(`"signin":%v`, signin)) || !strings.Contains(got, `"retry":false`) {
			t.Errorf("me for %s = %s", token, got)
		}
	}
	// where "*" lets everyone in as a viewer, an editor with an expired token is a viewer who is told to sign in again
	rec := httptest.NewRecorder()
	checker(t, srv.URL, "*", "mlops-team").Me().ServeHTTP(rec, request("suresi-dolmus"))
	if got := rec.Body.String(); !strings.Contains(got, `"role":"viewer"`) || !strings.Contains(got, `"signin":true`) {
		t.Errorf("me with viewers * = %s", got)
	}
}

// The example shipped in deploy/ must stay a valid access file.
func TestExampleAccessFileIsValid(t *testing.T) {
	manifest, err := os.ReadFile("../../deploy/access.example.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var configMap struct {
		Data map[string]string `json:"data"`
	}
	if err := yaml.Unmarshal(manifest, &configMap); err != nil {
		t.Fatal(err)
	}
	p, err := ParsePolicy([]byte(configMap.Data["access.yaml"]))
	if err != nil || len(p.viewers.names) == 0 || len(p.managers.names) == 0 || len(p.editors.names) == 0 || p.viewers.everyone || p.editors.everyone {
		t.Fatalf("policy = %v, %v", p, err)
	}
}

// An answer worked out under the old policy while the file changed is not kept.
func TestAnswerUnderAnOldPolicyIsNotKept(t *testing.T) {
	path := t.TempDir() + "/access.yaml"
	write := func(text string) {
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	asked, release := make(chan struct{}), make(chan struct{})
	var once sync.Once
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		once.Do(func() { close(asked); <-release }) // the first lookup waits while the policy changes
		_ = json.NewEncoder(w).Encode(map[string]any{"metadata": map[string]string{"name": "ayse"}, "groups": []string{"mlops-team"}})
	}))
	defer srv.Close()
	write("viewers: []\neditors:\n  - mlops-team\n")
	c, err := FromFile(srv.URL, http.DefaultTransport, path)
	if err != nil {
		t.Fatal(err)
	}
	first := make(chan string)
	go func() { first <- c.Role(request("ayse")) }()
	<-asked
	write("viewers: []\neditors:\n  - platform\n") // ayse is no editor any more
	c.reload(path)
	close(release)
	<-first
	if got := c.Role(request("ayse")); got != "" {
		t.Fatalf("after the policy changed ayse is still %q", got)
	}
}

// The groups a screen is filtered by come from the one cached lookup that
// also decides the role; asking for them never costs another request.
func TestGroupsComeFromTheOneCachedLookup(t *testing.T) {
	var calls, status atomic.Int64
	srv := fakeOpenShift(t, &calls, &status)
	c := checker(t, srv.URL, "yonetim", "mlops-team")
	if c.Role(request("mehmet")) != RoleViewer {
		t.Fatal("mehmet should be a viewer")
	}
	got := c.Groups(request("mehmet"))
	if strings.Join(got, ",") != "system:authenticated,yonetim" || calls.Load() != 1 {
		t.Fatalf("groups %v after %d requests, want both groups from one", got, calls.Load())
	}
	// a first question through Groups is cached for Role as well
	if c.Groups(request("ayse")); c.Role(request("ayse")) != RoleEditor || calls.Load() != 2 {
		t.Fatalf("%d requests for two users", calls.Load())
	}
	// the caller may change what it got without changing the cache
	got[1] = "changed"
	if again := c.Groups(request("mehmet")); again[1] != "yonetim" {
		t.Fatalf("the cached groups were changed: %v", again)
	}
	var none *Checker
	if none.Groups(request("mehmet")) != nil {
		t.Fatal("a nil Checker has no groups")
	}
}

// Nothing is known about the groups when OpenShift could not say, when there
// is no token, or when everyone is an editor and nobody is asked.
func TestFailedLookupGivesNoGroups(t *testing.T) {
	var calls, status atomic.Int64
	srv := fakeOpenShift(t, &calls, &status)
	log.SetOutput(&bytes.Buffer{})
	defer log.SetOutput(os.Stderr)
	status.Store(http.StatusInternalServerError)
	c := checker(t, srv.URL, "yonetim", "mlops-team")
	if got := c.Groups(request("mehmet")); got != nil {
		t.Fatalf("groups after a failed lookup: %v", got)
	}
	status.Store(0)
	if got := checker(t, srv.URL, "yonetim", "mlops-team").Groups(request("")); got != nil {
		t.Fatalf("groups without a token: %v", got)
	}
	if got := checker(t, srv.URL, "*", "*").Groups(request("mehmet")); got != nil {
		t.Fatalf("groups where everyone is an editor: %v", got)
	}
}

// A cached answer holds a bounded number of names, whatever OpenShift sends.
func TestKeptGroupsAreBounded(t *testing.T) {
	var many []string
	for i := 0; i < maxKept+50; i++ {
		many = append(many, fmt.Sprintf("grup-%d", i))
	}
	many = append(many, strings.Repeat("x", maxGroup+1))
	if got := keep(many); len(got) != maxKept || got[0] != "grup-0" {
		t.Fatalf("kept %d names", len(got))
	}
	if got := keep([]string{strings.Repeat("x", maxGroup+1), "yonetim"}); len(got) != 1 || got[0] != "yonetim" {
		t.Fatalf("kept %v", got)
	}
}

// The client that carries the user's token can only read: a write fails
// before it leaves the app, whatever the code around it does.
func TestCheckerClientOnlyReads(t *testing.T) {
	var seen atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { seen.Add(1) }))
	defer srv.Close()
	c := checker(t, srv.URL, "yonetim", "mlops-team")
	req, err := http.NewRequest(http.MethodPost, srv.URL+whoAmIPath, strings.NewReader("{}"))
	if err != nil {
		t.Fatal(err)
	}
	resp, err := c.http.Do(req)
	if err == nil {
		resp.Body.Close()
		t.Fatal("a POST was sent")
	}
	if !strings.Contains(err.Error(), "only reads") || seen.Load() != 0 {
		t.Fatalf("error %q, the server saw %d requests", err, seen.Load())
	}
}

// managers is an optional third list; a user gets the highest role a list
// gives them (editor > manager > viewer), and a manager passes Guard but not
// RequireEditor.
func TestManagersRole(t *testing.T) {
	var calls, status atomic.Int64
	srv := fakeOpenShift(t, &calls, &status)
	for _, tc := range []struct {
		file string
		want map[string]string
	}{
		{"viewers: [platform]\nmanagers: [yonetim]\neditors: [mlops-team]\n",
			map[string]string{"ayse": RoleEditor, "mehmet": RoleManager, "zeynep": RoleViewer, "misafir": ""}},
		// listed as viewer and manager: the higher wins; as manager and editor: editor
		{"viewers: [yonetim]\nmanagers: [yonetim, mlops-team]\neditors: [mlops-team]\n",
			map[string]string{"ayse": RoleEditor, "mehmet": RoleManager, "zeynep": ""}},
		{"viewers: []\nmanagers: ['*']\neditors: [mlops-team]\n",
			map[string]string{"ayse": RoleEditor, "mehmet": RoleManager, "misafir": RoleManager, "": RoleManager}},
		{"viewers: ['*']\nmanagers: [yonetim]\neditors: []\n",
			map[string]string{"mehmet": RoleManager, "misafir": RoleViewer, "": RoleViewer}},
		// managers left out: nobody is a manager
		{"viewers: [yonetim]\neditors: [mlops-team]\n", map[string]string{"mehmet": RoleViewer}},
	} {
		p, err := ParsePolicy([]byte(tc.file))
		if err != nil {
			t.Fatalf("%q: %v", tc.file, err)
		}
		c := New(srv.URL, http.DefaultTransport, p)
		for token, want := range tc.want {
			if got := c.Role(request(token)); got != want {
				t.Errorf("%q: %q is %q, want %q", tc.file, token, got, want)
			}
		}
	}
	for name, text := range map[string]string{
		"not a list":      "viewers: []\nmanagers: yonetim\neditors: []\n",
		"star with names": "viewers: []\nmanagers: ['*', a]\neditors: []\n",
		"misspelled":      "viewers: []\nmanager: [a]\neditors: []\n",
	} {
		if p, err := ParsePolicy([]byte(text)); err == nil {
			t.Errorf("%s was accepted: %v", name, p)
		}
	}

	p, _ := ParsePolicy([]byte("viewers: []\nmanagers: [yonetim]\neditors: [mlops-team]\n"))
	c := New(srv.URL, http.DefaultTransport, p)
	inner := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("data")) })
	for i, want := range []int{http.StatusOK, http.StatusForbidden} {
		rec := httptest.NewRecorder()
		[]http.Handler{c.Guard(inner), c.RequireEditor(inner)}[i].ServeHTTP(rec, request("mehmet"))
		if rec.Code != want {
			t.Errorf("manager, guard %d: %d", i, rec.Code)
		}
	}
	rec := httptest.NewRecorder()
	c.Me().ServeHTTP(rec, request("mehmet"))
	if !strings.Contains(rec.Body.String(), `"role":"manager"`) {
		t.Fatalf("me = %s", rec.Body)
	}
}
