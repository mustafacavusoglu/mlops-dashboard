package readonly

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestOnlyReadingRequestsLeave(t *testing.T) {
	var seen []string
	server := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { seen = append(seen, r.Method) }))
	defer server.Close()
	client := &http.Client{Transport: Transport(nil)}

	for _, method := range []string{http.MethodGet, http.MethodHead, ""} {
		req, _ := http.NewRequest(method, server.URL, nil)
		resp, err := client.Do(req)
		if err != nil {
			t.Fatalf("%q: %v", method, err)
		}
		resp.Body.Close()
	}
	if strings.Join(seen, " ") != "GET HEAD GET" {
		t.Fatalf("the server saw %q", seen)
	}

	seen = nil
	for _, method := range []string{http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete, http.MethodConnect, http.MethodOptions, "post", "Delete", "PROPFIND", "GET2"} {
		req, err := http.NewRequest(method, server.URL, strings.NewReader("{}"))
		if err != nil {
			t.Fatal(err)
		}
		if resp, err := client.Do(req); err == nil {
			resp.Body.Close()
			t.Errorf("a %q request was sent", method)
		}
	}
	// by any convenience of net/http as well
	if resp, err := client.Post(server.URL, "application/json", strings.NewReader("{}")); err == nil {
		resp.Body.Close()
		t.Error("client.Post was sent")
	}
	if len(seen) != 0 {
		t.Fatalf("the server saw %q", seen)
	}
}
