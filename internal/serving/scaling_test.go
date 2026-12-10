package serving

import (
	"testing"
	"time"

	"monitor/internal/model"
	"monitor/internal/testutil"
)

func TestAttachScalingFromKEDACron(t *testing.T) {
	models := []model.Model{{Namespace: "chat", Name: "llama-chat"}, {Namespace: "fraud", Name: "fraud-xgb"}, {Namespace: "chat", Name: "other"}}
	// Wednesday 2026-12-09 10:30 in Istanbul (UTC+3).
	now := time.Date(2026, 12, 9, 7, 30, 0, 0, time.UTC)
	AttachScaling(models, testutil.LoadObjects(t, "testdata/scaledobjects.json"), now)

	s := models[0].Scaling
	if s == nil || s.Name != "llama-chat-predictor" || s.MinReplicas != 2 || s.MaxReplicas != 3 || s.Timezone != "Europe/Istanbul" {
		t.Fatalf("llama-chat scaling = %+v", s)
	}
	if len(s.Windows) != 1 || s.Windows[0].DesiredReplicas != 3 || len(s.OtherTriggers) != 1 || s.OtherTriggers[0] != "prometheus" {
		t.Fatalf("triggers = %+v / %v", s.Windows, s.OtherTriggers)
	}
	if s.DesiredNow != 3 {
		t.Fatalf("desired now = %d, want 3 inside the weekday window", s.DesiredNow)
	}
	// Weekdays 07:00–18:59 → 3, otherwise min 2; weekend all 2.
	for d, day := range s.Week {
		for h, n := range day {
			want := int64(2)
			if d < 5 && h >= 7 && h < 19 {
				want = 3
			}
			if n != want {
				t.Fatalf("week[%d][%d] = %d, want %d", d, h, n, want)
			}
		}
	}

	if s.Settling {
		t.Fatal("settling 3.5 hours after the window started")
	}
	// 07:05 Istanbul: the target rose from 2 to 3 five minutes ago
	early := []model.Model{{Namespace: "chat", Name: "llama-chat"}}
	AttachScaling(early, testutil.LoadObjects(t, "testdata/scaledobjects.json"), time.Date(2026, 12, 9, 4, 5, 0, 0, time.UTC))
	if !early[0].Scaling.Settling || early[0].Scaling.DesiredNow != 3 {
		t.Fatalf("scaling 5 min after the window start = %+v, want settling at 3", early[0].Scaling)
	}

	// matched by label; a bad cron is reported, KEDA defaults apply
	f := models[1].Scaling
	if f == nil || f.MinReplicas != 0 || f.MaxReplicas != 100 || f.Error == "" || len(f.Windows) != 0 || f.DesiredNow != 0 {
		t.Fatalf("fraud-xgb scaling = %+v", f)
	}
	if models[2].Scaling != nil {
		t.Fatalf("unrelated model got scaling %+v", models[2].Scaling)
	}
}
