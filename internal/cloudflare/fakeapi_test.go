package cloudflare

// 有状态的假 Cloudflare API，只实现本包用到的接口，响应形状与官方 v4 一致
// （success / errors / result / result_info）。与真实 API 的契约由 e2e_test.go 在真实账号上校验。

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

const (
	goodToken   = "good-token"
	noTunnelTok = "no-tunnel-token"
	accountID   = "acc1"
)

type fakeTunnel struct {
	account, name string
	ingress       []map[string]any
}

type fakeAPI struct {
	mu      sync.Mutex
	zones   []zone
	tunnels map[string]*fakeTunnel
	records map[string]map[string]dnsRecord // zone → id → record
	seq     int

	// 故障注入
	failCNAME      bool
	failAll        bool // 除列域名外全部 500
	deleteBusy     int  // 删隧道时先返回「仍有活动连接」的次数
	cleanupCalls   int
	deletedTunnels []string
}

func newFakeAPI(t *testing.T) (*fakeAPI, *httptest.Server) {
	t.Helper()
	f := &fakeAPI{
		tunnels: map[string]*fakeTunnel{},
		records: map[string]map[string]dnsRecord{"z1": {}, "z2": {}},
	}
	z := func(id, name, status string) zone {
		var x zone
		x.ID, x.Name, x.Status, x.Account.ID = id, name, status, accountID
		return x
	}
	f.zones = []zone{z("z2", "zeta.dev", "active"), z("z1", "example.com", "active"), z("z3", "pending.io", "pending")}
	srv := httptest.NewServer(f.handler())
	t.Cleanup(srv.Close)
	return f, srv
}

func (f *fakeAPI) nextID(prefix string) string {
	f.seq++
	return fmt.Sprintf("%s%04d", prefix, f.seq)
}

