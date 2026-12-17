package observed

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestObservedClientRejectsUnsafeBaseURL(t *testing.T) {
	client := NewClient("http://127.0.0.1:19090", "", time.Second)
	_, err := client.ListStacks(context.Background(), "123", "eu-west-1")
	if err == nil {
		t.Fatal("expected loopback observed API URL to be rejected")
	}
	for _, leaked := range []string{"127.0.0.1", "19090", "http://"} {
		if strings.Contains(err.Error(), leaked) {
			t.Fatalf("error leaked target detail %q: %s", leaked, err)
		}
	}
}

func TestObservedClientSanitizesTransportAndStatusErrors(t *testing.T) {
	client := NewClient("http://pusher.internal:19090", "", time.Second)
	client.HTTP = &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
		return nil, errors.New("dial tcp secret-internal.cluster:6379: connection refused")
	})}
	_, err := client.ListStacks(context.Background(), "123", "eu-west-1")
	if err == nil {
		t.Fatal("expected transport error")
	}
	for _, leaked := range []string{"secret-internal", "6379", "dial tcp", "pusher.internal", "connection refused"} {
		if strings.Contains(err.Error(), leaked) {
			t.Fatalf("error leaked sensitive detail %q: %s", leaked, err)
		}
	}

	client.HTTP = &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode: http.StatusUnauthorized,
			Body:       http.NoBody,
			Header:     make(http.Header),
		}, nil
	})}
	_, err = client.ListStacks(context.Background(), "123", "eu-west-1")
	if err == nil {
		t.Fatal("expected status error")
	}
	if strings.Contains(err.Error(), "401") {
		t.Fatalf("error leaked upstream status: %s", err)
	}
}
