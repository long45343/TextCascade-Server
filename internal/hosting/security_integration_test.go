package hosting_test

import (
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/long45343/TextCascade-Server/internal/auth"
	"github.com/long45343/TextCascade-Server/internal/config"
	syncserver "github.com/long45343/TextCascade-Server/internal/sync"
	"github.com/long45343/TextCascade-Server/internal/users"
)

func TestReplaceUserLookupKicksDisabledAndRevokedActiveConnections(t *testing.T) {
	fixture := newIntegrationFixture(t, nil)
	base := "http://" + fixture.s.Authority
	tokenAlice := loginHTTP(t, insecureHTTPClient(), base, "alice", "password123")

	ws := dialWS(t, fixture.s.wsURL, tokenAlice)
	defer closeWS(t, ws)
	sendJSONWS(t, ws, helloMessage("client-1", "Device 1", 0, ""))
	_ = receiveJSONWS(t, ws) // welcome

	// 模拟 user revoke-tokens / user passwd 后热重载：TokenVersion 变为 2。
	fixture.srv.ReplaceUserLookup(&users.UsersFile{
		NextTokenVersion: 3,
		Users: []users.UserRecord{
			{Username: "alice", PasswordHash: fixtureValidHash, TokenVersion: 2, Disabled: false},
			{Username: "bob", PasswordHash: fixtureValidHash, TokenVersion: 1, Disabled: false},
		},
	})

	// 原连接应收到 bye/close 并断开。
	res := receiveByeOrClose(t, ws)
	if res[0] == "bye" {
		assert.Equal(t, "credentials_revoked", res[1])
	}
	require.NoError(t, ws.SetReadDeadline(time.Now().Add(3*time.Second)))
	_, _, err := ws.ReadMessage()
	assert.Error(t, err, "revoked connection should be closed")
}

func TestScanHeartbeatsKicksExpiredTokenConnection(t *testing.T) {
	fixture := newNetworkFixture(t, func(cfg *config.RuntimeConfig) {
		cfg.Limits.SnapshotWindowSeconds = 0
	})
	server := fixture.start(t)
	defer server.stop()

	tokenSvc, err := auth.NewTokenService(fixture.cfg.TokenSecret)
	require.NoError(t, err)
	now := time.Now().UTC()
	shortToken := tokenSvc.Create(fixture.f.Users[0], now, 2*time.Second).CompactToken

	ws := dialWSS(t, server.wssURL, shortToken, "exp-client", 0, "")
	defer closeWS(t, ws)
	_ = receiveJSONWS(t, ws) // welcome

	// 触发未来时间点心跳扫描（模拟 token 到期）。
	server.srv.ScanHeartbeats(now.Add(5 * time.Second))

	res := receiveByeOrClose(t, ws)
	if res[0] == "bye" {
		assert.Equal(t, "token_expired", res[1])
	}
	require.NoError(t, ws.SetReadDeadline(time.Now().Add(3*time.Second)))
	_, _, err = ws.ReadMessage()
	assert.Error(t, err, "expired token connection should be closed")
}

func TestPerUserWebSocketConnectionLimitAndRelease(t *testing.T) {
	fixture := newIntegrationFixture(t, nil)
	base := "http://" + fixture.s.Authority
	token := loginHTTP(t, insecureHTTPClient(), base, "alice", "password123")

	conns := make([]*websocket.Conn, 0, syncserver.MaxUserConnections)
	for i := 0; i < syncserver.MaxUserConnections; i++ {
		ws := dialWS(t, fixture.s.wsURL, token)
		sendJSONWS(t, ws, helloMessage("c-"+itoaU64(uint64(i)), "Dev", 0, ""))
		_ = receiveJSONWS(t, ws)
		conns = append(conns, ws)
	}
	defer func() {
		for _, c := range conns {
			_ = c.Close()
		}
	}()

	// 第 17 条应被拒绝（HTTP 503）。
	dialer := websocket.Dialer{HandshakeTimeout: 3 * time.Second, Subprotocols: []string{"textcascade.v1"}}
	header := http.Header{"Authorization": {"Bearer " + token}}
	_, resp, err := dialer.Dial(fixture.s.wsURL, header)
	require.Error(t, err)
	if resp != nil {
		defer resp.Body.Close()
		assert.Equal(t, http.StatusServiceUnavailable, resp.StatusCode)
	}

	// 关闭一条后释放槽位，应恢复可连。
	_ = conns[0].Close()
	conns = conns[1:]
	require.Eventually(t, func() bool {
		c, resp2, err2 := dialer.Dial(fixture.s.wsURL, header)
		if resp2 != nil && resp2.Body != nil {
			_ = resp2.Body.Close()
		}
		if err2 == nil {
			_ = c.Close()
			return true
		}
		return false
	}, 3*time.Second, 50*time.Millisecond)
}

func TestWebSocketOriginCheck(t *testing.T) {
	fixture := newIntegrationFixture(t, func(cfg *config.RuntimeConfig) {
		cfg.Server.AllowedOrigins = []string{"https://trusted.example"}
	})
	base := "http://" + fixture.s.Authority
	token := loginHTTP(t, insecureHTTPClient(), base, "alice", "password123")

	dialer := websocket.Dialer{HandshakeTimeout: 3 * time.Second, Subprotocols: []string{"textcascade.v1"}}

	// 恶意 Origin 应返回 403。
	badHeader := http.Header{
		"Authorization": {"Bearer " + token},
		"Origin":        {"https://evil.example"},
	}
	_, resp, err := dialer.Dial(fixture.s.wsURL, badHeader)
	require.Error(t, err)
	require.NotNil(t, resp)
	_ = resp.Body.Close()
	assert.Equal(t, http.StatusForbidden, resp.StatusCode)

	// 白名单 Origin 应放行。
	goodHeader := http.Header{
		"Authorization": {"Bearer " + token},
		"Origin":        {"https://trusted.example"},
	}
	ws, resp2, err2 := dialer.Dial(fixture.s.wsURL, goodHeader)
	if resp2 != nil && resp2.Body != nil {
		_ = resp2.Body.Close()
	}
	require.NoError(t, err2)
	_ = ws.Close()
}

func TestShutdownHasHardTimeoutWhenClientDoesNotAckCloseAndFlushesState(t *testing.T) {
	fixture := newNetworkFixture(t, func(cfg *config.RuntimeConfig) {
		cfg.Limits.SnapshotWindowSeconds = 0
	})
	server := fixture.start(t)

	token := networkLogin(t, server.Authority)
	// 建立连接但不读帧（模拟死机客户端不响应 Close 帧）。
	ws := dialWSS(t, server.wssURL, token, "silent-client", 0, "")
	defer func() { _ = ws.Close() }()
	_ = receiveJSONWS(t, ws) // welcome

	sendJSONWS(t, ws, `{"type":"clip","id":"c-flush","payload":"must-flush","encrypted":false,"hash":"h1"}`)
	_ = receiveJSONWS(t, ws) // clip_ack

	start := time.Now()
	server.stop()
	elapsed := time.Since(start)

	assert.Less(t, elapsed, 4*time.Second, "shutdown must not hang on unresponsive client")
	_, statErr := os.Stat(filepath.Clean(fixture.statePath))
	assert.NoError(t, statErr, "state file must be flushed even after close handshake timeout")
}