func writeOK(w http.ResponseWriter, result any, info any) {
	body := map[string]any{"success": true, "errors": []any{}, "result": result}
	if info != nil {
		body["result_info"] = info
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(body)
}

func writeErr(w http.ResponseWriter, status, code int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(map[string]any{
		"success": false, "result": nil,
		"errors": []map[string]any{{"code": code, "message": msg}},
	})
}

func (f *fakeAPI) handler() http.Handler {
	mux := http.NewServeMux()
	auth := func(h func(w http.ResponseWriter, r *http.Request, tok string)) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			tok := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
			if tok != goodToken && tok != noTunnelTok {
				writeErr(w, 403, 10000, "Authentication error")
				return
			}
			f.mu.Lock()
			defer f.mu.Unlock()
			if f.failAll && !(r.Method == "GET" && r.URL.Path == "/zones") {
				writeErr(w, 500, 1000, "internal")
				return
			}
			h(w, r, tok)
		}
	}
	mux.HandleFunc("GET /zones", auth(func(w http.ResponseWriter, r *http.Request, _ string) {
		writeOK(w, f.zones, map[string]int{"page": 1, "total_pages": 1})
	}))
	mux.HandleFunc("GET /zones/{z}", auth(func(w http.ResponseWriter, r *http.Request, _ string) {
		for _, z := range f.zones {
			if z.ID == r.PathValue("z") {
				writeOK(w, z, nil)
				return
			}
		}
		writeErr(w, 404, 1001, "zone not found")
	}))
	mux.HandleFunc("GET /accounts/{a}/cfd_tunnel", auth(func(w http.ResponseWriter, r *http.Request, tok string) {
		if tok == noTunnelTok {
			writeErr(w, 403, 10000, "Authentication error")
			return
		}
		writeOK(w, []any{}, nil)
	}))
	mux.HandleFunc("POST /accounts/{a}/cfd_tunnel", auth(func(w http.ResponseWriter, r *http.Request, _ string) {
		var body map[string]string
		json.NewDecoder(r.Body).Decode(&body)
		if body["config_src"] != "cloudflare" {
			writeErr(w, 400, 1001, "config_src must be cloudflare for this test")
			return
		}
		id := f.nextID("tun-")
		f.tunnels[id] = &fakeTunnel{account: r.PathValue("a"), name: body["name"]}
		writeOK(w, map[string]any{"id": id, "name": body["name"]}, nil)
	}))
	mux.HandleFunc("PUT /accounts/{a}/cfd_tunnel/{t}/configurations", auth(func(w http.ResponseWriter, r *http.Request, _ string) {
		tun, ok := f.tunnels[r.PathValue("t")]
		if !ok {
			writeErr(w, 404, 1003, "tunnel not found")
			return
		}
		var body struct {
			Config struct {
				Ingress []map[string]any `json:"ingress"`
			} `json:"config"`
		}
		json.NewDecoder(r.Body).Decode(&body)
		tun.ingress = body.Config.Ingress
		writeOK(w, map[string]any{}, nil)
	}))
	mux.HandleFunc("GET /accounts/{a}/cfd_tunnel/{t}/token", auth(func(w http.ResponseWriter, r *http.Request, _ string) {
		if _, ok := f.tunnels[r.PathValue("t")]; !ok {
			writeErr(w, 404, 1003, "tunnel not found")
			return
		}
		writeOK(w, "run-"+r.PathValue("t"), nil)
	}))
	mux.HandleFunc("DELETE /accounts/{a}/cfd_tunnel/{t}/connections", auth(func(w http.ResponseWriter, r *http.Request, _ string) {
		if _, ok := f.tunnels[r.PathValue("t")]; !ok {
			writeErr(w, 404, 1003, "tunnel not found")
			return
		}
		f.cleanupCalls++
		writeOK(w, nil, nil)
	}))
	mux.HandleFunc("DELETE /accounts/{a}/cfd_tunnel/{t}", auth(func(w http.ResponseWriter, r *http.Request, _ string) {
		id := r.PathValue("t")
		if _, ok := f.tunnels[id]; !ok {
			writeErr(w, 404, 1003, "tunnel not found")
			return
		}
		if f.deleteBusy > 0 {
			f.deleteBusy--
			writeErr(w, 400, 1022, "Cannot delete tunnel because it has active connections")
			return
		}
		delete(f.tunnels, id)
		f.deletedTunnels = append(f.deletedTunnels, id)
		writeOK(w, map[string]any{"id": id}, nil)
	}))
	mux.HandleFunc("GET /zones/{z}/dns_records", auth(func(w http.ResponseWriter, r *http.Request, _ string) {
		name := r.URL.Query().Get("name")
		out := []dnsRecord{}
		for _, rec := range f.records[r.PathValue("z")] {
			if name == "" || rec.Name == name {
				out = append(out, rec)
			}
		}
		writeOK(w, out, nil)
	}))
	mux.HandleFunc("POST /zones/{z}/dns_records", auth(func(w http.ResponseWriter, r *http.Request, _ string) {
		if f.failCNAME {
			writeErr(w, 400, 81053, "An A, AAAA, or CNAME record with that host already exists.")
			return
		}
		var body map[string]any
		json.NewDecoder(r.Body).Decode(&body)
		if body["proxied"] != true {
			writeErr(w, 400, 9000, "tunnel CNAME must be proxied in this test")
			return
		}
		rec := dnsRecord{ID: f.nextID("rec-"), Type: body["type"].(string), Name: body["name"].(string), Content: body["content"].(string)}
		f.records[r.PathValue("z")][rec.ID] = rec
		writeOK(w, rec, nil)
	}))
	mux.HandleFunc("GET /zones/{z}/dns_records/{r}", auth(func(w http.ResponseWriter, r *http.Request, _ string) {
		rec, ok := f.records[r.PathValue("z")][r.PathValue("r")]
		if !ok {
			writeErr(w, 404, 81044, "Record does not exist.")
			return
		}
		writeOK(w, rec, nil)
	}))
	mux.HandleFunc("DELETE /zones/{z}/dns_records/{r}", auth(func(w http.ResponseWriter, r *http.Request, _ string) {
		if _, ok := f.records[r.PathValue("z")][r.PathValue("r")]; !ok {
			writeErr(w, 404, 81044, "Record does not exist.")
			return
		}
		delete(f.records[r.PathValue("z")], r.PathValue("r"))
		writeOK(w, map[string]any{"id": r.PathValue("r")}, nil)
	}))
	return mux
}

// addRecord 直接塞一条已有记录，模拟用户已在用的服务。
func (f *fakeAPI) addRecord(zoneID, typ, name, content string) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	rec := dnsRecord{ID: f.nextID("rec-"), Type: typ, Name: name, Content: content}
	f.records[zoneID][rec.ID] = rec
	return rec.ID
}

func (f *fakeAPI) counts() (tunnels, records int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for _, m := range f.records {
		n += len(m)
	}
	return len(f.tunnels), n
}

func (f *fakeAPI) set(fn func(f *fakeAPI)) {
	f.mu.Lock()
	defer f.mu.Unlock()
	fn(f)
}
