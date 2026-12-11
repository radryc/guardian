package monofs

import (
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/radryc/guardian/internal/clitoken"
	"github.com/radryc/guardian/internal/tlsxutil"
	"github.com/radryc/guardian/pkg/guardianapi"
	pb "github.com/radryc/monofs/api/proto"
	"github.com/radryc/monofs/pkg/grpcx"
	"github.com/radryc/tlsx"
	"go.opentelemetry.io/contrib/instrumentation/google.golang.org/grpc/otelgrpc"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/keepalive"
	"google.golang.org/grpc/stats"
	"google.golang.org/grpc/status"
)

const defaultClientHeartbeatInterval = 30 * time.Second
const defaultTopologyRefreshInterval = 30 * time.Second

// nodeFailureCooldown is how long a node is deprioritised after a transport
// failure. A MonoFS node restart usually takes 20-40s, but reads should keep
// trying other replicas first and then fall back to the cooling node.
const nodeFailureCooldown = 10 * time.Second

// defaultGRPCKeepaliveTime is the interval between HTTP/2 PING frames sent by
// the gRPC client to keep the underlying connection alive. It must be no
// smaller than the server's keepalive enforcement policy MinTime. The default
// gRPC Go server minimum is 5 minutes; sending PINGs more frequently causes the
// server to reply with GOAWAY ENHANCE_YOUR_CALM "too_many_pings" and tear down
// the connection, which aborts in-flight operations such as APPLY tasks.
const defaultGRPCKeepaliveTime = 5 * time.Minute

// cliBearerCreds attaches an Authorization: Bearer header on outgoing RPCs.
// A cached `guardianctl login` token wins so human CLI calls carry their SSO
// identity; otherwise the configured MonoFS token (break-glass/cluster token)
// is used. The router's gRPC authenticator requires this metadata even though
// the token is also repeated in request fields.
type cliBearerCreds struct{ fallback string }

func (c cliBearerCreds) GetRequestMetadata(_ context.Context, _ ...string) (map[string]string, error) {
	if tok := clitoken.Bearer(); tok != "" {
		return map[string]string{"authorization": "Bearer " + tok}, nil
	}
	if tok := strings.TrimSpace(c.fallback); tok != "" {
		return map[string]string{"authorization": "Bearer " + tok}, nil
	}
	return nil, nil
}

func (cliBearerCreds) RequireTransportSecurity() bool { return false }

type routerClient interface {
	UpsertGuardianPaths(ctx context.Context, in *pb.UpsertGuardianPathsRequest, opts ...grpc.CallOption) (*pb.UpsertGuardianPathsResponse, error)
	UpsertGuardianPathsStream(ctx context.Context, opts ...grpc.CallOption) (grpc.ClientStreamingClient[pb.GuardianPathWriteChunk, pb.UpsertGuardianPathsResponse], error)
	UploadWorkspaceBundle(ctx context.Context, opts ...grpc.CallOption) (grpc.ClientStreamingClient[pb.WorkspaceBundleChunk, pb.UploadWorkspaceBundleResponse], error)
	PublishWorkspace(ctx context.Context, in *pb.PublishWorkspaceRequest, opts ...grpc.CallOption) (grpc.ServerStreamingClient[pb.WorkspaceSyncEvent], error)
	DeleteGuardianPaths(ctx context.Context, in *pb.DeleteGuardianPathsRequest, opts ...grpc.CallOption) (*pb.DeleteGuardianPathsResponse, error)
	ListGuardianVersions(ctx context.Context, in *pb.ListGuardianVersionsRequest, opts ...grpc.CallOption) (*pb.ListGuardianVersionsResponse, error)
	GetGuardianVersion(ctx context.Context, in *pb.GetGuardianVersionRequest, opts ...grpc.CallOption) (*pb.GetGuardianVersionResponse, error)
	ReadGuardianPath(ctx context.Context, in *pb.ReadGuardianPathRequest, opts ...grpc.CallOption) (*pb.ReadGuardianPathResponse, error)
	SubscribeGuardianChanges(ctx context.Context, in *pb.SubscribeGuardianChangesRequest, opts ...grpc.CallOption) (grpc.ServerStreamingClient[pb.GuardianChangeEvent], error)
	RegisterClient(ctx context.Context, in *pb.RegisterClientRequest, opts ...grpc.CallOption) (*pb.RegisterClientResponse, error)
	UnregisterClient(ctx context.Context, in *pb.UnregisterClientRequest, opts ...grpc.CallOption) (*pb.UnregisterClientResponse, error)
	GetClusterInfo(ctx context.Context, in *pb.ClusterInfoRequest, opts ...grpc.CallOption) (*pb.ClusterInfoResponse, error)
	ClientHeartbeat(ctx context.Context, in *pb.ClientHeartbeatRequest, opts ...grpc.CallOption) (*pb.ClientHeartbeatResponse, error)
	GetWorkspaceSyncJob(ctx context.Context, in *pb.GetWorkspaceSyncJobRequest, opts ...grpc.CallOption) (*pb.WorkspaceSyncJob, error)
}

type ClientConfig struct {
	RouterAddr           string
	ClientID             string
	Token                string
	PrincipalID          string
	Role                 string
	BaseURL              string
	Version              string
	Hostname             string
	MountPoint           string
	UseExternalAddresses bool
	RPCTimeout           time.Duration
	Writable             bool
}

type GRPCClient struct {
	routerAddr           string
	routerHost           string
	clientID             string
	token                string
	principalID          string
	role                 string
	baseURL              string
	version              string
	hostname             string
	mountPoint           string
	useExternalAddresses bool
	rpcTimeout           time.Duration
	writable             bool
	transportCreds       credentials.TransportCredentials

	mu       sync.Mutex
	routerMu sync.Mutex

	routerConn  *grpc.ClientConn
	router      routerClient
	nodeConns   map[string]*grpc.ClientConn
	nodeClients map[string]pb.MonoFSClient
	nodeAddrs   map[string]string
	// nodeFailedUntil quarantines a node after a transport failure so reads
	// stop hammering a restarting endpoint. The connection is preserved for
	// gRPC to reconnect in the background.
	nodeFailedUntil map[string]time.Time
	lastRefresh     time.Time
	refreshTTL      time.Duration

	refreshMu  sync.Mutex
	refreshing bool

	stopHeartbeat chan struct{}
	stopOnce      sync.Once
	heartbeatWG   sync.WaitGroup
}

// RepoCommit returns the commit currently projected for a repository display
// path. It is used by in-cluster image builds so a new repository revision can
// produce a new image tag without a local checkout. Repository metadata lives
// on the storage nodes, so this reads from any node via GetRepositoryInfo.
func (c *GRPCClient) RepoCommit(ctx context.Context, displayPath string) (string, error) {
	displayPath = strings.Trim(displayPath, "/")
	if displayPath == "" {
		return "", fmt.Errorf("repository display path is required")
	}
	sum := sha256.Sum256([]byte(displayPath))
	storageID := hex.EncodeToString(sum[:])

	c.mu.Lock()
	nodes := make([]nodeTarget, 0, len(c.nodeClients))
	for id, client := range c.nodeClients {
		nodes = append(nodes, nodeTarget{id: id, client: client})
	}
	c.mu.Unlock()
	if len(nodes) == 0 {
		return "", fmt.Errorf("no monofs nodes are connected")
	}

	var lastErr error
	for _, node := range nodes {
		callCtx, cancel := c.withTimeout(ctx)
		resp, err := node.client.GetRepositoryInfo(callCtx, &pb.GetRepositoryInfoRequest{StorageId: storageID})
		cancel()
		if err != nil {
			lastErr = mapRPCError(err)
			continue
		}
		if commit := strings.TrimSpace(resp.GetCommitHash()); commit != "" {
			return commit, nil
		}
		return "", fmt.Errorf("repository %q has no commit hash", displayPath)
	}
	return "", lastErr
}

