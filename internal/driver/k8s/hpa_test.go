package k8s

import (
	"testing"

	"github.com/zetnix/zetnix/internal/driver"
	autoscalingv2 "k8s.io/api/autoscaling/v2"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
)

func TestExtractHPAMetrics(t *testing.T) {
	cpuTarget := int32(70)
	cpuCurrent := int32(55)
	specs := []autoscalingv2.MetricSpec{
		{
			Type: autoscalingv2.ResourceMetricSourceType,
			Resource: &autoscalingv2.ResourceMetricSource{
				Name: corev1.ResourceCPU,
				Target: autoscalingv2.MetricTarget{
					Type:               autoscalingv2.UtilizationMetricType,
					AverageUtilization: &cpuTarget,
				},
			},
		},
		{
			Type: autoscalingv2.PodsMetricSourceType,
			Pods: &autoscalingv2.PodsMetricSource{
				Metric: autoscalingv2.MetricIdentifier{Name: "http_requests"},
				Target: autoscalingv2.MetricTarget{
					Type:         autoscalingv2.AverageValueMetricType,
					AverageValue: resource.NewQuantity(100, resource.DecimalSI),
				},
			},
		},
	}
	currents := []autoscalingv2.MetricStatus{
		{
			Type: autoscalingv2.ResourceMetricSourceType,
			Resource: &autoscalingv2.ResourceMetricStatus{
				Name: corev1.ResourceCPU,
				Current: autoscalingv2.MetricValueStatus{
					AverageUtilization: &cpuCurrent,
				},
			},
		},
	}

	got := extractHPAMetrics(specs, currents)
	if len(got) != 2 {
		t.Fatalf("expected 2 metrics, got %d", len(got))
	}
	if got[0].Name != "cpu" || got[0].Target != "70%" || got[0].Current != "55%" {
		t.Fatalf("unexpected CPU metric: %+v", got[0])
	}
	if got[1].Name != "http_requests" || got[1].Target != "100 avg" || got[1].Current != "—" {
		t.Fatalf("unexpected Pods metric: %+v", got[1])
	}
}

func TestDeriveHPAStatusAndResolveGVR(t *testing.T) {
	cases := []struct {
		name string
		min  int32
		max  int32
		cur  int32
		des  int32
		cond []driver.HPACondition
		want string
	}{
		{
			name: "active",
			min:  2, max: 6, cur: 3, des: 3,
			cond: []driver.HPACondition{{Type: "ScalingActive", Status: "True"}},
			want: "Active",
		},
		{
			name: "scaling",
			min:  2, max: 6, cur: 2, des: 4,
			want: "Scaling",
		},
		{
			name: "at-max",
			min:  2, max: 6, cur: 6, des: 6,
			cond: []driver.HPACondition{{Type: "ScalingLimited", Status: "True"}},
			want: "AtMax",
		},
		{
			name: "degraded",
			min:  1, max: 4, cur: 2, des: 2,
			cond: []driver.HPACondition{{Type: "ScalingActive", Status: "False", Reason: "FailedGetResourceMetric"}},
			want: "Degraded",
		},
		{
			name: "inactive",
			min:  1, max: 4, cur: 0, des: 0,
			cond: []driver.HPACondition{{Type: "ScalingActive", Status: "False", Reason: "ScalingDisabled"}},
			want: "Inactive",
		},
	}

	for _, tc := range cases {
		if got := deriveHPAStatus(tc.min, tc.max, tc.cur, tc.des, tc.cond); got != tc.want {
			t.Fatalf("%s: expected status %q, got %q", tc.name, tc.want, got)
		}
	}

	d := &Driver{}
	for _, kind := range []string{"HorizontalPodAutoscaler", "hpa", "hpas"} {
		gvr, namespaced, err := d.resolveGVR(kind)
		if err != nil || !namespaced || gvr.Group != "autoscaling" || gvr.Resource != "horizontalpodautoscalers" {
			t.Fatalf("unexpected resolveGVR(%q): gvr=%v namespaced=%v err=%v", kind, gvr, namespaced, err)
		}
	}
}
