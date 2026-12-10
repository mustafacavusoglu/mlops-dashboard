package batch

import (
	"context"
	"reflect"
	"strings"
	"testing"
	"time"

	"monitor/internal/model"
	"monitor/internal/testutil"
)

func TestBuildViewsMapsLatestWorkflowPodsAndSchedule(t *testing.T) {
	now := time.Date(2026, 9, 27, 11, 15, 0, 0, time.UTC)

	views := BuildViews(
		testutil.LoadObjects(t, "testdata/cronworkflows.json"),
		testutil.LoadObjects(t, "testdata/workflows.json"),
		testutil.LoadObjects(t, "testdata/pods.json"),
		now,
	)
	if len(views) != 1 {
		t.Fatalf("workflow rows = %d, want 1", len(views))
	}
	view := views[0]
	if view.Namespace != "payments-batch" || view.Name != "payout-batch" || !view.Active {
		t.Fatalf("cron workflow identity/state = %s/%s active=%v", view.Namespace, view.Name, view.Active)
	}
	if view.LastRun == nil || view.LastRun.Name != "payout-latest" || view.LastRun.Phase != "Running" {
		t.Fatalf("last run = %#v, want payout-latest Running", view.LastRun)
	}
	if len(view.History) != 2 || view.History[0].Name != "payout-latest" || view.History[1].Phase != "Failed" {
		t.Fatalf("history = %#v, want newest-first latest then failed older run", view.History)
	}
	if view.LastRun.ScheduledAt == nil || !view.LastRun.ScheduledAt.Equal(time.Date(2026, 9, 27, 11, 0, 0, 0, time.UTC)) {
		t.Fatalf("scheduled time = %v", view.LastRun.ScheduledAt)
	}
	if len(view.LastRun.Pods) != 1 || view.LastRun.Pods[0].Name != "payout-step" || view.LastRun.Pods[0].Phase != "Running" {
		t.Fatalf("related pods = %#v, want only running payout-step", view.LastRun.Pods)
	}
	if view.NextScheduledAt == nil || !view.NextScheduledAt.Equal(time.Date(2026, 9, 27, 11, 30, 0, 0, time.UTC)) {
		t.Fatalf("next run = %v, want 2026-09-27T11:30:00Z", view.NextScheduledAt)
	}
	images := make([]string, 0, len(view.Images))
	for _, image := range view.Images {
		images = append(images, image.Reference)
		if image.ImageID != "v3" || image.Status != "unknown" {
			t.Fatalf("unresolved fixture image = %#v, want image ID v3 with unknown status", image)
		}
	}
	wantImages := []string{"registry.example.test/payments-batch/payout:v3"}
	if !reflect.DeepEqual(images, wantImages) {
		t.Fatalf("images = %v, want %v", images, wantImages)
	}
}

func TestProjectImagesReadsEveryImageFieldWithTheNamespace(t *testing.T) {
	spec := map[string]any{"workflowSpec": map[string]any{
		"arguments": map[string]any{"parameters": []any{
			map[string]any{"name": "image", "value": "nexus.example.com:5000/mlops/app-metin-analiz:not-an-image-field"},
		}},
		"templates": []any{
			map[string]any{"name": "run", "container": map[string]any{"image": "nexus.example.com:5000/mlops/app-metin-analiz:a1b2c3d"}},
			map[string]any{"name": "set", "containerSet": map[string]any{"containers": []any{
				map[string]any{"name": "a", "image": "nexus.example.com/mlops/app-metin-analiz@sha256:" + strings.Repeat("ab", 32)},
			}}},
			map[string]any{"name": "untagged", "script": map[string]any{"image": "nexus.example.com:5000/mlops/app-metin-analiz"}},
			map[string]any{"name": "tool", "container": map[string]any{"image": "busybox:1.36"}},
		},
	}}
	var got []string
	for _, image := range projectImages(spec, "metin-analiz") {
		got = append(got, image.ImageID)
	}
	// Parameter values are not image fields; an untagged image has no ID; busybox lacks the namespace.
	if want := []string{"sha256:" + strings.Repeat("ab", 32), "a1b2c3d"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("image IDs = %v, want %v", got, want)
	}
}