type nodeTarget struct {
	id     string
	client pb.MonoFSClient
}

// monoFSClientStatsHandler instruments MonoFS gRPC calls manually.
//
// guardiand is built with otelc, but otelc's gRPC client instrumentation keeps
// streaming spans in goroutine-local storage. A long-lived stream (the
// guardian-change subscription) never ends, so every span started later on
// that goroutine inherits its trace via SpanFromContext's GLS fallback and the
// whole process ends up in one ever-growing trace. We therefore disable
// otelc's gRPC instrumentation (see Dockerfile) and use the upstream handler,
// which ends spans deterministically. The long-lived change subscription is
// left uninstrumented on purpose: its span would only end at process shutdown.
func monoFSClientStatsHandler() stats.Handler {
	return otelgrpc.NewClientHandler(otelgrpc.WithFilter(shouldInstrumentMonoFSRPC))
}

// shouldInstrumentMonoFSRPC excludes the guardian-change subscription. Unlike
// ordinary unary RPCs and short-lived streams, that subscription stays open for
// the lifetime of the process, so tracing it would leave an end-less span in
// goroutine-local storage and re-create the process-wide trace.
func shouldInstrumentMonoFSRPC(info *stats.RPCTagInfo) bool {
	return info == nil || info.FullMethodName != pb.MonoFSRouter_SubscribeGuardianChanges_FullMethodName
}

// envValue returns the first non-empty trimmed environment value.
func envValue(keys ...string) string {
	for _, key := range keys {
		if value := strings.TrimSpace(os.Getenv(key)); value != "" {
			return value
		}
	}
	return ""
}

// monoFSTransportCredentials selects the gRPC transport for MonoFS connections.
//
// The Guardian token is always sent to the router (and embedded in node RPCs),
// so plaintext is refused unless GUARDIAN_MONOFS_ALLOW_PLAINTEXT=true is set
// explicitly. TLS is enabled by GUARDIAN_MONOFS_TLS=true (system roots) or by
// configuring a CA/client certificate/server name:
//
//	GUARDIAN_MONOFS_TLS_CA_FILE
//	GUARDIAN_MONOFS_TLS_CLIENT_CERT_FILE (or CLIENT_CERT_FILE)
//	GUARDIAN_MONOFS_TLS_CLIENT_KEY_FILE  (or CLIENT_KEY_FILE)
//	GUARDIAN_MONOFS_TLS_SERVER_NAME      (or SERVER_NAME)
//
// When STRATA_TLS_MODE is not "off", the shared STRATA_TLS_* contract supplies
// any transport setting that GUARDIAN_MONOFS_* did not provide. Plaintext
// remains refused in that mode.
func monoFSTransportCredentials() (credentials.TransportCredentials, error) {
	caFile := envValue("GUARDIAN_MONOFS_TLS_CA_FILE", "GUARDIAN_MONOFS_CA_FILE")
	certFile := envValue("GUARDIAN_MONOFS_TLS_CLIENT_CERT_FILE", "GUARDIAN_MONOFS_CLIENT_CERT_FILE", "CLIENT_CERT_FILE")
	keyFile := envValue("GUARDIAN_MONOFS_TLS_CLIENT_KEY_FILE", "GUARDIAN_MONOFS_CLIENT_KEY_FILE", "CLIENT_KEY_FILE")
	serverName := envValue("GUARDIAN_MONOFS_TLS_SERVER_NAME", "GUARDIAN_MONOFS_SERVER_NAME", "SERVER_NAME")

	tlsEnabled := false
	if raw := strings.TrimSpace(os.Getenv("GUARDIAN_MONOFS_TLS")); raw != "" {
		parsed, err := strconv.ParseBool(raw)
		if err != nil {
			return nil, fmt.Errorf("invalid GUARDIAN_MONOFS_TLS value %q: %w", raw, err)
		}
		tlsEnabled = parsed
	}
	tlsEnabled = tlsEnabled || caFile != "" || certFile != "" || keyFile != "" || serverName != ""

	allowPlaintext := false
	if raw := strings.TrimSpace(os.Getenv("GUARDIAN_MONOFS_ALLOW_PLAINTEXT")); raw != "" {
		parsed, err := strconv.ParseBool(raw)
		if err != nil {
			return nil, fmt.Errorf("invalid GUARDIAN_MONOFS_ALLOW_PLAINTEXT value %q: %w", raw, err)
		}
		allowPlaintext = parsed
	}

	// The shared STRATA_TLS_* contract is the fallback for any transport
	// setting the MonoFS-specific variables did not define.
	env, err := tlsxutil.Env()
	if err != nil {
		return nil, err
	}
	if env.Mode != tlsx.ModeOff {
		cfg := env.ClientConfig()
		if certFile != "" || keyFile != "" {
			cfg.CertFile = certFile
			cfg.KeyFile = keyFile
		} else if strings.TrimSpace(os.Getenv("STRATA_TLS_CERT_FILE")) == "" {
			// One-way TLS is valid when no workload certificate is mounted.
			if _, statErr := os.Stat(cfg.CertFile); statErr != nil {
				cfg.CertFile = ""
				cfg.KeyFile = ""
			}
		}
		if caFile != "" {
			cfg.CAFile = caFile
		}
		if serverName != "" {
			cfg.ServerName = serverName
		}
		if (cfg.CertFile == "") != (cfg.KeyFile == "") {
			return nil, fmt.Errorf("monofs: TLS client certificate and key must be configured together")
		}
		tlsCfg, err := tlsx.NewClientTLSConfig(cfg)
		if err != nil {
			return nil, fmt.Errorf("monofs: configure STRATA TLS: %w", err)
		}
		tlsCfg, err = tlsxutil.ApplyPQ(tlsCfg)
		if err != nil {
			return nil, fmt.Errorf("monofs: configure PQ TLS: %w", err)
		}
		return credentials.NewTLS(tlsCfg), nil
	}

	if !tlsEnabled {
		if allowPlaintext {
			return insecure.NewCredentials(), nil
		}
		return nil, fmt.Errorf("monofs: refusing to send the guardian token over plaintext; set GUARDIAN_MONOFS_TLS=true (or configure GUARDIAN_MONOFS_TLS_CA_FILE, or STRATA_TLS_MODE=required) — set GUARDIAN_MONOFS_ALLOW_PLAINTEXT=true only for isolated local development")
	}

	if (certFile == "") != (keyFile == "") {
		return nil, fmt.Errorf("monofs: TLS client certificate and key must be configured together")
	}

	tlsConfig := &tls.Config{
		MinVersion: tls.VersionTLS12,
		ServerName: serverName,
	}
	if caFile != "" {
		pem, err := os.ReadFile(caFile)
		if err != nil {
			return nil, fmt.Errorf("monofs: read TLS CA file %q: %w", caFile, err)
		}
		pool := x509.NewCertPool()
		if !pool.AppendCertsFromPEM(pem) {
			return nil, fmt.Errorf("monofs: TLS CA file %q contains no usable certificates", caFile)
		}
		tlsConfig.RootCAs = pool
	}
	if certFile != "" {
		cert, err := tls.LoadX509KeyPair(certFile, keyFile)
		if err != nil {
			return nil, fmt.Errorf("monofs: load TLS client certificate: %w", err)
		}
		tlsConfig.Certificates = []tls.Certificate{cert}
	}
	tlsConfig, err = tlsxutil.ApplyPQ(tlsConfig)
	if err != nil {
		return nil, fmt.Errorf("monofs: configure PQ TLS: %w", err)
	}
	return credentials.NewTLS(tlsConfig), nil
}

