package vultr

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/vultr/govultr/v3"
	v1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes/fake"
)

const (
	emptyLBList  = `{"load_balancers":[],"meta":{"total":0,"links":{"next":"","prev":""}}}`
	missingLB    = `{"error":"Load Balancer Subscription ID Not Found","status":404}`
	missingLB503 = `{"error":"Load Balancer Subscription ID Not Found","status":503}`
)

type apiReply struct {
	status int
	body   string
}

// newLookupTestLB runs the real govultr client against a local server that gives
// the replies to GET requests in order, repeating the last one. It counts calls
// by method and by method and path.
func newLookupTestLB(t *testing.T, replies ...apiReply) (l *loadbalancers, calls map[string]int) {
	t.Helper()
	calls = map[string]int{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls[r.Method]++
		calls[r.Method+" "+r.URL.Path]++
		w.Header().Set("Content-Type", "application/json")
		switch r.Method {
		case http.MethodGet:
			reply := replies[min(calls[r.Method], len(replies))-1]
			w.WriteHeader(reply.status)
			_, _ = w.Write([]byte(reply.body))
		case http.MethodPost:
			w.WriteHeader(http.StatusAccepted)
			_, _ = w.Write([]byte(`{"load_balancer":{"id":"lb-new","status":"active"}}`))
		default:
			w.WriteHeader(http.StatusNoContent)
		}
	}))
	t.Cleanup(srv.Close)

	client := govultr.NewClient(nil)
	if err := client.SetBaseURL(srv.URL); err != nil {
		t.Fatal(err)
	}
	client.SetRetryLimit(1)
	client.SetRateLimit(time.Millisecond)

	return newLoadbalancers(client, "ewr").(*loadbalancers), calls
}

func lookupTestService(annotations map[string]string) *v1.Service {
	return &v1.Service{
		ObjectMeta: metav1.ObjectMeta{Name: "svc", Namespace: v1.NamespaceDefault, UID: "uid", Annotations: annotations},
		Spec:       v1.ServiceSpec{Ports: []v1.ServicePort{{Protocol: v1.ProtocolTCP, Port: 80, NodePort: 30080}}},
	}
}

func TestLoadbalancers_LookupByID(t *testing.T) {
	tests := []struct {
		name  string
		reply apiReply
		gone  bool
	}{
		{"404 with the missing message", apiReply{http.StatusNotFound, missingLB}, true},
		{"404 with the missing message in another case", apiReply{http.StatusNotFound, `{"error":"Load balancer subscription ID not found","status":404}`}, true},
		{"404 with other wording", apiReply{http.StatusNotFound, `{"error":"Not found","status":404}`}, false},
		{"404 with HTML", apiReply{http.StatusNotFound, "<html><body>404 Not Found</body></html>"}, false},
		{"404 without a body", apiReply{http.StatusNotFound, ""}, false},
		{"400 with the missing message", apiReply{http.StatusBadRequest, missingLB}, false},
		{"403 with the missing message", apiReply{http.StatusForbidden, missingLB}, false},
		{"503 with the missing message", apiReply{http.StatusServiceUnavailable, missingLB503}, false},
		{"401", apiReply{http.StatusUnauthorized, `{"error":"Unauthorized IP address: 192.0.2.1","status":401}`}, false},
		{"unrelated not found", apiReply{http.StatusForbidden, `{"error":"User not found","status":403}`}, false},
		{"429", apiReply{http.StatusTooManyRequests, `{"error":"Rate limit exceeded","status":429}`}, false},
		{"500", apiReply{http.StatusInternalServerError, `{"error":"Internal server error","status":500}`}, false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			l, calls := newLookupTestLB(t, tt.reply)
			svc := lookupTestService(map[string]string{annoVultrLoadBalancerID: "lb-1"})

			_, exists, err := l.GetLoadBalancer(context.Background(), "cluster", svc)
			if exists || (err == nil) != tt.gone {
				t.Errorf("GetLoadBalancer: exists=%v err=%v, want gone=%v", exists, err, tt.gone)
			}
			if err := l.EnsureLoadBalancerDeleted(context.Background(), "cluster", svc); (err == nil) != tt.gone {
				t.Errorf("EnsureLoadBalancerDeleted: err=%v, want gone=%v", err, tt.gone)
			}
			if _, err := l.EnsureLoadBalancer(context.Background(), "cluster", svc, nil); err == nil {
				t.Error("EnsureLoadBalancer: expected an error")
			}
			if calls[http.MethodPost] != 0 || calls[http.MethodDelete] != 0 {
				t.Errorf("unexpected create or delete calls: %v", calls)
			}
		})
	}
}

