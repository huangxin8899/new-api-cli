package cmd

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"net/http"
	"strings"
	"testing"
)

func TestTokenAutoGroupsCommand(t *testing.T) {
	site := newMockSite(t, map[string]http.HandlerFunc{
		"/api/token/auto-groups": func(w http.ResponseWriter, r *http.Request) {
			ok(w, map[string]any{"groups": []string{"default", "vip"}, "max_count": 3})
		},
	})
	stdout, stderr, code := run(t, site, "token", "auto-groups")
	if code != 0 {
		t.Fatalf("期望成功，得到 code=%d stderr=%s", code, stderr)
	}
	env := envelope(t, stdout)
	data := env["data"].(map[string]any)
	if data["max_count"].(float64) != 3 {
		t.Fatalf("max_count 不对: %v", data)
	}
	if got := site.recorded()[0].Path; got != "/api/token/auto-groups" {
		t.Fatalf("路径不对: %s", got)
	}
}

func TestRedemptionDeleteBatch(t *testing.T) {
	site := newMockSite(t, map[string]http.HandlerFunc{
		"/api/redemption/batch": func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodPost {
				t.Errorf("期望 POST，得到 %s", r.Method)
			}
			ok(w, 2)
		},
	})
	// 没有 --yes 必须先被本地门禁拦下，且不发出请求。
	_, _, code := run(t, site, "redemption", "delete-batch", "1", "2")
	if code == 0 {
		t.Fatal("缺少 --yes 时不应成功")
	}
	if len(site.recorded()) != 0 {
		t.Fatalf("确认前不应发请求: %+v", site.recorded())
	}

	stdout, stderr, code := run(t, site, "redemption", "delete-batch", "1", "2", "--yes")
	if code != 0 {
		t.Fatalf("期望成功，得到 code=%d stderr=%s", code, stderr)
	}
	var body struct {
		IDs []int `json:"ids"`
	}
	if err := json.Unmarshal([]byte(site.recorded()[0].Body), &body); err != nil {
		t.Fatalf("请求体不是 JSON: %v", err)
	}
	if len(body.IDs) != 2 || body.IDs[0] != 1 || body.IDs[1] != 2 {
		t.Fatalf("ids 不对: %v", body.IDs)
	}
	env := envelope(t, stdout)
	if env["data"].(float64) != 2 {
		t.Fatalf("返回值不对: %v", env)
	}
}

func TestAuditSelfFilters(t *testing.T) {
	site := newMockSite(t, map[string]http.HandlerFunc{
		"/api/audit/self": func(w http.ResponseWriter, r *http.Request) {
			page(w, []any{map[string]any{"id": 1, "action": "login", "success": true}}, 1, 1, 20)
		},
	})
	_, stderr, code := run(t, site, "audit", "self", "--since", "24h", "--category", "access_token", "--success", "false")
	if code != 0 {
		t.Fatalf("期望成功，得到 code=%d stderr=%s", code, stderr)
	}
	q := site.recorded()[0].Query
	for _, want := range []string{"category=access_token", "success=false", "start_timestamp="} {
		if !strings.Contains(q, want) {
			t.Fatalf("查询参数缺少 %s: %s", want, q)
		}
	}
	if strings.Contains(q, "username=") {
		t.Fatalf("self 视角不应发送 username: %s", q)
	}
}

func TestLogExportStripsFooter(t *testing.T) {
	site := newMockSite(t, map[string]http.HandlerFunc{
		"/api/log/export": func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/x-ndjson")
			_, _ = w.Write([]byte(`{"id":1,"model_name":"a"}` + "\n" +
				`{"id":2,"model_name":"b"}` + "\n" +
				`{"success":true,"message":"","data":{"count":2}}` + "\n"))
		},
	})
	stdout, stderr, code := run(t, site, "log", "export", "--since", "24h")
	if code != 0 {
		t.Fatalf("期望成功，得到 code=%d stderr=%s", code, stderr)
	}
	if strings.Contains(stdout, "success") {
		t.Fatalf("不应把结果信封写进 stdout: %q", stdout)
	}
	lines := strings.Split(strings.TrimSpace(stdout), "\n")
	if len(lines) != 2 {
		t.Fatalf("期望 2 行数据，得到 %d 行: %q", len(lines), stdout)
	}
}

func TestRequestPolicySet(t *testing.T) {
	site := newMockSite(t, map[string]http.HandlerFunc{
		"/api/option/request_policy": func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodPatch {
				t.Errorf("期望 PATCH，得到 %s", r.Method)
			}
			ok(w, map[string]any{"options": map[string]string{"RetryTimes": "2"}})
		},
	})
	_, stderr, code := run(t, site, "option", "request-policy", "set", "RetryTimes=2", "--yes")
	if code != 0 {
		t.Fatalf("期望成功，得到 code=%d stderr=%s", code, stderr)
	}
	var body struct {
		Options map[string]string `json:"options"`
	}
	if err := json.Unmarshal([]byte(site.recorded()[0].Body), &body); err != nil {
		t.Fatalf("请求体不是 JSON: %v", err)
	}
	if body.Options["RetryTimes"] != "2" {
		t.Fatalf("options 不对: %v", body.Options)
	}
}

