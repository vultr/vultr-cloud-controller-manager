package vultr

import (
	"context"
	"net/http"
	"testing"

	"github.com/vultr/govultr/v3"
	v1 "k8s.io/api/core/v1"
	"k8s.io/client-go/kubernetes/fake"
)

func TestReverseDNSReconcile(t *testing.T) {
	const path = "/v2/load-balancers/lb-1/reverse-dns"
	l, calls := newLookupTestLB(t,
		apiReply{http.StatusOK, `{"ipv4":["old.example.com"],"ipv6":[]}`},
		apiReply{http.StatusOK, `{"ipv4":["lb.example.com."],"ipv6":[{"ip":"2001:db8::1","domain":"LB.EXAMPLE.COM"},{"ip":"2001:db8:0:0::42","domain":"other.example.com"},{"ip":"2001:db8::2","domain":"manual.example.com"}]}`})
	s := lookupTestService(map[string]string{annoReverseV4: "lb.example.com", annoReverseV6: "lb.example.com;0:0:0:42,other.example.com"})
	lb := &govultr.LoadBalancer{ID: "lb-1", IPV6: "2001:db8::1"}
	for i := 0; i < 3; i++ {
		if i == 2 {
			s.Annotations = nil
		}
		if err := l.reconcileReverseDNS(context.Background(), s, lb); err != nil {
			t.Fatal(err)
		}
	}
	if calls["GET "+path] != 2 || calls["PUT "+path+"/ipv4"] != 1 || calls["POST "+path+"/ipv6"] != 1 || calls["DELETE"] != 0 {
		t.Fatalf("unexpected requests: %v", calls)
	}
}

func TestReverseDNSFailures(t *testing.T) {
	lb := &govultr.LoadBalancer{ID: "lb-1", IPV6: "2001:db8::1"}
	for _, value := range []string{"a.example.com;1,b.example.com", "1:2:3:4:5,a.example.com", "invalid host"} {
		if _, err := ipv6PTRs(lb.IPV6, value); err == nil {
			t.Errorf("accepted %s", value)
		}
	}
	l, calls := newLookupTestLB(t, apiReply{http.StatusServiceUnavailable, "unavailable"})
	s := lookupTestService(map[string]string{annoReverseV4: "a.example.com"})
	if err := l.reconcileReverseDNS(context.Background(), s, lb); err == nil || calls["GET"] == 0 || calls["PUT"]+calls["POST"]+calls["DELETE"] != 0 {
		t.Fatalf("lookup failure: %v, %v", err, calls)
	}
}

func TestReverseDNSSharedOwnerConflict(t *testing.T) {
	l, calls := newLookupTestLB(t, apiReply{http.StatusOK, `{"ipv4":[]}`})
	s := lookupTestService(map[string]string{annoReverseV4: "a.example.com", annoVultrLoadBalancerLabel: "shared"})
	s.Spec.Type = v1.ServiceTypeLoadBalancer
	other := s.DeepCopy()
	other.Name, other.UID = "other", "other"
	other.Annotations[annoReverseV4] = "b.example.com"
	l.kubeClient = fake.NewClientset(s, other)
	if err := l.reconcileReverseDNS(context.Background(), s, &govultr.LoadBalancer{ID: "lb-1"}); err == nil || len(calls) != 0 {
		t.Fatalf("conflict: %v, %v", err, calls)
	}
}
