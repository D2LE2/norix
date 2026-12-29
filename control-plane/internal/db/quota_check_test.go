package db

import (
	"strings"
	"testing"
)

func TestQuotaDeltaZeroAllows(t *testing.T) {
	d := QuotaDelta{}
	if d.AdditionalCPU != 0 || d.AdditionalSandboxes != 0 || d.AdditionalWorkloads != 0 {
		t.Fatal("zero delta")
	}
}

func TestApproxVCPU(t *testing.T) {
	cases := []struct {
		shares int32
		want   int32
	}{
		{0, 1},
		{-1, 1},
		{512, 1},
		{1024, 1},
		{2048, 2},
		{4096, 4},
	}
	for _, tc := range cases {
		if got := ApproxVCPU(tc.shares); got != tc.want {
			t.Fatalf("ApproxVCPU(%d)=%d want %d", tc.shares, got, tc.want)
		}
	}
}

func TestEvaluateQuota(t *testing.T) {
	team := "t1"
	baseUsage := TeamUsageSnapshot{
		TeamID:        team,
		CPUUsed:       2,
		MemoryMBUsed:  2048,
		WorkloadsUsed: 1,
		ReplicasUsed:  2,
	}

	cases := []struct {
		name    string
		quota   TeamQuota
		delta   QuotaDelta
		wantErr string
	}{
		{
			name:  "unlimited zeros allow any delta",
			quota: TeamQuota{TeamID: team},
			delta: QuotaDelta{AdditionalCPU: 100, AdditionalWorkloads: 50, AdditionalReplicas: 50},
		},
		{
			name:    "cpu exceeded",
			quota:   TeamQuota{TeamID: team, MaxCPU: 2},
			delta:   QuotaDelta{AdditionalCPU: 1},
			wantErr: "exceeded CPU quota",
		},
		{
			name:  "cpu at limit allowed",
			quota: TeamQuota{TeamID: team, MaxCPU: 3},
			delta: QuotaDelta{AdditionalCPU: 1},
		},
		{
			name:    "memory exceeded",
			quota:   TeamQuota{TeamID: team, MaxMemoryMB: 2048},
			delta:   QuotaDelta{AdditionalMemoryMB: 1},
			wantErr: "exceeded memory quota",
		},
		{
			name:    "workloads exceeded",
			quota:   TeamQuota{TeamID: team, MaxWorkloads: 1},
			delta:   QuotaDelta{AdditionalWorkloads: 1},
			wantErr: "exceeded workload quota",
		},
		{
			name:  "workloads at limit allowed",
			quota: TeamQuota{TeamID: team, MaxWorkloads: 2},
			delta: QuotaDelta{AdditionalWorkloads: 1},
		},
		{
			name:    "replicas exceeded",
			quota:   TeamQuota{TeamID: team, MaxReplicas: 2},
			delta:   QuotaDelta{AdditionalReplicas: 1},
			wantErr: "exceeded replica quota",
		},
		{
			name:  "scale down no extra check needed",
			quota: TeamQuota{TeamID: team, MaxReplicas: 2},
			delta: QuotaDelta{},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := EvaluateQuota(team, tc.quota, baseUsage, tc.delta)
			if tc.wantErr == "" {
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("want error containing %q, got %v", tc.wantErr, err)
			}
		})
	}
}
