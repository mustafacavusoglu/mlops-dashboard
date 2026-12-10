package cluster

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/rest"
)

// The Kubernetes clients can list and watch and nothing else: a call that
// would create, change or delete an object fails before it reaches the API
// server, whatever the ServiceAccount is allowed to do.
func TestKubernetesClientsOnlyRead(t *testing.T) {
	var mu sync.Mutex
	var seen []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		seen = append(seen, r.Method)
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"apiVersion":"v1","kind":"PodList","items":[]}`))
	}))
	defer server.Close()
	clients, err := clientsFor(&rest.Config{Host: server.URL})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	pods := clients.Dynamic.Resource(Pods).Namespace("proje")
	if _, err := pods.List(ctx, metav1.ListOptions{}); err != nil {
		t.Fatalf("list: %v", err)
	}
	pod := &unstructured.Unstructured{Object: map[string]any{"apiVersion": "v1", "kind": "Pod", "metadata": map[string]any{"name": "p"}}}
	writes := map[string]func() error{
		"create": func() error { _, err := pods.Create(ctx, pod, metav1.CreateOptions{}); return err },
		"update": func() error { _, err := pods.Update(ctx, pod, metav1.UpdateOptions{}); return err },
		"patch": func() error {
			_, err := pods.Patch(ctx, "p", types.MergePatchType, []byte(`{}`), metav1.PatchOptions{})
			return err
		},
		"delete":            func() error { return pods.Delete(ctx, "p", metav1.DeleteOptions{}) },
		"delete collection": func() error { return pods.DeleteCollection(ctx, metav1.DeleteOptions{}, metav1.ListOptions{}) },
	}
	for name, write := range writes {
		if err := write(); err == nil || !strings.Contains(err.Error(), "the app only reads") {
			t.Errorf("%s: %v", name, err)
		}
	}
	// the transport used for the signed-in user's own request is held to the same
	req, _ := http.NewRequest(http.MethodPost, server.URL+"/apis/authorization.k8s.io/v1/selfsubjectaccessreviews", strings.NewReader("{}"))
	if resp, err := clients.UserTransport.RoundTrip(req); err == nil {
		resp.Body.Close()
		t.Error("a POST left the user transport")
	}
	mu.Lock()
	defer mu.Unlock()
	if strings.Join(seen, " ") != "GET" {
		t.Fatalf("the API server saw %q", seen)
	}
}
