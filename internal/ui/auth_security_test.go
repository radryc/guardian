package ui

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	displaypkg "github.com/radryc/guardian/internal/display"
	"github.com/radryc/guardian/internal/store/memory"
	coreauthz "github.com/radryc/monofs/pkg/authz"
)

func TestRequireAuthenticationProtectsReadsAndMutations(t *testing.T) {
	srv := newSecurityTestServer(t, Options{RequireAuthentication: true})
	cases := []struct {
		method string
		path   string
	}{
		{http.MethodGet, "/api/partitions"},
		{http.MethodGet, "/api/overview"},
		{http.MethodGet, "/api/pushers"},
		{http.MethodGet, "/api/sets"},
		{http.MethodGet, "/api/aws/unmanaged"},
		{http.MethodPost, "/api/pushers"},
		{http.MethodPut, "/api/partitions/demo/bundle"},
		{http.MethodPost, "/api/partitions/demo/reconcile"},
	}
	for _, tc := range cases {
		t.Run(tc.method+" "+tc.path, func(t *testing.T) {
			req := httptest.NewRequest(tc.method, tc.path, strings.NewReader(`{}`))
			req.RemoteAddr = "203.0.113.10:1234"
			rec := httptest.NewRecorder()
			srv.ServeHTTP(rec, req)
			if rec.Code != http.StatusUnauthorized {
				t.Fatalf("status = %d, want 401 (body=%s)", rec.Code, rec.Body.String())
			}
		})
	}
}

func TestRequireAuthenticationKeepsPublicEndpointsWorking(t *testing.T) {
	srv := newSecurityTestServer(t, Options{RequireAuthentication: true})
	cases := []struct {
		path string
		want int
	}{
		{"/health", http.StatusOK},
		{"/", http.StatusOK},
		{"/static/app.js", http.StatusOK},
		{"/api/me", http.StatusOK},
		{"/api/v1/status/buildinfo", http.StatusOK},
	}
	for _, tc := range cases {
		req := httptest.NewRequest(http.MethodGet, tc.path, nil)
		req.RemoteAddr = "203.0.113.10:1234"
		rec := httptest.NewRecorder()
		srv.ServeHTTP(rec, req)
		if rec.Code != tc.want {
			t.Fatalf("GET %s status = %d, want %d (body=%s)", tc.path, rec.Code, tc.want, rec.Body.String())
		}
	}
}

func TestRequireAuthenticationDeniesUnprivilegedReadsAndAllowsAdminGroup(t *testing.T) {
	store := memory.New()
	srv, err := New(Options{RequireAuthentication: true, Store: store, PrincipalID: "test", AdminGroups: []string{"platform-admins"}})
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	unprivileged := coreauthz.ContextWithIdentity(context.Background(), coreauthz.Identity{Subject: "user-1", Email: "user@example.com"})
	read := httptest.NewRequest(http.MethodGet, "/api/partitions", nil).WithContext(unprivileged)
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, read)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("unprivileged read status = %d, want 403 (body=%s)", rec.Code, rec.Body.String())
	}
	mutation := httptest.NewRequest(http.MethodPost, "/api/pushers", strings.NewReader(`{}`)).WithContext(unprivileged)
	mutation.RemoteAddr = "203.0.113.10:1234"
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, mutation)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("unprivileged mutation status = %d, want 403 (body=%s)", rec.Code, rec.Body.String())
	}

	admin := coreauthz.ContextWithIdentity(context.Background(), coreauthz.Identity{Subject: "admin-1", Email: "admin@example.com", Groups: []string{"platform-admins"}})
	read = httptest.NewRequest(http.MethodGet, "/api/partitions", nil).WithContext(admin)
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, read)
	if rec.Code != http.StatusOK {
		t.Fatalf("admin-group read status = %d, want 200 (body=%s)", rec.Code, rec.Body.String())
	}
}

func TestDisplayBundleRejectsLoopbackWithoutToken(t *testing.T) {
	store := memory.New()
	srv, err := New(Options{
		RequireAuthentication:   true,
		AllowUnpolicedMutations: true,
		Store:                   store,
		PrincipalID:             "test",
		DisplayProfiles:         displaypkg.NewService(store),
		AccessPolicyToken:       "service-token",
	})
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	req := httptest.NewRequest(http.MethodGet, "/api/display-profiles/bundle", nil)
	req.RemoteAddr = "127.0.0.1:1234"
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code == http.StatusOK {
		t.Fatalf("loopback display bundle request unexpectedly succeeded: %s", rec.Body.String())
	}
	if srv.CanReadDisplayBundle(req) {
		t.Fatal("loopback request must not be authorized to read display bundle")
	}

	authed := httptest.NewRequest(http.MethodGet, "/api/display-profiles/bundle", nil)
	authed.RemoteAddr = "203.0.113.10:1234"
	authed.Header.Set("Authorization", "Bearer service-token")
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, authed)
	if rec.Code != http.StatusOK {
		t.Fatalf("service-token display bundle status = %d, want 200 (body=%s)", rec.Code, rec.Body.String())
	}
}

func TestDisplayBundleLoopbackEscapeHatchDoesNotAuthorize(t *testing.T) {
	store := memory.New()
	srv, err := New(Options{
		RequireAuthentication:   true,
		AllowLoopbackAnonymous:  true,
		AllowUnpolicedMutations: true,
		Store:                   store,
		PrincipalID:             "test",
		DisplayProfiles:         displaypkg.NewService(store),
		AccessPolicyToken:       "service-token",
	})
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	req := httptest.NewRequest(http.MethodGet, "/api/display-profiles/bundle", nil)
	req.RemoteAddr = "127.0.0.1:1234"
	if srv.CanReadDisplayBundle(req) {
		t.Fatal("loopback must not satisfy display bundle authorization")
	}
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code == http.StatusOK {
		t.Fatalf("loopback display bundle status = 200, want denial: %s", rec.Body.String())
	}
}

func TestInternalTokenKeepsRunbookAndSupplyChainMachineAccess(t *testing.T) {
	srv := newSecurityTestServer(t, Options{RequireAuthentication: true, AccessPolicyToken: "internal-token"})
	for _, tc := range []struct {
		method string
		path   string
	}{
		{http.MethodPost, "/api/runbooks/demo/run"},
		{http.MethodGet, "/api/supplychain/policy"},
	} {
		req := httptest.NewRequest(tc.method, tc.path, nil)
		req.RemoteAddr = "203.0.113.10:1234"
		req.Header.Set("X-Guardian-Internal-Token", "internal-token")
		if !srv.checkUIAuth(httptest.NewRecorder(), req) {
			t.Fatalf("%s %s with internal token must pass UI auth", tc.method, tc.path)
		}
		bad := httptest.NewRequest(tc.method, tc.path, nil)
		bad.RemoteAddr = "203.0.113.10:1234"
		bad.Header.Set("X-Guardian-Internal-Token", "wrong")
		if srv.checkUIAuth(httptest.NewRecorder(), bad) {
			t.Fatalf("%s %s with wrong internal token must not pass UI auth", tc.method, tc.path)
		}
	}
}