func TestChannelPriorityMove(t *testing.T) {
	site := newMockSite(t, map[string]http.HandlerFunc{
		"/api/channel/priority/order": func(w http.ResponseWriter, r *http.Request) {
			ok(w, map[string]any{"revision": "rev1", "items": []any{}, "changes": []any{}})
		},
		"/api/channel/priority/reorder": func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodPost {
				t.Errorf("期望 POST，得到 %s", r.Method)
			}
			ok(w, map[string]any{"revision": "rev2", "items": []any{}})
		},
	})
	_, stderr, code := run(t, site, "channel", "priority", "move", "7", "--after", "3")
	if code != 0 {
		t.Fatalf("期望成功，得到 code=%d stderr=%s", code, stderr)
	}
	recs := site.recorded()
	if len(recs) != 2 {
		t.Fatalf("期望先读后写两次请求，得到 %d 次", len(recs))
	}
	var body map[string]any
	if err := json.Unmarshal([]byte(recs[1].Body), &body); err != nil {
		t.Fatalf("请求体不是 JSON: %v", err)
	}
	if body["revision"] != "rev1" || body["id"].(float64) != 7 ||
		body["target_id"].(float64) != 3 || body["position"] != "after" {
		t.Fatalf("移动参数不对: %v", body)
	}
}

// 生成一对测试用 RSA 密钥，并返回私钥与 SPKI 公钥 PEM。
func testRSAKey(t *testing.T) (*rsa.PrivateKey, string) {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("生成密钥失败: %v", err)
	}
	der, err := x509.MarshalPKIXPublicKey(&key.PublicKey)
	if err != nil {
		t.Fatalf("导出公钥失败: %v", err)
	}
	pubPEM := pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: der})
	return key, string(pubPEM)
}

// decryptV2 在测试侧复刻服务端的 v2 解密，验证 CLI 的加密格式。
func decryptV2(t *testing.T, key *rsa.PrivateKey, keyID, payload string) string {
	t.Helper()
	parts := strings.Split(payload, ".")
	if len(parts) != 4 || parts[0] != "v2" {
		t.Fatalf("不是 v2 信封: %q", payload)
	}
	wrapped, _ := base64.StdEncoding.Strict().DecodeString(parts[1])
	nonce, _ := base64.StdEncoding.Strict().DecodeString(parts[2])
	ct, _ := base64.StdEncoding.Strict().DecodeString(parts[3])
	aesKey, err := rsa.DecryptOAEP(sha256.New(), rand.Reader, key, wrapped, []byte("password-v2"))
	if err != nil {
		t.Fatalf("解开会话密钥失败: %v", err)
	}
	block, err := aes.NewCipher(aesKey)
	if err != nil {
		t.Fatalf("初始化 AES 失败: %v", err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		t.Fatalf("初始化 GCM 失败: %v", err)
	}
	plain, err := gcm.Open(nil, nonce, ct, []byte("password-v2:"+keyID))
	if err != nil {
		t.Fatalf("解密失败: %v", err)
	}
	return string(plain)
}

func TestPasswordLoginEncryptsWhenEnabled(t *testing.T) {
	key, pubPEM := testRSAKey(t)
	var gotPassword string
	var gotKID string
	site := newMockSite(t, map[string]http.HandlerFunc{
		"/api/user/login/encryption-key": func(w http.ResponseWriter, r *http.Request) {
			ok(w, map[string]any{"enabled": true, "kid": "kid-1", "public_key": pubPEM})
		},
		"/api/user/login": func(w http.ResponseWriter, r *http.Request) {
			var body map[string]string
			_ = json.NewDecoder(r.Body).Decode(&body)
			gotKID = body["encryption_key_id"]
			gotPassword = decryptV2(t, key, gotKID, body["password_encrypted"])
			ok(w, map[string]any{"access_token": "sess-token", "token_type": "Bearer", "access_expires_at": 0})
		},
		"/api/user/self": func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("Authorization") != "Bearer sess-token" {
				t.Errorf("self 没带上会话令牌: %q", r.Header.Get("Authorization"))
			}
			ok(w, map[string]any{"id": 1, "username": "admin", "role": 100})
		},
	})
	_, stderr, code := run(t, site, "auth", "login", "-u", "admin", "-p", "secret-pass")
	if code != 0 {
		t.Fatalf("期望成功，得到 code=%d stderr=%s", code, stderr)
	}
	if gotKID != "kid-1" || gotPassword != "secret-pass" {
		t.Fatalf("密码未正确加密: kid=%q password=%q", gotKID, gotPassword)
	}
}

func TestPasswordLoginHandlesNewVerificationChallenge(t *testing.T) {
	var verifyBody map[string]string
	site := newMockSite(t, map[string]http.HandlerFunc{
		"/api/user/login": func(w http.ResponseWriter, r *http.Request) {
			ok(w, map[string]any{
				"require_verification": true,
				"flow_token":           "flow-1",
				"methods":              []any{map[string]any{"method": "2fa", "available": true}},
			})
		},
		"/api/user/login/verify": func(w http.ResponseWriter, r *http.Request) {
			_ = json.NewDecoder(r.Body).Decode(&verifyBody)
			ok(w, map[string]any{"access_token": "sess-token", "token_type": "Bearer"})
		},
		"/api/user/self": func(w http.ResponseWriter, r *http.Request) {
			ok(w, map[string]any{"id": 1, "username": "admin", "role": 100})
		},
	})
	_, stderr, code := run(t, site, "auth", "login", "-u", "admin", "-p", "secret-pass", "--code", "123456")
	if code != 0 {
		t.Fatalf("期望成功，得到 code=%d stderr=%s", code, stderr)
	}
	if verifyBody["method"] != "2fa" || verifyBody["flow_token"] != "flow-1" || verifyBody["code"] != "123456" {
		t.Fatalf("验证请求体不对: %v", verifyBody)
	}
}