func dialRouter(addr string, creds credentials.TransportCredentials, token string) (*grpc.ClientConn, error) {
	return grpc.NewClient(
		addr,
		grpc.WithTransportCredentials(creds),
		grpcx.IPv4DialerOption(),
		grpc.WithPerRPCCredentials(cliBearerCreds{fallback: token}),
		grpc.WithStatsHandler(monoFSClientStatsHandler()),
		grpc.WithKeepaliveParams(keepalive.ClientParameters{
			Time:                defaultGRPCKeepaliveTime,
			Timeout:             10 * time.Second,
			PermitWithoutStream: false,
		}),
		grpc.WithDefaultCallOptions(
			grpc.MaxCallRecvMsgSize(1024*1024*1024),
			grpc.MaxCallSendMsgSize(1024*1024*1024),
		),
	)
}

const initMaxAttempts = 5

// initRetryBase is a variable so tests can shorten the backoff.
var initRetryBase = time.Second

func NewGRPCClient(ctx context.Context, cfg ClientConfig) (*GRPCClient, error) {
	if cfg.RouterAddr == "" {
		return nil, fmt.Errorf("monofs router address is required")
	}
	if cfg.ClientID == "" {
		return nil, fmt.Errorf("monofs client id is required")
	}
	if cfg.Token == "" {
		return nil, fmt.Errorf("monofs guardian token is required")
	}
	if cfg.PrincipalID == "" {
		cfg.PrincipalID = cfg.ClientID
	}
	if cfg.Role == "" {
		cfg.Role = "control-plane"
	}
	if cfg.Version == "" {
		cfg.Version = "guardian"
	}
	if cfg.RPCTimeout <= 0 {
		cfg.RPCTimeout = 10 * time.Second
	}
	if cfg.Hostname == "" {
		hostname, err := os.Hostname()
		if err != nil {
			return nil, fmt.Errorf("resolve hostname: %w", err)
		}
		cfg.Hostname = hostname
	}

	routerHost, _, err := net.SplitHostPort(cfg.RouterAddr)
	if err != nil {
		return nil, fmt.Errorf("parse monofs router address %q: %w", cfg.RouterAddr, err)
	}

	transportCreds, err := monoFSTransportCredentials()
	if err != nil {
		return nil, err
	}

	// Router pods can roll while a CLI or pusher is starting (for example when
	// credentials are patched into the deployment). Retry transient transport
	// errors instead of failing the whole command with "error reading server
	// preface: EOF" just because a new router pod was taking over.
	var lastErr error
	for attempt := 0; attempt < initMaxAttempts; attempt++ {
		if attempt > 0 {
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(initRetryBase * time.Duration(attempt)):
			}
		}

		conn, err := dialRouter(cfg.RouterAddr, transportCreds, cfg.Token)
		if err != nil {
			lastErr = fmt.Errorf("connect to monofs router: %w", err)
			continue
		}

		client := &GRPCClient{
			routerAddr:           cfg.RouterAddr,
			routerHost:           routerHost,
			clientID:             cfg.ClientID,
			token:                cfg.Token,
			principalID:          cfg.PrincipalID,
			role:                 cfg.Role,
			baseURL:              strings.TrimRight(strings.TrimSpace(cfg.BaseURL), "/"),
			version:              cfg.Version,
			hostname:             cfg.Hostname,
			mountPoint:           cfg.MountPoint,
			useExternalAddresses: cfg.UseExternalAddresses,
			rpcTimeout:           cfg.RPCTimeout,
			writable:             cfg.Writable,
			transportCreds:       transportCreds,
			routerConn:           conn,
			router:               pb.NewMonoFSRouterClient(conn),
			nodeConns:            map[string]*grpc.ClientConn{},
			nodeClients:          map[string]pb.MonoFSClient{},
			nodeAddrs:            map[string]string{},
			nodeFailedUntil:      map[string]time.Time{},
			refreshTTL:           defaultTopologyRefreshInterval,
			stopHeartbeat:        make(chan struct{}),
		}

		if err := client.refreshNodes(ctx); err != nil {
			for _, nodeConn := range client.nodeConns {
				_ = nodeConn.Close()
			}
			_ = conn.Close()
			lastErr = err
			if !isTransportUnavailable(err) {
				return nil, err
			}
			continue
		}

		heartbeatInterval, err := client.register(ctx)
		if err != nil {
			for _, nodeConn := range client.nodeConns {
				_ = nodeConn.Close()
			}
			_ = conn.Close()
			lastErr = err
			if !isTransportUnavailable(err) {
				return nil, err
			}
			continue
		}

		client.startHeartbeatLoop(heartbeatInterval)
		return client, nil
	}

	return nil, fmt.Errorf("initialize monofs client after %d attempts: %w", initMaxAttempts, lastErr)
}

func (c *GRPCClient) Close() error {
	c.stopHeartbeatLoop()

	c.mu.Lock()
	defer c.mu.Unlock()

	var errs []error
	if c.router != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		_, err := c.router.UnregisterClient(ctx, &pb.UnregisterClientRequest{
			ClientId: c.clientID,
			Reason:   "guardian shutdown",
		})
		cancel()
		if err != nil && status.Code(err) != codes.NotFound {
			errs = append(errs, err)
		}
	}
	for nodeID, conn := range c.nodeConns {
		if err := conn.Close(); err != nil {
			errs = append(errs, fmt.Errorf("close node %s: %w", nodeID, err))
		}
	}
	c.nodeAddrs = nil
	if c.routerConn != nil {
		if err := c.routerConn.Close(); err != nil {
			errs = append(errs, err)
		}
	}
	if len(errs) == 0 {
		return nil
	}
	return errors.Join(errs...)
}

func (c *GRPCClient) stopHeartbeatLoop() {
	c.stopOnce.Do(func() {
		if c.stopHeartbeat != nil {
			close(c.stopHeartbeat)
		}
		c.heartbeatWG.Wait()
	})
}

