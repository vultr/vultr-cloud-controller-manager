package vultr

import (
	"context"
	"net/http"
	"strings"
	"testing"

	v1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes/fake"
)

const deleteLB1 = "DELETE /v2/load-balancers/lb-1"

func annotatedLBID(t *testing.T, l *loadbalancers, svc *v1.Service) string {
	t.Helper()
	got, err := l.kubeClient.CoreV1().Services(svc.Namespace).Get(context.Background(), svc.Name, metav1.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	return got.Annotations[annoVultrLoadBalancerID]
}

// Two Services share a load balancer by ID only: their labels differ and the IDs have a stray newline.
func TestLoadbalancers_SharedLB_PaddedID(t *testing.T) {
	departing := lookupTestService(map[string]string{annoVultrLoadBalancerID: "lb-1\n", annoVultrLoadBalancerLabel: "label-a"})
	remaining := lookupTestService(map[string]string{annoVultrLoadBalancerID: "lb-1\n", annoVultrLoadBalancerLabel: "label-b"})
	remaining.Name, remaining.UID = "svc-b", "uid-b"

	l, calls := newLookupTestLB(t,
		apiReply{http.StatusOK, `{"load_balancer":{"id":"lb-1","label":"label-a","status":"active"}}`},
		apiReply{http.StatusOK, `{"forwarding_rules":[
			{"id":"rule-80","frontend_protocol":"tcp","frontend_port":80,"backend_protocol":"tcp","backend_port":30080},
			{"id":"rule-81","frontend_protocol":"tcp","frontend_port":81,"backend_protocol":"tcp","backend_port":30081}]}`},
	)
	l.kubeClient = fake.NewClientset(departing, remaining)

	if err := l.EnsureLoadBalancerDeleted(context.Background(), "cluster", departing); err != nil {
		t.Fatal(err)
	}
	if calls[deleteLB1] != 0 {
		t.Errorf("deleted a load balancer that another Service still references: %v", calls)
	}
	if calls[deleteLB1+"/forwarding-rules/rule-80"] != 1 || calls[http.MethodDelete] != 1 {
		t.Errorf("want only the forwarding rule of the departing Service deleted, got %v", calls)
	}
}

// A padded ID is the same load balancer, so its label is not checked again, as with a clean ID.
func TestLoadbalancers_ValidateLBID_RewritesPaddedID(t *testing.T) {
	svc := lookupTestService(map[string]string{annoVultrLoadBalancerID: "lb-1\n", annoVultrLoadBalancerLabel: "label-b"})
	l, _ := newLookupTestLB(t, apiReply{http.StatusOK, `{"load_balancer":{"id":"lb-1","label":"label-a","status":"active"}}`})
	l.kubeClient = fake.NewClientset(svc)

	if err := l.setAndValidateLBIDAnnotation(context.Background(), svc, "lb-1"); err != nil {
		t.Fatal(err)
	}
	if id := annotatedLBID(t, l, svc); id != "lb-1" {
		t.Errorf("annotation is %q, want lb-1", id)
	}
}

func TestLoadbalancers_ActiveService_OutageAndRecovery(t *testing.T) {
	for name, body := range map[string]string{
		"plain 503":                    `{"error":"Service unavailable","status":503}`,
		"503 with the missing message": missingLB503,
	} {
		t.Run(name, func(t *testing.T) {
			outage := apiReply{http.StatusServiceUnavailable, body}
			// Two lookups with two attempts each fail, then the load balancer is back.
			l, calls := newLookupTestLB(t, outage, outage, outage, outage,
				apiReply{http.StatusOK, `{"load_balancer":{"id":"lb-1","label":"lb","status":"active","ipv4":"192.0.2.1"}}`})
			svc := lookupTestService(map[string]string{annoVultrLoadBalancerID: "lb-1"})
			l.kubeClient = fake.NewClientset(svc)

			checkUntouched := func(pass string) {
				t.Helper()
				if id := annotatedLBID(t, l, svc); id != "lb-1" {
					t.Errorf("%s: annotation is %q, want lb-1", pass, id)
				}
				if calls[http.MethodPost] != 0 || calls[http.MethodDelete] != 0 {
					t.Errorf("%s: unexpected create or delete calls: %v", pass, calls)
				}
			}

			if _, _, err := l.GetLoadBalancer(context.Background(), "cluster", svc); err == nil {
				t.Error("outage: GetLoadBalancer reported the load balancer as gone")
			}
			if _, err := l.EnsureLoadBalancer(context.Background(), "cluster", svc, nil); err == nil || !strings.Contains(err.Error(), "gave up after 2 attempts") {
				t.Errorf("outage: EnsureLoadBalancer: err=%v, want the exhausted retries", err)
			}
			if calls[http.MethodGet] != 4 {
				t.Fatalf("outage: got %d GET calls, want 4", calls[http.MethodGet])
			}
			checkUntouched("outage")

			status, err := l.EnsureLoadBalancer(context.Background(), "cluster", svc, nil)
			if err != nil {
				t.Fatalf("recovery: %v", err)
			}
			if len(status.Ingress) != 1 || status.Ingress[0].IP != "192.0.2.1" {
				t.Errorf("recovery: got ingress %v, want the original load balancer", status.Ingress)
			}
			checkUntouched("recovery")
		})
	}
}
