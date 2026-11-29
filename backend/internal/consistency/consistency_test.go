package consistency

import (
	"context"
	"testing"
)

func TestFinalizeReport_SeparatesPhysicalAndLogical(t *testing.T) {
	v := &verifier{}

	// Case 1: Physical passes, Logical fails -> OverallConsistent must be false
	rep1 := &ConsistencyReport{
		ClusterID: "recoverx-default",
		PhysicalChecks: []CheckResult{
			{Name: "db_up", Category: CategoryPhysical, Passed: true},
		},
		LogicalChecks: []CheckResult{
			{Name: "table_orders", Category: CategoryLogical, Passed: false},
		},
	}
	v.finalizeReport(context.Background(), rep1)
	if !rep1.PhysicalConsistent {
		t.Errorf("expected PhysicalConsistent=true")
	}
	if rep1.LogicalConsistent {
		t.Errorf("expected LogicalConsistent=false")
	}
	if rep1.OverallConsistent {
		t.Errorf("expected OverallConsistent=false when logical check fails")
	}

	// Case 2: Both pass -> OverallConsistent must be true
	rep2 := &ConsistencyReport{
		ClusterID: "recoverx-default",
		PhysicalChecks: []CheckResult{
			{Name: "db_up", Category: CategoryPhysical, Passed: true},
		},
		LogicalChecks: []CheckResult{
			{Name: "table_orders", Category: CategoryLogical, Passed: true},
		},
	}
	v.finalizeReport(context.Background(), rep2)
	if !rep2.OverallConsistent {
		t.Errorf("expected OverallConsistent=true when both physical and logical pass")
	}
}