func (c *GRPCClient) UpsertPaths(ctx context.Context, token string, writes []guardianapi.PathWrite, mutationCtx guardianapi.MutationContext) (guardianapi.BatchRevision, error) {
	const maxChunkBytes = 8 * 1024 * 1024
	const maxChunkFiles = 64

	return retryRouterCall(c, ctx, func() (guardianapi.BatchRevision, error) {
		callCtx, cancel := c.withTimeout(ctx)
		defer cancel()

		stream, err := c.router.UpsertGuardianPathsStream(callCtx)
		if err != nil {
			return guardianapi.BatchRevision{}, mapRPCError(err)
		}

		var chunk []*pb.GuardianPathWrite
		var chunkBytes int
		firstChunk := true

		for i, write := range writes {
			pw := &pb.GuardianPathWrite{
				LogicalPath:       write.LogicalPath,
				Content:           write.Content,
				ExpectedVersionId: write.ExpectedVersionID,
			}
			chunk = append(chunk, pw)
			chunkBytes += len(write.Content)
			isLast := i == len(writes)-1

			if chunkBytes >= maxChunkBytes || len(chunk) >= maxChunkFiles || isLast {
				msg := &pb.GuardianPathWriteChunk{
					Writes: chunk,
					IsLast: isLast,
				}
				if firstChunk {
					msg.GuardianToken = token
					msg.Context = toProtoMutationContext(mutationCtx)
					firstChunk = false
				}
				if err := stream.Send(msg); err != nil {
					return guardianapi.BatchRevision{}, mapRPCError(err)
				}
				chunk = nil
				chunkBytes = 0
			}
		}

		resp, err := stream.CloseAndRecv()
		if err != nil {
			return guardianapi.BatchRevision{}, mapRPCError(err)
		}
		if resp != nil && !resp.GetSuccess() {
			return guardianapi.BatchRevision{}, fmt.Errorf("monofs upsert failed: %s", resp.GetMessage())
		}
		return guardianapi.BatchRevision{
			BatchRevisionID: resp.GetBatchRevisionId(),
			Files:           convertFileVersions(resp.GetVersions()),
		}, nil
	})
}

func (c *GRPCClient) DeletePaths(ctx context.Context, token string, deletes []guardianapi.PathDelete, mutationCtx guardianapi.MutationContext) (guardianapi.BatchRevision, error) {
	req := &pb.DeleteGuardianPathsRequest{
		GuardianToken: token,
		Context:       toProtoMutationContext(mutationCtx),
		Deletes:       make([]*pb.GuardianPathDelete, 0, len(deletes)),
	}
	for _, del := range deletes {
		req.Deletes = append(req.Deletes, &pb.GuardianPathDelete{
			LogicalPath:       del.LogicalPath,
			ExpectedVersionId: del.ExpectedVersionID,
		})
	}

	return retryRouterCall(c, ctx, func() (guardianapi.BatchRevision, error) {
		callCtx, cancel := c.withTimeout(ctx)
		defer cancel()
		resp, err := c.router.DeleteGuardianPaths(callCtx, req)
		if err != nil {
			return guardianapi.BatchRevision{}, mapRPCError(err)
		}
		if resp != nil && !resp.GetSuccess() {
			return guardianapi.BatchRevision{}, fmt.Errorf("monofs delete failed: %s", resp.GetMessage())
		}
		return guardianapi.BatchRevision{
			BatchRevisionID: resp.GetBatchRevisionId(),
			Files:           convertFileVersions(resp.GetTombstones()),
		}, nil
	})
}

func (c *GRPCClient) ListVersions(ctx context.Context, token, logicalPath string) ([]guardianapi.FileVersion, error) {
	return retryRouterCall(c, ctx, func() ([]guardianapi.FileVersion, error) {
		var (
			pageToken string
			out       []guardianapi.FileVersion
		)
		for {
			callCtx, cancel := c.withTimeout(ctx)
			resp, err := c.router.ListGuardianVersions(callCtx, &pb.ListGuardianVersionsRequest{
				GuardianToken: token,
				LogicalPath:   logicalPath,
				PageSize:      256,
				PageToken:     pageToken,
			})
			cancel()
			if err != nil {
				return nil, mapRPCError(err)
			}
			out = append(out, convertFileVersions(resp.GetVersions())...)
			pageToken = resp.GetNextPageToken()
			if pageToken == "" {
				return out, nil
			}
		}
	})
}

// LatestVersion fetches only the newest version record (PageSize: 1) in a
// single RPC without paginating through historical versions.
func (c *GRPCClient) LatestVersion(ctx context.Context, token, logicalPath string) (guardianapi.FileVersion, bool, error) {
	type latestResult struct {
		version guardianapi.FileVersion
		found   bool
	}
	res, err := retryRouterCall(c, ctx, func() (latestResult, error) {
		callCtx, cancel := c.withTimeout(ctx)
		defer cancel()
		resp, err := c.router.ListGuardianVersions(callCtx, &pb.ListGuardianVersionsRequest{
			GuardianToken: token,
			LogicalPath:   logicalPath,
			PageSize:      1,
		})
		if err != nil {
			return latestResult{}, mapRPCError(err)
		}
		versions := convertFileVersions(resp.GetVersions())
		if len(versions) == 0 {
			return latestResult{}, nil
		}
		return latestResult{version: versions[0], found: true}, nil
	})
	return res.version, res.found, err
}

const (
	nodeReadMaxAttempts = 3
)

// nodeReadRetryBase is a variable so tests can shorten the backoff.
var nodeReadRetryBase = 200 * time.Millisecond

// retryNodeRead runs a node-backed read against the current topology and
// retries on transport failures. A single node restart therefore does not fail
// the read as long as another replica (or the restarted node after a short
// delay) can serve it.
func retryNodeRead[T any](c *GRPCClient, ctx context.Context, fn func(context.Context, []nodeTarget) (T, error)) (T, error) {
	var zero T
	var lastErr error
	for attempt := 0; attempt < nodeReadMaxAttempts; attempt++ {
		if attempt > 0 {
			select {
			case <-ctx.Done():
				return zero, ctx.Err()
			case <-time.After(nodeReadRetryBase * time.Duration(attempt)):
			}
			_ = c.refreshNodes(ctx)
		}
		nodes, err := c.healthyNodes(ctx)
		if err != nil {
			lastErr = err
			if !isTransportUnavailable(err) {
				break
			}
			continue
		}
		result, err := fn(ctx, nodes)
		if err == nil {
			return result, nil
		}
		lastErr = err
		if !isTransportUnavailable(err) {
			return result, err
		}
	}
	return zero, lastErr
}

// StatAttr queries file size and mtime using the lightweight GetAttr RPC
// without streaming the file's content bytes over the network.
func (c *GRPCClient) StatAttr(ctx context.Context, mountPath string) (int64, time.Time, error) {
	type statResult struct {
		size    int64
		modTime time.Time
	}
	res, err := retryNodeRead(c, ctx, func(ctx context.Context, nodes []nodeTarget) (statResult, error) {
		var lastErr error
		for _, node := range nodes {
			callCtx, cancel := c.withTimeout(ctx)
			resp, err := node.client.GetAttr(callCtx, &pb.GetAttrRequest{Path: mountPath})
			cancel()
			if err != nil {
				lastErr = err
				c.invalidateNodeOnTransportError(node.id, err)
				continue
			}
			if resp != nil && resp.GetFound() {
				var modTime time.Time
				if resp.GetMtime() > 0 {
					modTime = time.Unix(resp.GetMtime(), 0).UTC()
				}
				return statResult{size: int64(resp.GetSize()), modTime: modTime}, nil
			}
		}
		if lastErr == nil || status.Code(lastErr) == codes.NotFound {
			return statResult{}, os.ErrNotExist
		}
		return statResult{}, wrapDNSHint(lastErr)
	})
	if err != nil {
		return 0, time.Time{}, err
	}
	return res.size, res.modTime, nil
}

