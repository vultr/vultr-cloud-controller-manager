package vultr

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/vultr/govultr/v3"
	"k8s.io/client-go/kubernetes/fake"
)

func TestReservedIPCreateOnly(t *testing.T) {
	const id = "11111111-2222-4333-8444-555555555555"
	svc := lookupTestService(map[string]string{annoVultrReservedIP: " " + id + " "})
	l, _ := newLookupTestLB(t)
	l.kubeClient = fake.NewClientset(svc)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
		}
		switch r.Method {
		case http.MethodPost:
			if body["reserved_ipv4"] != id {
				t.Errorf("missing reservation: %v", body)
			}
			if _, err := fmt.Fprint(w, `{"load_balancer":{"id":"lb-1","status":"active","ipv4":"192.0.2.1"}}`); err != nil {
				t.Error(err)
			}
		case http.MethodPatch:
			if _, ok := body["reserved_ipv4"]; ok {
				t.Error("reservation on update")
			}
			w.WriteHeader(http.StatusNoContent)
		default:
			t.Errorf("unexpected %s", r.Method)
		}
	}))
	defer srv.Close()
	if err := l.client.SetBaseURL(srv.URL); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if _, err := l.createNewLoadBalancer(ctx, "cluster", svc, nil); err != nil {
		t.Fatal(err)
	}
	svc.Annotations[annoVultrLoadBalancerID] = "lb-1"
	if err := l.updateLoadBalancerWithLB(ctx, "cluster", svc, nil, &govultr.LoadBalancer{ID: "lb-1"}); err != nil {
		t.Fatal(err)
	}
}

func TestInvalidReservationDoesNotCreate(t *testing.T) {
	for _, value := range []string{"", "192.0.2.1"} {
		l, calls := newLookupTestLB(t)
		svc := lookupTestService(map[string]string{annoVultrReservedIP: value})
		if _, err := l.createNewLoadBalancer(context.Background(), "cluster", svc, nil); err == nil || len(calls) != 0 {
			t.Errorf("%q: err=%v calls=%v", value, err, calls)
		}
	}
}
