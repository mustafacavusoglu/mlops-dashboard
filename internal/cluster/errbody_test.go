package cluster

import (
	"context"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime/schema"
)

// A failed answer keeps what client-go reads from it: a Status object's
// reason and message (the token cut out), or, for any other body, the reason
// of its status code; the token is never in the error.
func TestFailedAnswersKeepTheirReasonButNotTheToken(t *testing.T) {
	cases := []struct {
		name, contentType, body string
		status                  int
		check                   func(error) bool
		message                 string
	}{
		{"forbidden status", "application/json", `{"kind":"Status","apiVersion":"v1","status":"Failure","reason":"Forbidden","code":403,"message":"pods is forbidden: User \"system:serviceaccount:mlops-apps:mlops-dashboard-reader\" cannot list resource \"pods\" TOKEN"}`,
			http.StatusForbidden, apierrors.IsForbidden, "cannot list resource"},
		{"expired status", "application/json", `{"kind":"Status","apiVersion":"v1","status":"Failure","reason":"Expired","code":410,"message":"too old resource version"}`,
			http.StatusGone, apierrors.IsResourceExpired, "too old resource version"},
		{"gone text", "text/plain", "gone, request was TOKEN", http.StatusGone, apierrors.IsGone, "410"},
		{"not found html", "text/html", "<p>no route for TOKEN</p>", http.StatusNotFound, apierrors.IsNotFound, ""},
		{"server text", "text/plain", "error for TOKEN", http.StatusBadGateway, func(err error) bool { return err != nil }, "HTTP 502"},
	}
	for _, c := range cases {
		server := newRecorder(t, func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", c.contentType)
			w.WriteHeader(c.status)
			_, _ = w.Write([]byte(strings.ReplaceAll(c.body, "TOKEN", r.Header.Get("Authorization"))))
		})
		_, err := remoteClients(t, server.Server).Dynamic.Resource(Pods).Namespace("kredi-skor").List(context.Background(), metav1.ListOptions{})
		if !c.check(err) || !strings.Contains(err.Error(), c.message) || strings.Contains(err.Error(), remoteToken) {
			t.Errorf("%s: %v", c.name, err)
		}
	}
}

// A watch that answers 410 Gone with a body client-go cannot read is still
// an expired watch: the informer lists again and stays in sync.
func TestAnExpiredWatchListsAgain(t *testing.T) {
	var lists, watches atomic.Int32
	server := newRecorder(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("watch") == "true" {
			if watches.Add(1) == 1 {
				w.Header().Set("Content-Type", "text/plain")
				w.WriteHeader(http.StatusGone)
				_, _ = w.Write([]byte("expired"))
				return
			}
			<-r.Context().Done() // a quiet watch after that
			return
		}
		lists.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"apiVersion":"v1","kind":"PodList","metadata":{"resourceVersion":"7"},"items":[]}`))
	})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	watcher := NewWatcher("prod cluster", remoteClients(t, server.Server), []schema.GroupVersionResource{Pods}, AllNamespaces)
	go watcher.Run(ctx)
	for deadline := time.Now().Add(8 * time.Second); lists.Load() < 2 || watches.Load() < 2; time.Sleep(50 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("lists %d, watches %d: the expired watch was not followed by a new list", lists.Load(), watches.Load())
		}
	}
}
