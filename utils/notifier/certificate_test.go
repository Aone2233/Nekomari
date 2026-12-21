package notifier

import (
	"testing"
	"time"

	"github.com/Aone2233/nekomari/internal/certwatch"
)

func TestDueCertificateAlertsAppliesTiersCooldownAndMaintenance(t *testing.T) {
	now := time.Date(2026, 12, 21, 9, 17, 0, 0, time.UTC)
	rows := []certwatch.Row{
		{TaskID: 1, Client: "node-a", DaysLeft: 30},      // outside every tier
		{TaskID: 1, Client: "node-b", DaysLeft: 6},       // tier 7, never announced
		{TaskID: 2, Client: "node-a", DaysLeft: 2},       // tier 3, announced 10h ago
		{TaskID: 3, Client: "node-a", DaysLeft: 2},       // tier 3, announced 21h ago
		{TaskID: 4, Client: "node-a", DaysLeft: 0.5},     // tier 1
		{TaskID: 5, Client: "node-a", DaysLeft: -2},      // expired, tier 1
		{TaskID: 6, Client: "node-maint", DaysLeft: 0.5}, // suppressed window
	}
	last := map[certificateAlertKey]time.Time{
		{2, "node-a", 3}: now.Add(-10 * time.Hour),
		{3, "node-a", 3}: now.Add(-21 * time.Hour),
	}
	suppressed := func(client string) bool { return client == "node-maint" }

	due := dueCertificateAlerts(rows, last, suppressed, now)

	want := map[uint]int{1: 7, 3: 3, 4: 1, 5: 1}
	if len(due) != len(want) {
		t.Fatalf("due = %d alerts, want %d: %+v", len(due), len(want), due)
	}
	for _, alert := range due {
		tier, ok := want[alert.row.TaskID]
		if !ok {
			t.Errorf("unexpected alert for task %d: %+v", alert.row.TaskID, alert.row)
			continue
		}
		if alert.tier != tier {
			t.Errorf("task %d announced at tier %d, want %d", alert.row.TaskID, alert.tier, tier)
		}
		if alert.row.Client == "node-maint" {
			t.Error("a maintenance window did not suppress the alert")
		}
	}
}

func TestDueCertificateAlertsIsQuietAtTheSameTier(t *testing.T) {
	now := time.Date(2026, 12, 21, 9, 17, 0, 0, time.UTC)
	rows := []certwatch.Row{{TaskID: 7, Client: "node-a", DaysLeft: 5}}
	last := map[certificateAlertKey]time.Time{{7, "node-a", 7}: now.Add(-19 * time.Hour)}

	if got := dueCertificateAlerts(rows, last, nil, now); len(got) != 0 {
		t.Fatalf("a tier announced inside the cooldown was announced again: %+v", got)
	}
}

func TestDescribeCertificate(t *testing.T) {
	cases := []struct {
		row  certwatch.Row
		want string
	}{
		{certwatch.Row{TaskName: "site", ClientName: "alpha", Target: "https://a.test", DaysLeft: 5.2}, "alpha / site（https://a.test）还剩 6 天"},
		// Half a day must not round to "0 天": a countdown that reads zero while
		// the certificate is still valid is the number people ignore.
		{certwatch.Row{TaskName: "site", ClientName: "alpha", Target: "https://a.test", DaysLeft: 0.4}, "alpha / site（https://a.test）还剩 1 天"},
		{certwatch.Row{TaskName: "site", ClientName: "alpha", Target: "https://a.test", DaysLeft: -1}, "alpha / site（https://a.test）已过期"},
		{certwatch.Row{TaskID: 9, Client: "uuid-only", Target: "https://a.test", DaysLeft: 3}, "uuid-only / #9（https://a.test）还剩 3 天"},
	}
	for _, c := range cases {
		if got := describeCertificate(c.row); got != c.want {
			t.Errorf("describeCertificate(%+v) = %q, want %q", c.row, got, c.want)
		}
	}
}
