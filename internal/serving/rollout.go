package serving

import (
	"regexp"
	"strings"
	"time"

	"monitor/internal/cluster"
	"monitor/internal/display"
	"monitor/internal/model"

	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

// revisionLabel names a pod's ReplicaSet: the revision of a Deployment it runs.
const revisionLabel = "pod-template-hash"

// startGrace is how long a new pod may stay not ready with no sign of failure
// (pulling, loading the model) before it counts as failing.
const startGrace = 10 * time.Minute

// maxRolloutReason bounds the waiting reason shown.
const maxRolloutReason = 64

var (
	hashPattern     = regexp.MustCompile(`^[a-z0-9]{1,16}$`)
	revisionPattern = regexp.MustCompile(`^[a-z0-9]([-a-z0-9]{0,61}[a-z0-9])?$`)
	// starting are waiting reasons of a container on its normal way up.
	starting = map[string]bool{"ContainerCreating": true, "PodInitializing": true}
)

// podRevision is the pod's pod-template-hash when it is one, else "".
func podRevision(labels map[string]string) string {
	if hash := labels[revisionLabel]; hashPattern.MatchString(hash) {
		return hash
	}
	return ""
}

func podReady(pod model.Pod) bool {
	return pod.Phase == "Running" && pod.Containers > 0 && pod.Ready == pod.Containers
}

// failReason is why a not-ready pod fails ("" while it is still on its way up):
// a container waiting or terminated for a reason other than starting, a pod
// the scheduler cannot place, restarts, or longer than startGrace not ready.
func failReason(pod model.Pod, created time.Time, now time.Time) string {
	for _, state := range pod.ContainerStates {
		_, label, _ := strings.Cut(state, ": ")
		if strings.HasPrefix(label, "Running") {
			continue
		}
		if _, reason, ok := strings.Cut(label, " ("); ok {
			if reason = strings.TrimSuffix(reason, ")"); !starting[reason] && display.Showable(reason, maxRolloutReason) {
				return reason
			}
		}
	}
	switch {
	case pod.Unschedulable != "":
		return "Unschedulable"
	case pod.Phase == "Failed":
		return "Failed"
	case pod.Restarts > 0 || now.Sub(created) > startGrace:
		return "NotReady"
	}
	return ""
}

// rawRollout finds, over a RawDeployment model's replica pods grouped by
// ReplicaSet, a newest revision with no ready pod and a failing one while an
// older revision has a ready pod: the rollout is stuck and the old one serves.
func rawRollout(pods []*unstructured.Unstructured, now time.Time) *model.Rollout {
	type revision struct {
		first, last time.Time
		ready       bool
		reason      string
	}
	revisions := map[string]*revision{}
	for _, pod := range pods {
		hash := podRevision(pod.GetLabels())
		if hash == "" || podComponent(pod.GetLabels()) != "" || pod.GetDeletionTimestamp() != nil {
			continue
		}
		created := pod.GetCreationTimestamp().Time
		r := revisions[hash]
		if r == nil {
			r = &revision{first: created, last: created}
			revisions[hash] = r
		}
		if created.Before(r.first) {
			r.first = created
		}
		if created.After(r.last) {
			r.last = created
		}
		view := cluster.PodView(pod)
		if podReady(view) {
			r.ready = true
		} else if reason := failReason(view, created, now); reason != "" && r.reason == "" {
			r.reason = reason
		}
	}
	newest, serving := "", ""
	for hash, r := range revisions {
		if newest == "" || r.last.After(revisions[newest].last) || (r.last.Equal(revisions[newest].last) && hash > newest) {
			newest = hash
		}
	}
	if newest == "" || revisions[newest].ready || revisions[newest].reason == "" {
		return nil
	}
	for hash, r := range revisions {
		if hash != newest && r.ready && (serving == "" || r.last.After(revisions[serving].last)) {
			serving = hash
		}
	}
	if serving == "" {
		return nil
	}
	since := revisions[newest].first.UTC()
	return &model.Rollout{State: model.RolloutOldServing, ServingRevision: serving, FailingRevision: newest, Since: &since, Reason: revisions[newest].reason}
}

// serverlessRollout reads Knative's view of a Serverless InferenceService's
// predictor: a latest created revision that is not the latest ready one, on a
// model that is not Ready, is a new revision that failed while the old serves.
func serverlessRollout(isvc *unstructured.Unstructured, m model.Model) *model.Rollout {
	created, _, _ := unstructured.NestedString(isvc.Object, "status", "components", "predictor", "latestCreatedRevision")
	ready, _, _ := unstructured.NestedString(isvc.Object, "status", "components", "predictor", "latestReadyRevision")
	if m.State == model.ModelReady || created == ready || !revisionPattern.MatchString(created) || !revisionPattern.MatchString(ready) {
		return nil
	}
	return &model.Rollout{State: model.RolloutOldServing, ServingRevision: ready, FailingRevision: created, Since: m.StateSince, Reason: shownOrEmpty(m.Reason, maxRolloutReason)}
}