// ReadPathVersioned returns a consistent content+version pair from the router.
func (c *GRPCClient) ReadPathVersioned(ctx context.Context, token, logicalPath string) ([]byte, guardianapi.FileVersion, bool, error) {
	type result struct {
		content []byte
		version guardianapi.FileVersion
		found   bool
	}
	res, err := retryRouterCall(c, ctx, func() (result, error) {
		callCtx, cancel := c.withTimeout(ctx)
		defer cancel()
		resp, err := c.router.ReadGuardianPath(callCtx, &pb.ReadGuardianPathRequest{
			GuardianToken: token,
			LogicalPath:   logicalPath,
		})
		if err != nil {
			return result{}, mapRPCError(err)
		}
		if !resp.GetFound() {
			return result{}, nil
		}
		return result{
			content: append([]byte(nil), resp.GetContent()...),
			version: convertFileVersion(resp.GetVersion()),
			found:   true,
		}, nil
	})
	if err != nil {
		return nil, guardianapi.FileVersion{}, false, err
	}
	return res.content, res.version, res.found, nil
}

func (c *GRPCClient) GetVersion(ctx context.Context, token, logicalPath, versionID string) (guardianapi.VersionedFile, error) {
	return retryRouterCall(c, ctx, func() (guardianapi.VersionedFile, error) {
		callCtx, cancel := c.withTimeout(ctx)
		defer cancel()
		resp, err := c.router.GetGuardianVersion(callCtx, &pb.GetGuardianVersionRequest{
			GuardianToken: token,
			LogicalPath:   logicalPath,
			VersionId:     versionID,
		})
		if err != nil {
			return guardianapi.VersionedFile{}, mapRPCError(err)
		}
		return guardianapi.VersionedFile{
			Version: convertFileVersion(resp.GetVersion()),
			Content: append([]byte(nil), resp.GetContent()...),
		}, nil
	})
}

func (c *GRPCClient) ReadFile(ctx context.Context, mountPath string) ([]byte, error) {
	return retryNodeRead(c, ctx, func(ctx context.Context, nodes []nodeTarget) ([]byte, error) {
		var lastErr error
		for _, node := range nodes {
			callCtx, cancel := c.withTimeout(ctx)
			stream, err := node.client.Read(callCtx, &pb.ReadRequest{
				Path:   mountPath,
				Offset: 0,
				Size:   0,
			})
			if err != nil {
				cancel()
				lastErr = err
				c.invalidateNodeOnTransportError(node.id, err)
				continue
			}
			content, readErr := readAll(stream)
			cancel()
			if readErr == nil {
				return content, nil
			}
			lastErr = readErr
			c.invalidateNodeOnTransportError(node.id, readErr)
		}
		if lastErr == nil || status.Code(lastErr) == codes.NotFound {
			return nil, os.ErrNotExist
		}
		return nil, wrapDNSHint(lastErr)
	})
}

func (c *GRPCClient) ListDir(ctx context.Context, mountPath string) ([]guardianapi.DirEntry, error) {
	return retryNodeRead(c, ctx, func(ctx context.Context, nodes []nodeTarget) ([]guardianapi.DirEntry, error) {
		return c.listDirFromNodes(ctx, nodes, mountPath)
	})
}