// An unusable ID says nothing about the load balancer, so the Service must stay until it is corrected.
func TestLoadbalancers_LookupByID_UnusableID(t *testing.T) {
	for _, id := range []string{"%zz", "ab\ncd", "", " \n", "?x", "lb-1/forwarding-rules"} {
		t.Run(strconv.Quote(id), func(t *testing.T) {
			l, calls := newLookupTestLB(t, apiReply{http.StatusOK, emptyLBList})
			svc := lookupTestService(map[string]string{annoVultrLoadBalancerID: id})

			_, _, getErr := l.GetLoadBalancer(context.Background(), "cluster", svc)
			_, ensureErr := l.EnsureLoadBalancer(context.Background(), "cluster", svc, nil)
			for call, err := range map[string]error{
				"GetLoadBalancer":           getErr,
				"EnsureLoadBalancer":        ensureErr,
				"UpdateLoadBalancer":        l.UpdateLoadBalancer(context.Background(), "cluster", svc, nil),
				"EnsureLoadBalancerDeleted": l.EnsureLoadBalancerDeleted(context.Background(), "cluster", svc),
			} {
				if err == nil || !strings.Contains(err.Error(), annoVultrLoadBalancerID) {
					t.Errorf("%s: err=%v, want one that names the annotation", call, err)
				}
			}
			if len(calls) != 0 {
				t.Errorf("unexpected API calls: %v", calls)
			}
		})
	}
}

// A stray newline in the annotation must not leave a running load balancer behind.
func TestLoadbalancers_LookupByID_TrimsWhitespace(t *testing.T) {
	l, calls := newLookupTestLB(t, apiReply{http.StatusOK, `{"load_balancer":{"id":"lb-1","status":"active"}}`})
	svc := lookupTestService(map[string]string{annoVultrLoadBalancerID: "lb-1\n"})

	if err := l.EnsureLoadBalancerDeleted(context.Background(), "cluster", svc); err != nil {
		t.Fatal(err)
	}
	if calls[http.MethodDelete] != 1 {
		t.Errorf("got %d delete calls, want 1", calls[http.MethodDelete])
	}
}

func TestLoadbalancers_LookupByID_Unreachable(t *testing.T) {
	l, _ := newLookupTestLB(t, apiReply{http.StatusOK, emptyLBList})
	if err := l.client.SetBaseURL("http://127.0.0.1:1"); err != nil {
		t.Fatal(err)
	}
	svc := lookupTestService(map[string]string{annoVultrLoadBalancerID: "lb-1"})

	if err := l.EnsureLoadBalancerDeleted(context.Background(), "cluster", svc); err == nil {
		t.Error("expected an error when the API cannot be reached")
	}
}

func TestLoadbalancers_ValidateLBID(t *testing.T) {
	tests := []struct {
		name    string
		reply   apiReply
		cleared bool
	}{
		{"404 with the missing message clears the annotation", apiReply{http.StatusNotFound, missingLB}, true},
		{"404 with other wording keeps the annotation", apiReply{http.StatusNotFound, `{"error":"x","status":404}`}, false},
		{"404 without a body keeps the annotation", apiReply{http.StatusNotFound, ""}, false},
		{"503 with the missing message keeps the annotation", apiReply{http.StatusServiceUnavailable, missingLB503}, false},
		{"401 keeps the annotation", apiReply{http.StatusUnauthorized, `{"error":"x","status":401}`}, false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			l, _ := newLookupTestLB(t, tt.reply)
			svc := lookupTestService(map[string]string{annoVultrLoadBalancerID: "lb-1"})
			l.kubeClient = fake.NewClientset(svc)

			err := l.setAndValidateLBIDAnnotation(context.Background(), svc, "lb-2")
			var recreate *LBRecreationNeededError
			if err == nil || errors.As(err, &recreate) != tt.cleared {
				t.Errorf("err=%v, want recreation error=%v", err, tt.cleared)
			}

			got, err := l.kubeClient.CoreV1().Services(svc.Namespace).Get(context.Background(), svc.Name, metav1.GetOptions{})
			if err != nil {
				t.Fatal(err)
			}
			if _, kept := got.Annotations[annoVultrLoadBalancerID]; kept == tt.cleared {
				t.Errorf("annotation kept=%v, want cleared=%v", kept, tt.cleared)
			}
		})
	}
}

// The first list (default name) fails and the second (label) finds nothing.
func TestLoadbalancers_LookupByName_FirstListFails(t *testing.T) {
	replies := []apiReply{
		{http.StatusUnauthorized, `{"error":"Unauthorized","status":401}`},
		{http.StatusOK, emptyLBList},
	}
	svc := lookupTestService(map[string]string{annoVultrLoadBalancerLabel: "custom"})

	t.Run("delete reports the error", func(t *testing.T) {
		l, _ := newLookupTestLB(t, replies...)
		if err := l.EnsureLoadBalancerDeleted(context.Background(), "cluster", svc); err == nil {
			t.Error("expected the list error")
		}
	})

	t.Run("no second load balancer is created", func(t *testing.T) {
		l, calls := newLookupTestLB(t, replies...)
		l.kubeClient = fake.NewClientset(svc)
		if _, err := l.EnsureLoadBalancer(context.Background(), "cluster", svc, nil); err == nil {
			t.Error("expected the list error")
		}
		if calls[http.MethodPost] != 0 {
			t.Errorf("created %d load balancers", calls[http.MethodPost])
		}
	})
}