// Security review F-14: only a tag or digest becomes part of a registry URL.
func TestProjectImagesIgnoresIDsThatAreNotTagsOrDigests(t *testing.T) {
	spec := map[string]any{"templates": []any{
		map[string]any{"container": map[string]any{"image": "registry/mlops/app-proje:.."}},
		map[string]any{"container": map[string]any{"image": "registry/mlops/app-proje:a b"}},
		map[string]any{"container": map[string]any{"image": "registry/mlops/app-proje:v1.2-rc_3"}},
		map[string]any{"container": map[string]any{"image": "registry/mlops/app-proje@sha256:" + strings.Repeat("a", 64)}},
	}}
	images := projectImages(spec, "proje")
	if len(images) != 2 || images[0].ImageID != "v1.2-rc_3" || !strings.HasPrefix(images[1].ImageID, "sha256:") {
		t.Fatalf("images = %+v", images)
	}
}

// The image id a project's values.yaml declares is checked in the registry as well.
// registryStub knows one image id, "v1"; every other id is missing, and "bozuk" fails.
type registryStub struct{ asked []string }

func (r *registryStub) ManifestURL(namespace, imageID string) string {
	return "https://nexus.example/" + namespace + "/" + imageID
}

func (r *registryStub) Lookup(_ context.Context, urls []string) map[string]model.ImageResult {
	r.asked = urls
	results := map[string]model.ImageResult{}
	for _, url := range urls {
		switch {
		case strings.HasSuffix(url, "/v1"):
			results[url] = model.ImageResult{Status: model.ImageExist}
		case strings.HasSuffix(url, "/bozuk"):
			results[url] = model.ImageResult{Status: model.ImageError, Error: "HTTP 400"}
		default:
			results[url] = model.ImageResult{Status: model.ImageMissing}
		}
	}
	return results
}

func TestDeclaredImageIsCheckedApartFromTheJobsOwn(t *testing.T) {
	hostile := []string{"..", "", "a:b", "a/b", "a?b", "x%2F..%2F..", "sha256:kisa", strings.Repeat("x", 129)}
	data := []model.BatchData{{ImageID: "v1"}, {ImageID: "v2"}, {ImageID: "bozuk"}, {ImageID: "sha256:" + strings.Repeat("ab", 32)}}
	for _, id := range hostile {
		data = append(data, model.BatchData{ImageID: id})
	}
	views := []model.CronWorkflow{{
		Namespace: "proje", Name: "is",
		Images: []model.ImageResult{{Reference: "registry/mlops/app-proje:v1", ImageID: "v1", Status: model.ImageUnknown}},
		Data:   data,
	}}
	registry := &registryStub{}
	health := ResolveImages(context.Background(), views, registry)

	// what the file declares never becomes one of the job's images, whatever the registry says of it
	if images := views[0].Images; len(images) != 1 || images[0].Status != model.ImageExist {
		t.Fatalf("images = %+v", images)
	}
	got := views[0].Data
	if got[0].Image.Status != model.ImageExist || got[1].Image.Status != model.ImageMissing || got[2].Image.Status != model.ImageError || got[3].Image == nil {
		t.Fatalf("declared = %+v %+v %+v %+v", got[0].Image, got[1].Image, got[2].Image, got[3].Image)
	}
	// a declared id the registry cannot answer for does not mark the registry as failing for everyone
	if health.State != model.StateReady || health.Error != "" {
		t.Fatalf("health = %+v", health)
	}
	// an id that is not a tag or a digest is never asked about
	for i, id := range hostile {
		if got[4+i].Image != nil {
			t.Errorf("%q was checked: %+v", id, got[4+i].Image)
		}
	}
	if len(registry.asked) != 5 {
		t.Fatalf("asked = %q", registry.asked)
	}
}