func (c *GRPCClient) listDirFromNodes(ctx context.Context, nodes []nodeTarget, mountPath string) ([]guardianapi.DirEntry, error) {
	type nodeDirResult struct {
		entries []guardianapi.DirEntry
		err     error
		success bool
	}

	readOneNode := func(node nodeTarget) nodeDirResult {
		callCtx, cancel := c.withTimeout(ctx)
		defer cancel()
		stream, err := node.client.ReadDir(callCtx, &pb.ReadDirRequest{Path: mountPath})
		if err != nil {
			c.invalidateNodeOnTransportError(node.id, err)
			if status.Code(err) != codes.NotFound {
				return nodeDirResult{err: err}
			}
			return nodeDirResult{}
		}
		var list []guardianapi.DirEntry
		for {
			entry, recvErr := stream.Recv()
			if recvErr == io.EOF {
				break
			}
			if recvErr != nil {
				c.invalidateNodeOnTransportError(node.id, recvErr)
				return nodeDirResult{entries: list, err: recvErr, success: true}
			}
			name := entry.GetName()
			if name == "" {
				continue
			}
			list = append(list, guardianapi.DirEntry{
				Name:  name,
				IsDir: entry.GetMode()&0o040000 != 0,
			})
		}
		return nodeDirResult{entries: list, success: true}
	}

	results := make([]nodeDirResult, len(nodes))
	if len(nodes) <= 1 {
		for i, node := range nodes {
			results[i] = readOneNode(node)
		}
	} else {
		var wg sync.WaitGroup
		wg.Add(len(nodes))
		for i, node := range nodes {
			i, node := i, node
			go func() {
				defer wg.Done()
				results[i] = readOneNode(node)
			}()
		}
		wg.Wait()
	}

	entries := map[string]guardianapi.DirEntry{}
	var (
		lastErr error
		success bool
	)
	for _, res := range results {
		if res.err != nil {
			lastErr = res.err
		}
		if res.success {
			success = true
		}
		for _, current := range res.entries {
			existing, ok := entries[current.Name]
			if ok && existing.IsDir {
				continue
			}
			if current.IsDir && ok {
				current.Size = existing.Size
			}
			entries[current.Name] = current
		}
	}

	if len(entries) == 0 {
		if success {
			return nil, nil
		}
		if lastErr == nil || status.Code(lastErr) == codes.NotFound {
			return nil, nil
		}
		return nil, wrapDNSHint(lastErr)
	}

	out := make([]guardianapi.DirEntry, 0, len(entries))
	for _, entry := range entries {
		out = append(out, entry)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

func (c *GRPCClient) ListDirPage(ctx context.Context, mountPath string, opts guardianapi.DirListOptions) (guardianapi.DirListPage, error) {
	entries, err := c.ListDir(ctx, mountPath)
	if err != nil {
		return guardianapi.DirListPage{}, err
	}
	return paginateDirEntries(entries, opts)
}

func paginateDirEntries(entries []guardianapi.DirEntry, opts guardianapi.DirListOptions) (guardianapi.DirListPage, error) {
	if opts.Offset < 0 {
		return guardianapi.DirListPage{}, fmt.Errorf("offset must be zero or greater")
	}
	if opts.Limit < 0 {
		return guardianapi.DirListPage{}, fmt.Errorf("limit must be zero or greater")
	}
	if opts.Offset >= len(entries) {
		return guardianapi.DirListPage{Entries: nil, NextOffset: opts.Offset, HasMore: false}, nil
	}
	end := len(entries)
	if opts.Limit > 0 && opts.Offset+opts.Limit < end {
		end = opts.Offset + opts.Limit
	}
	page := guardianapi.DirListPage{
		Entries: append([]guardianapi.DirEntry(nil), entries[opts.Offset:end]...),
	}
	if end < len(entries) {
		page.HasMore = true
		page.NextOffset = end
	} else {
		page.NextOffset = end
	}
	return page, nil
}

func (c *GRPCClient) Watch(ctx context.Context, prefixes []string) (<-chan guardianapi.ChangeEvent, error) {
	callCtx, cancel := context.WithCancel(ctx)

	stream, err := retryRouterCall(c, ctx, func() (grpc.ServerStreamingClient[pb.GuardianChangeEvent], error) {
		return c.router.SubscribeGuardianChanges(callCtx, &pb.SubscribeGuardianChangesRequest{
			GuardianToken:        c.token,
			LogicalPrefixes:      prefixes,
			IncludeInlineContent: false,
		})
	})
	if err != nil {
		cancel()
		return nil, mapRPCError(err)
	}

	out := make(chan guardianapi.ChangeEvent, 64)
	go func() {
		defer cancel()
		defer close(out)
		for {
			event, recvErr := stream.Recv()
			if recvErr == io.EOF || errors.Is(recvErr, context.Canceled) {
				return
			}
			if recvErr != nil {
				return
			}
			change := guardianapi.ChangeEvent{
				LogicalPath:     event.GetLogicalPath(),
				Type:            fromProtoChangeType(event.GetType()),
				VersionID:       event.GetVersionId(),
				BatchRevisionID: event.GetBatchRevisionId(),
				CommittedAt:     time.Unix(event.GetCommittedAt(), 0).UTC(),
			}
			select {
			case <-ctx.Done():
				return
			case out <- change:
			}
		}
	}()
	return out, nil
}

func (c *GRPCClient) buildRegisterRequest() *pb.RegisterClientRequest {
	return &pb.RegisterClientRequest{
		ClientId:   c.clientID,
		MountPoint: c.mountPoint,
		Hostname:   c.hostname,
		Writable:   c.writable,
		Version:    c.version,
		GuardianConfig: &pb.GuardianConfig{
			BaseUrl:     c.baseURL,
			AuthToken:   c.token,
			PrincipalId: c.principalID,
			Role:        c.role,
			DisplayName: c.clientID,
		},
	}
}

func registerHeartbeatInterval(resp *pb.RegisterClientResponse) (time.Duration, error) {
	if resp == nil {
		return 0, fmt.Errorf("empty register response")
	}
	if !resp.GetSuccess() {
		message := strings.TrimSpace(resp.GetMessage())
		if message == "" {
			message = "guardian client registration rejected"
		}
		return 0, errors.New(message)
	}

	interval := time.Duration(resp.GetHeartbeatIntervalMs()) * time.Millisecond
	if interval <= 0 {
		return defaultClientHeartbeatInterval, nil
	}
	return interval, nil
}

func (c *GRPCClient) register(ctx context.Context) (time.Duration, error) {
	callCtx, cancel := c.withTimeout(ctx)
	defer cancel()

	resp, err := c.router.RegisterClient(callCtx, c.buildRegisterRequest())
	if err != nil {
		return 0, fmt.Errorf("register guardian client with monofs: %w", mapRPCError(err))
	}
	heartbeatInterval, err := registerHeartbeatInterval(resp)
	if err != nil {
		return 0, fmt.Errorf("register guardian client with monofs: %w", err)
	}
	return heartbeatInterval, nil
}

func (c *GRPCClient) startHeartbeatLoop(interval time.Duration) {
	if interval <= 0 {
		interval = defaultClientHeartbeatInterval
	}

	c.heartbeatWG.Add(1)
	go func() {
		defer c.heartbeatWG.Done()

		ticker := time.NewTicker(interval)
		defer ticker.Stop()

		for {
			select {
			case <-c.stopHeartbeat:
				return
			case <-ticker.C:
				c.sendHeartbeat()
			}
		}
	}()
}

func (c *GRPCClient) sendHeartbeat() {
	callCtx, cancel := c.withTimeout(context.Background())
	defer cancel()

	resp, err := c.router.ClientHeartbeat(callCtx, &pb.ClientHeartbeatRequest{
		ClientId: c.clientID,
	})
	if err != nil {
		return
	}
	if resp.GetShouldRegister() {
		_, _ = c.register(context.Background())
	}
}

func (c *GRPCClient) healthyNodes(ctx context.Context) ([]nodeTarget, error) {
	if nodes, ok := c.cachedHealthyNodes(); ok {
		return nodes, nil
	}
	const maxRetries = 4
	const baseBackoff = 500 * time.Millisecond
	var lastErr error
	for attempt := 0; attempt < maxRetries; attempt++ {
		if attempt > 0 {
			if shouldReconnect(lastErr) {
				_ = c.reconnectRouter(ctx)
			}
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(baseBackoff * time.Duration(attempt)):
			}
		}
		if err := c.refreshNodes(ctx); err != nil {
			if ctx.Err() != nil {
				return nil, err
			}
			lastErr = err
			nodes := c.preferAvailableNodes(c.snapshotNodeTargets())
			if len(nodes) > 0 {
				return nodes, nil
			}
			continue
		}
		nodes := c.preferAvailableNodes(c.snapshotNodeTargets())
		if len(nodes) == 0 {
			lastErr = fmt.Errorf("no healthy monofs nodes available")
			continue
		}
		return nodes, nil
	}
	return nil, lastErr
}

func (c *GRPCClient) cachedHealthyNodes() ([]nodeTarget, bool) {
	ttl := c.refreshTTL
	if ttl <= 0 {
		ttl = defaultTopologyRefreshInterval
	}
	c.mu.Lock()
	fresh := !c.lastRefresh.IsZero() && time.Since(c.lastRefresh) <= ttl && len(c.nodeClients) > 0
	if !fresh {
		c.mu.Unlock()
		return nil, false
	}
	nodes := c.snapshotNodeTargetsLocked()
	c.mu.Unlock()
	nodes = c.preferAvailableNodes(nodes)
	if len(nodes) == 0 {
		return nil, false
	}
	return nodes, true
}

// preferAvailableNodes returns nodes that are not in post-failure cooldown.
// If every node is cooling down, it returns the full list: trying a node is
// better than declaring the cluster unavailable.
func (c *GRPCClient) preferAvailableNodes(nodes []nodeTarget) []nodeTarget {
	if len(nodes) == 0 {
		return nil
	}
	now := time.Now()
	c.mu.Lock()
	out := make([]nodeTarget, 0, len(nodes))
	for _, node := range nodes {
		if until, ok := c.nodeFailedUntil[node.id]; ok && now.Before(until) {
			continue
		}
		out = append(out, node)
	}
	c.mu.Unlock()
	if len(out) == 0 {
		return nodes
	}
	return out
}

func (c *GRPCClient) snapshotNodeTargets() []nodeTarget {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.snapshotNodeTargetsLocked()
}

func (c *GRPCClient) snapshotNodeTargetsLocked() []nodeTarget {
	ids := make([]string, 0, len(c.nodeClients))
	for id := range c.nodeClients {
		ids = append(ids, id)
	}
	sort.Strings(ids)

	out := make([]nodeTarget, 0, len(ids))
	for _, id := range ids {
		out = append(out, nodeTarget{id: id, client: c.nodeClients[id]})
	}
	return out
}

func (c *GRPCClient) rewriteNodeAddr(addr string) string {
	if !c.useExternalAddresses {
		return addr
	}
	ip := net.ParseIP(c.routerHost)
	if ip == nil || !ip.IsLoopback() {
		return addr
	}
	nodeHost, port, err := net.SplitHostPort(addr)
	if err != nil {
		return addr
	}
	if nodeHost == c.routerHost {
		return addr
	}
	return net.JoinHostPort(c.routerHost, port)
}

func (c *GRPCClient) refreshNodes(ctx context.Context) error {
	callCtx, cancel := c.withTimeout(ctx)
	defer cancel()

	resp, err := c.router.GetClusterInfo(callCtx, &pb.ClusterInfoRequest{
		ClientId:             c.clientID,
		UseExternalAddresses: c.useExternalAddresses,
	})
	if err != nil {
		return fmt.Errorf("fetch monofs cluster info: %w", wrapDNSHint(err))
	}

	healthy := make([]*pb.NodeInfo, 0, len(resp.GetNodes()))
	for _, node := range resp.GetNodes() {
		if node == nil || !node.GetHealthy() {
			continue
		}
		if node.GetNodeId() == "" || node.GetAddress() == "" {
			continue
		}
		healthy = append(healthy, node)
	}
	if len(healthy) == 0 {
		return fmt.Errorf("no healthy monofs nodes available")
	}

	c.mu.Lock()
	if c.nodeConns == nil {
		c.nodeConns = map[string]*grpc.ClientConn{}
	}
	if c.nodeClients == nil {
		c.nodeClients = map[string]pb.MonoFSClient{}
	}
	if c.nodeAddrs == nil {
		c.nodeAddrs = map[string]string{}
	}
	c.mu.Unlock()

	seen := map[string]struct{}{}
	connected := 0
	type staleConn struct {
		nodeID string
		conn   *grpc.ClientConn
	}
	var staleConns []staleConn
	var connectErr error

	for _, node := range healthy {
		nodeID := node.GetNodeId()
		nodeAddr := c.rewriteNodeAddr(node.GetAddress())
		seen[nodeID] = struct{}{}

		c.mu.Lock()
		conn := c.nodeConns[nodeID]
		sameAddr := conn != nil && c.nodeAddrs[nodeID] == nodeAddr
		c.mu.Unlock()

		if sameAddr {
			connected++
			continue
		}
		if conn != nil {
			staleConns = append(staleConns, staleConn{nodeID: nodeID, conn: conn})
			c.mu.Lock()
			delete(c.nodeConns, nodeID)
			delete(c.nodeClients, nodeID)
			delete(c.nodeAddrs, nodeID)
			delete(c.nodeFailedUntil, nodeID)
			c.mu.Unlock()
		}
		nodeConn, dialErr := grpc.NewClient(
			nodeAddr,
			grpc.WithTransportCredentials(c.transportCreds),
			grpcx.IPv4DialerOption(),
			grpc.WithStatsHandler(monoFSClientStatsHandler()),
			grpc.WithKeepaliveParams(keepalive.ClientParameters{
				Time:                defaultGRPCKeepaliveTime,
				Timeout:             10 * time.Second,
				PermitWithoutStream: true,
			}),
			grpc.WithDefaultCallOptions(
				grpc.MaxCallRecvMsgSize(1024*1024*1024),
				grpc.MaxCallSendMsgSize(1024*1024*1024),
			),
		)
		if dialErr != nil {
			connectErr = fmt.Errorf("connect to monofs node %s: %w", nodeID, dialErr)
			continue
		}
		c.mu.Lock()
		c.nodeConns[nodeID] = nodeConn
		c.nodeClients[nodeID] = pb.NewMonoFSClient(nodeConn)
		c.nodeAddrs[nodeID] = nodeAddr
		delete(c.nodeFailedUntil, nodeID)
		connected++
		c.mu.Unlock()
	}

	c.mu.Lock()
	for nodeID, conn := range c.nodeConns {
		if _, ok := seen[nodeID]; ok {
			continue
		}
		staleConns = append(staleConns, staleConn{nodeID: nodeID, conn: conn})
		delete(c.nodeConns, nodeID)
		delete(c.nodeClients, nodeID)
		delete(c.nodeAddrs, nodeID)
		delete(c.nodeFailedUntil, nodeID)
	}
	c.lastRefresh = time.Now()
	c.mu.Unlock()

	go func() {
		for _, sc := range staleConns {
			_ = sc.conn.Close()
		}
	}()

	if connected == 0 {
		if connectErr != nil {
			return connectErr
		}
		return fmt.Errorf("no healthy monofs nodes available")
	}
	return nil
}

func (c *GRPCClient) invalidateNodeOnTransportError(nodeID string, err error) {
	if nodeID == "" || !isTransportUnavailable(err) {
		return
	}
	c.mu.Lock()
	// Keep the connection: gRPC reconnects with its own backoff, while the
	// cooldown stops reads from selecting this node first.
	if c.nodeFailedUntil == nil {
		c.nodeFailedUntil = map[string]time.Time{}
	}
	c.nodeFailedUntil[nodeID] = time.Now().Add(nodeFailureCooldown)
	c.mu.Unlock()
	go c.tryBackgroundRefresh()
}

func (c *GRPCClient) tryBackgroundRefresh() {
	if c.router == nil {
		return
	}
	c.refreshMu.Lock()
	if c.refreshing {
		c.refreshMu.Unlock()
		return
	}
	c.refreshing = true
	c.refreshMu.Unlock()

	defer func() {
		c.refreshMu.Lock()
		c.refreshing = false
		c.refreshMu.Unlock()
	}()

	const maxAttempts = 4
	const backoff = 1 * time.Second
	for attempt := 0; attempt < maxAttempts; attempt++ {
		if attempt > 0 {
			time.Sleep(backoff * time.Duration(attempt))
		}
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		err := c.refreshNodes(ctx)
		cancel()
		if err == nil {
			return
		}
	}
}

func (c *GRPCClient) reconnectRouter(ctx context.Context) error {
	c.routerMu.Lock()
	defer c.routerMu.Unlock()

	oldConn := c.routerConn

	newConn, err := dialRouter(c.routerAddr, c.transportCreds, c.token)
	if err != nil {
		return fmt.Errorf("reconnect to monofs router: %w", err)
	}

	c.routerConn = newConn
	c.router = pb.NewMonoFSRouterClient(newConn)

	if oldConn != nil {
		_ = oldConn.Close()
	}

	callCtx, cancel := c.withTimeout(ctx)
	defer cancel()
	resp, regErr := c.router.RegisterClient(callCtx, c.buildRegisterRequest())
	if regErr != nil {
		return nil
	}
	hbInterval, hbErr := registerHeartbeatInterval(resp)
	if hbErr != nil {
		return nil
	}
	if hbInterval <= 0 {
		hbInterval = defaultClientHeartbeatInterval
	}
	return nil
}

const retryMaxAttempts = 6

// retryBackoff is a variable so tests can shorten the retry loop.
var retryBackoff = 250 * time.Millisecond

func retryRouterCall[T any](c *GRPCClient, ctx context.Context, fn func() (T, error)) (T, error) {
	var lastErr error
	for attempt := 0; attempt < retryMaxAttempts; attempt++ {
		if attempt > 0 {
			if ctx.Err() != nil {
				var zero T
				return zero, ctx.Err()
			}
			delay := retryBackoff * time.Duration(1<<min(attempt-1, 4))
			if delay > 5*time.Second {
				delay = 5 * time.Second
			}
			// Spread retry storms across concurrent reconciliation workers.
			delay += time.Duration(time.Now().UnixNano() % int64(delay/2+1))
			select {
			case <-ctx.Done():
				var zero T
				return zero, ctx.Err()
			case <-time.After(delay):
			}
			if shouldReconnect(lastErr) && !isNodeTransportError(lastErr) {
				if reconnectErr := c.reconnectRouter(ctx); reconnectErr != nil {
					lastErr = reconnectErr
					continue
				}
			}
		}
		result, err := fn()
		if err == nil {
			return result, nil
		}
		lastErr = err
		if !isTransportUnavailable(err) {
			return result, err
		}
	}
	var zero T
	return zero, lastErr
}

// shouldReconnect reports whether a failed call warrants replacing the shared
// router connection. A Canceled "client connection is closing" error means the
// connection is already going away; reconnecting here closes the fresh
// connection for every other concurrent caller and causes a reconnect storm.
func shouldReconnect(err error) bool {
	if err == nil {
		return false
	}
	if status.Code(err) == codes.Canceled {
		return false
	}
	return isTransportUnavailable(err)
}

func isTransportUnavailable(err error) bool {
	if err == nil {
		return false
	}
	code := status.Code(err)
	if code == codes.Unavailable || code == codes.DeadlineExceeded {
		return true
	}
	message := strings.ToLower(err.Error())
	if code == codes.Canceled && strings.Contains(message, "client connection is closing") {
		return true
	}
	// Node failures are often wrapped by the router as Internal ("upsert
	// guardian paths: node ..."). Treat the transport-shaped messages as
	// retryable regardless of the status code so a router-side dial failure
	// does not surface as a permanent reconciliation error.
	return strings.Contains(message, "error reading server preface") ||
		strings.Contains(message, "connection reset by peer") ||
		strings.Contains(message, "connection refused") ||
		strings.Contains(message, "no route to host") ||
		strings.Contains(message, "i/o timeout") ||
		strings.Contains(message, "dial tcp") ||
		strings.Contains(message, "transport is closing") ||
		strings.Contains(message, "unexpected eof")
}

// isNodeTransportError reports whether a failed router call actually failed
// while the router was dialing a storage node. Reconnecting the router itself
// would not help in that case.
func isNodeTransportError(err error) bool {
	if err == nil {
		return false
	}
	message := strings.ToLower(err.Error())
	return strings.Contains(message, "upsert guardian paths: node ") ||
		strings.Contains(message, "node node-") ||
		strings.Contains(message, "ingest guardian")
}

func (c *GRPCClient) withTimeout(ctx context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(ctx, c.rpcTimeout)
}

func readAll(stream grpc.ServerStreamingClient[pb.DataChunk]) ([]byte, error) {
	var content []byte
	for {
		chunk, err := stream.Recv()
		if err == io.EOF {
			return content, nil
		}
		if err != nil {
			return nil, err
		}
		content = append(content, chunk.GetData()...)
	}
}

func toProtoMutationContext(ctx guardianapi.MutationContext) *pb.GuardianMutationContext {
	return &pb.GuardianMutationContext{
		PrincipalId:   ctx.PrincipalID,
		Reason:        ctx.Reason,
		CorrelationId: ctx.CorrelationID,
	}
}

func convertFileVersions(in []*pb.GuardianFileVersion) []guardianapi.FileVersion {
	out := make([]guardianapi.FileVersion, 0, len(in))
	for _, version := range in {
		out = append(out, convertFileVersion(version))
	}
	return out
}

func convertFileVersion(in *pb.GuardianFileVersion) guardianapi.FileVersion {
	if in == nil {
		return guardianapi.FileVersion{}
	}
	return guardianapi.FileVersion{
		LogicalPath:     in.GetLogicalPath(),
		VersionID:       in.GetVersionId(),
		BatchRevisionID: in.GetBatchRevisionId(),
		ContentSHA256:   in.GetContentSha256(),
		CommittedAt:     time.Unix(in.GetCommittedAt(), 0).UTC(),
		Tombstone:       in.GetTombstone(),
		PrincipalID:     in.GetPrincipalId(),
		Reason:          in.GetReason(),
	}
}

func fromProtoChangeType(in pb.ChangeType) guardianapi.ChangeType {
	switch in {
	case pb.ChangeType_ADDED:
		return guardianapi.ChangeAdded
	case pb.ChangeType_MODIFIED:
		return guardianapi.ChangeModified
	case pb.ChangeType_DELETED:
		return guardianapi.ChangeDeleted
	default:
		return guardianapi.ChangeModified
	}
}

func mapRPCError(err error) error {
	if err == nil {
		return nil
	}
	code := status.Code(err)
	switch code {
	case codes.AlreadyExists, codes.FailedPrecondition:
		return guardianapi.ErrConflict
	case codes.NotFound:
		return os.ErrNotExist
	case codes.Unavailable:
		// The router returns Unavailable when its version record and the
		// content on the healthy replicas disagree. That is a transient
		// consistency condition (a concurrent write applied content before
		// committing its version), not a transport failure: treat it as a CAS
		// conflict so callers retry the read instead of wedging the state.
		if strings.Contains(err.Error(), "does not match version") {
			return guardianapi.ErrConflict
		}
		return wrapDNSHint(err)
	default:
		return err
	}
}

func wrapDNSHint(err error) error {
	if err == nil {
		return nil
	}
	msg := err.Error()
	if strings.Contains(msg, "name resolver") || strings.Contains(msg, "produced zero addresses") || strings.Contains(msg, "DNS resolution") {
		return fmt.Errorf("%w\n\n  DNS resolution failed for a MonoFS node.\n"+
			"  The node addresses returned by the router are K8s-internal names\n"+
			"  (e.g. node-a-external.monofs.svc.cluster.local) that cannot be resolved\n"+
			"  from outside the cluster.\n\n"+
			"  Fixes:\n"+
			"    - Pass an IP address as --monofs-router (node ports will use the same host)\n"+
			"    - Add entries to /etc/hosts for the K8s service names\n"+
			"    - Run guardianctl from inside the cluster", err)
	}
	if strings.Contains(msg, "connection refused") || strings.Contains(msg, "\"TRANSIENT_FAILURE\"") {
		return fmt.Errorf("%w\n\n  A MonoFS node is temporarily unavailable (connection refused).\n"+
			"  This usually means the node pod is restarting; the client will retry\n"+
			"  other replicas and recover automatically.", err)
	}
	return err
}
