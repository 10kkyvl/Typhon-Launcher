package download

import (
	"context"
	"errors"
	"net/http"
	"testing"

	"typhon/internal/netguard"
	"typhon/internal/settings"
)

// Behind a proxy the proxy resolves the tracker's host, so every spelling a
// resolver or inet_aton reads as a local address has to be refused before
// the request is handed over; ordinary public hosts still go to the proxy.
func TestProxyRefusesEverySpellingOfALocalHost(t *testing.T) {
	tc := testConfig(t)
	plan := netPlan{mode: settings.NetworkProxy, ptype: settings.ProxyHTTP, phost: "127.0.0.1", pport: 1080}
	if _, err := applyNetwork(context.Background(), tc, plan); err != nil {
		t.Fatalf("applyNetwork: %v", err)
	}
	blocked := []string{
		"http://127.0.0.1:6969/announce",
		"http://2130706433/announce",
		"http://0x7f000001/announce",
		"http://0X7F000001/announce",
		"http://0177.0.0.1/announce",
		"http://127.1/announce",
		"http://0x7f.1/announce",
		"http://192.168.1/announce",
		"http://10.1/announce",
		"http://0xc0.0xa8.0x01.0x01/announce",
		"http://3232235777/announce",
		"http://localhost./announce",
		"http://127.0.0.1./announce",
		"http://LOCALHOST/announce",
		"http://LocalHost:8080/announce",
		"http://tracker.localhost/announce",
		"http://TRACKER.LOCALHOST./announce",
		"http://[::1]/announce",
		"http://[::ffff:127.0.0.1]/announce",
		"http://[::ffff:7f00:1]/announce",
		"http://[::ffff:c0a8:101]/announce",
		"http://[fe80::1%25eth0]/announce",
		"http://0.0.0.0/announce",
		"http://0/announce",
		"http://169.254.169.254/latest",
		"http://08.1.2.3/announce",
		"http://0x/announce",
		"http://1.2.3.4.5/announce",
		"http://4294967296/announce",
		"http://256.1.1.1/announce",
		"http://1..2/announce",
		"http://\uff11\uff12\uff17.\uff10.\uff10.\uff11/announce",
		"http://127\u30020\u30020\u30021/announce",
		"http://\uff11\uff19\uff12\uff0e\uff11\uff16\uff18\uff0e\uff11\uff0e\uff11/announce",
		"http://\uff4c\uff4f\uff43\uff41\uff4c\uff48\uff4f\uff53\uff54/announce",
		"http://tracker.\uff4c\uff4f\uff43\uff41\uff4c\uff48\uff4f\uff53\uff54/announce",
		"http://\uff10\uff58\uff17\uff46.\uff11/announce",
		"http://exa\uff3fmple.com/announce",
	}
	for _, raw := range blocked {
		t.Run(raw, func(t *testing.T) {
			req, err := http.NewRequest(http.MethodGet, raw, nil)
			if err != nil {
				t.Fatal(err)
			}
			u, err := tc.HTTPProxy(req)
			if !errors.Is(err, netguard.ErrBlocked) {
				t.Fatalf("HTTPProxy = %v, %v: the request would reach a local address through the proxy", u, err)
			}
		})
	}
	allowed := []string{
		"http://tracker.example.org:6969/announce",
		"https://Tracker.Example.org./announce",
		"http://198.51.100.7:6969/announce",
		"http://8.8.8.8/announce",
		"http://1password.com/announce",
		"http://0xdeadbeef.example/announce",
		"http://[2001:4860:4860::8888]/announce",
		"http://134744072/announce",
		"http://xn--bcher-kva.example/announce",
		"http://b\u00fccher.example/announce",
	}
	for _, raw := range allowed {
		t.Run(raw, func(t *testing.T) {
			req, err := http.NewRequest(http.MethodGet, raw, nil)
			if err != nil {
				t.Fatal(err)
			}
			u, err := tc.HTTPProxy(req)
			if err != nil || u == nil || u.Host != "127.0.0.1:1080" {
				t.Fatalf("HTTPProxy = %v, %v: a public host goes through the proxy", u, err)
			}
		})
	}
}
