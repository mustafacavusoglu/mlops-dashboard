package relay

import (
	"bufio"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// The relay's own cost is measured in a separate process (this test binary
// run again as TestRelayHelperProcess), so the fake API server and the
// client in this process are not counted. The figures are logged; the
// bounds below only catch a regression.
func TestRelayCost(t *testing.T) {
	if testing.Short() {
		t.Skip("starts a process and opens a few hundred connections")
	}
	up := watchUpstream(t)
	defer up.Close()
	relayURL, client, stats := startRelayProcess(t, up)

	const n = 200
	before := stats()
	var bodies []io.ReadCloser
	for range n {
		body := openWatch(t, client, relayURL, 0)
		bodies = append(bodies, body)
	}
	time.Sleep(200 * time.Millisecond)
	open := stats()
	perWatch := (int64(open.Memory) - int64(before.Memory)) / n
	goroutines := float64(open.Goroutines-before.Goroutines) / n
	idleCPU := open.CPU
	time.Sleep(2 * time.Second)
	idle := stats()
	for _, body := range bodies {
		body.Close()
	}

	const events = 20000
	body := openWatch(t, client, relayURL, events)
	start := stats()
	lines := bufio.NewReader(body)
	for range events {
		if _, err := lines.ReadString('\n'); err != nil {
			t.Fatal(err)
		}
	}
	end := stats()
	body.Close()
	perEvent := (end.CPU - start.CPU) / events

	t.Logf("relay process: %d MiB in use at rest; per open watch about %d KiB and %.1f goroutines (%d watches); "+
		"CPU while %d watches stay idle for 2 s: %s; per relayed ~1 KiB watch event: %s CPU",
		before.Memory>>20, perWatch>>10, goroutines, n, n, idle.CPU-idleCPU, perEvent)
	if !raceEnabled && (perWatch > 256<<10 || perEvent > 500*time.Microsecond || idle.CPU-idleCPU > 200*time.Millisecond) {
		t.Errorf("the relay got expensive: %d KiB per watch, %s per event, %s idle", perWatch>>10, perEvent, idle.CPU-idleCPU)
	}
}

// watchUpstream is an HTTP/2 TLS fake API server (kube-apiserver speaks
// HTTP/2): a watch gets a bookmark, then as many ~1 KiB events as its limit
// parameter says, and stays open until the client leaves.
func watchUpstream(t testing.TB) *httptest.Server {
	event := `{"type":"MODIFIED","object":{"kind":"Pod","metadata":{"name":"p","resourceVersion":"1"},"spec":"` + strings.Repeat("x", 900) + `"}}` + "\n"
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{"type":"BOOKMARK","object":{"kind":"Pod","metadata":{"resourceVersion":"1"}}}`+"\n")
		w.(http.Flusher).Flush()
		events, _ := strconv.Atoi(r.URL.Query().Get("limit"))
		for range events {
			_, _ = io.WriteString(w, event)
			w.(http.Flusher).Flush()
		}
		<-r.Context().Done()
	}))
	server.EnableHTTP2 = true
	server.StartTLS()
	return server
}

// openWatch opens a watch and reads its bookmark; events is passed as limit.
func openWatch(t *testing.T, client *http.Client, base string, events int) io.ReadCloser {
	req, _ := http.NewRequest(http.MethodGet, fmt.Sprintf("%s/api/v1/namespaces?watch=true&allowWatchBookmarks=true&limit=%d", base, events), nil)
	req.Header.Set("Authorization", testToken)
	req.Header.Set("X-Forwarded-For", testSource)
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("watch: HTTP %d", resp.StatusCode)
	}
	reader := bufio.NewReader(resp.Body)
	if _, err := reader.ReadString('\n'); err != nil {
		t.Fatal(err)
	}
	return struct {
		io.Reader
		io.Closer
	}{reader, resp.Body}
}

type processStats struct {
	Memory     uint64 // heap and stacks in use, after a GC
	Goroutines int
	CPU        time.Duration // user + system
}

// startRelayProcess runs the relay in a child process in front of up and
// returns its address, an HTTP/1.1 client that trusts it (the router speaks
// HTTP/1.1 to it) and a reader of the child's figures.
func startRelayProcess(t *testing.T, up *httptest.Server) (string, *http.Client, func() processStats) {
	cmd := exec.Command(os.Args[0], "-test.run=^TestRelayHelperProcess$")
	cmd.Env = append(os.Environ(), "RELAY_HELPER_UPSTREAM="+up.URL,
		"RELAY_HELPER_CA="+base64.StdEncoding.EncodeToString(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: up.Certificate().Raw})))
	stdout, _ := cmd.StdoutPipe()
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill(); _ = cmd.Wait() })
	var relayURL string
	var certDER []byte
	scanner := bufio.NewScanner(stdout)
	for scanner.Scan() {
		if fields := strings.Fields(scanner.Text()); len(fields) == 3 && fields[0] == "RELAY" {
			relayURL = fields[1]
			certDER, _ = base64.StdEncoding.DecodeString(fields[2])
			break
		}
	}
	go func() { _, _ = io.Copy(io.Discard, stdout) }()
	cert, err := x509.ParseCertificate(certDER)
	if err != nil || relayURL == "" {
		t.Fatalf("the relay process did not start: %v", err)
	}
	roots := x509.NewCertPool()
	roots.AddCert(cert)
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.TLSClientConfig.RootCAs = roots
	transport.MaxIdleConnsPerHost = 1000
	client := &http.Client{Transport: transport}
	stats := func() processStats {
		resp, err := client.Get(relayURL + "/__stats")
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var s processStats
		if err := json.NewDecoder(resp.Body).Decode(&s); err != nil {
			t.Fatal(err)
		}
		return s
	}
	return relayURL, client, stats
}

// TestRelayHelperProcess is the relay process of TestRelayCost: a relay
// with a figures endpoint, nothing else. It does nothing in a normal run.
func TestRelayHelperProcess(t *testing.T) {
	upstreamURL := os.Getenv("RELAY_HELPER_UPSTREAM")
	if upstreamURL == "" {
		t.Skip("run by TestRelayCost")
	}
	caPEM, _ := base64.StdEncoding.DecodeString(os.Getenv("RELAY_HELPER_CA"))
	roots := x509.NewCertPool()
	roots.AppendCertsFromPEM(caPEM)
	target, _ := url.Parse(upstreamURL)
	relay := New(Config{Upstream: target, Transport: UpstreamTransport(roots), Rules: NewRules(DefaultResources()), AllowedSources: testSources(), MaxConcurrent: 1000, Log: log.New(io.Discard, "", 0)})
	mux := http.NewServeMux()
	mux.Handle("/", relay)
	mux.HandleFunc("/__stats", func(w http.ResponseWriter, _ *http.Request) {
		runtime.GC()
		var m runtime.MemStats
		runtime.ReadMemStats(&m)
		var usage syscall.Rusage
		_ = syscall.Getrusage(syscall.RUSAGE_SELF, &usage)
		_ = json.NewEncoder(w).Encode(processStats{Memory: m.HeapInuse + m.StackInuse, Goroutines: runtime.NumGoroutine(),
			CPU: time.Duration(usage.Utime.Nano() + usage.Stime.Nano())})
	})
	front := httptest.NewTLSServer(mux) // HTTP/1.1
	fmt.Printf("RELAY %s %s\n", front.URL, base64.StdEncoding.EncodeToString(front.Certificate().Raw))
	select {} // until killed
}
