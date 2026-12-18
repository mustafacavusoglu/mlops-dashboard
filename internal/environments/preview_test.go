package environments

import (
	"testing"
	"time"

	"monitor/internal/cluster"
	"monitor/internal/config"
	"monitor/internal/dashboard"
	"monitor/internal/projects"
)

// An editors-only environment's figures reach the editors' preview
// (PreviewData) and never a mail that is sent (MailData): the probe counts
// how often its dashboard was read.
func TestPreviewDataReadsAnEditorsOnlyEnvironmentMailDataNever(t *testing.T) {
	set := testSet()
	reads := 0
	set.find("sandbox").dashboard = dashboard.NewHandler(dashboard.Sources{
		Projects: func() projects.Snapshot { reads++; return projects.Snapshot{} },
		Cluster:  func() cluster.Snapshot { return cluster.Snapshot{} },
		Pods:     func() cluster.Snapshot { return cluster.Snapshot{} },
		Images:   noImages{},
	}, config.Config{})
	now := time.Date(2026, 12, 18, 9, 0, 0, 0, time.UTC)
	if d := set.MailData("sandbox", 7, now); reads != 0 || d.Window.To != "2026-12-17" {
		t.Fatalf("MailData read an editors-only environment: %d reads, %+v", reads, d.Window)
	}
	if d := set.PreviewData("sandbox", 7, now); reads != 1 || d.Window.To != "2026-12-17" {
		t.Fatalf("PreviewData did not read it: %d reads, %+v", reads, d.Window)
	}
	if d := set.PreviewData("yok", 7, now); d.Window.To != "2026-12-17" || len(d.Inventory) != 0 {
		t.Fatalf("an unknown environment's preview: %+v", d)
	}
}
