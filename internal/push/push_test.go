package push

import (
	"context"
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"encoding/base64"
	"encoding/json"
	"errors"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func b64(t *testing.T, s string) []byte {
	t.Helper()
	b, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// RFC 8291 section 5 and Appendix A.
func TestEncryptMatchesRFC8291Vector(t *testing.T) {
	eph, err := ecdh.P256().NewPrivateKey(b64(t, "yfWPiYE-n46HLnH0KqZOF1fJJU3MYrct3AELtAQ-oRw"))
	if err != nil {
		t.Fatal(err)
	}
	got, err := encrypt([]byte("When I grow up, I want to be a watermelon"),
		b64(t, "BCVxsr7N_eNgVRqvHtD0zTZsEc6-VV-JvLexhqUzORcxaOzi6-AYWXvTBHm4bjyPjs7Vd8pZGH6SRpkNtoIAiw4"),
		b64(t, "BTBZMqHH6r4Tts7J_aSIgg"), b64(t, "DGv6ra1nlYgDCS1FRnbzlw"), eph)
	if err != nil {
		t.Fatal(err)
	}
	want := "DGv6ra1nlYgDCS1FRnbzlwAAEABBBP4z9KsN6nGRTbVYI_c7VJSPQTBtkgcy27mlmlMoZIIgDll6e3vCYLocInmYWAmS6TlzAC8wEqKK6PBru3jl7A_yl95bQpu6cVPTpK4Mqgkf1CXztLVBSt2Ks3oZwbuwXPXLWyouBWLVWGNWQexSgSxsj_Qulcy4a-fN"
	if enc := base64.RawURLEncoding.EncodeToString(got); enc != want {
		t.Errorf("encrypt =\n%s\nwant\n%s", enc, want)
	}
}

func testKey(t *testing.T) string {
	t.Helper()
	k, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return base64.RawURLEncoding.EncodeToString(k.Bytes())
}

func testSub(t *testing.T, endpoint string) Subscription {
	t.Helper()
	k, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return Subscription{Endpoint: endpoint, P256dh: k.PublicKey().Bytes(), Auth: make([]byte, 16)}
}

// dialing sends every connection of the client to srv, whatever the host.
func dialing(srv *httptest.Server) *http.Client {
	return &http.Client{Transport: &http.Transport{
		TLSClientConfig: &tls.Config{InsecureSkipVerify: true},
		DialContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, network, srv.Listener.Addr().String())
		},
	}}
}

const endpoint = "https://fcm.googleapis.com/fcm/send/secret-token"

func TestSendRequest(t *testing.T) {
	var got http.Header
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r.Header.Clone()
		w.WriteHeader(http.StatusCreated)
	}))
	defer srv.Close()
	s, err := NewSender(testKey(t), "https://kanarche.eu", dialing(srv))
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Send(context.Background(), testSub(t, endpoint), Message{Payload: []byte("hi"), Topic: "P2", TTL: time.Hour}); err != nil {
		t.Fatal(err)
	}
	for k, want := range map[string]string{"Content-Encoding": "aes128gcm", "Ttl": "3600", "Topic": "P2", "Urgency": "high"} {
		if got.Get(k) != want {
			t.Errorf("%s = %q, want %q", k, got.Get(k), want)
		}
	}

	auth := got.Get("Authorization")
	token, key, ok := strings.Cut(strings.TrimPrefix(auth, "vapid t="), ", k=")
	if !ok || !strings.HasPrefix(auth, "vapid t=") || key != s.PublicKey() {
		t.Fatalf("Authorization = %q", auth)
	}
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		t.Fatalf("token has %d parts", len(parts))
	}
	pub, err := ecdsa.ParseUncompressedPublicKey(elliptic.P256(), b64(t, s.PublicKey()))
	if err != nil {
		t.Fatal(err)
	}
	sig := b64(t, parts[2])
	digest := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	if len(sig) != 64 || !ecdsa.Verify(pub, digest[:], new(big.Int).SetBytes(sig[:32]), new(big.Int).SetBytes(sig[32:])) {
		t.Error("signature does not verify")
	}
	var claims struct {
		Aud, Sub string
		Exp      int64
	}
	if err := json.Unmarshal(b64(t, parts[1]), &claims); err != nil {
		t.Fatal(err)
	}
	if claims.Aud != "https://fcm.googleapis.com" || claims.Sub != "https://kanarche.eu" {
		t.Errorf("claims = %+v", claims)
	}
	if d := time.Until(time.Unix(claims.Exp, 0)); d < 11*time.Hour || d > 12*time.Hour {
		t.Errorf("exp in %v, want 12h", d)
	}
}

func TestSendStatus(t *testing.T) {
	var status atomic.Int32
	var redirected atomic.Bool
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/internal" {
			redirected.Store(true)
			return
		}
		w.Header().Set("Location", "https://127.0.0.1/internal")
		w.WriteHeader(int(status.Load()))
	}))
	defer srv.Close()
	s, err := NewSender(testKey(t), "https://kanarche.eu", dialing(srv))
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		status   int
		ok, gone bool
	}{{201, true, false}, {200, true, false}, {404, false, true}, {410, false, true}, {500, false, false}, {307, false, false}} {
		status.Store(int32(tc.status))
		err := s.Send(context.Background(), testSub(t, endpoint), Message{TTL: time.Hour})
		if (err == nil) != tc.ok || errors.Is(err, ErrGone) != tc.gone {
			t.Errorf("status %d: err = %v", tc.status, err)
		}
		if err != nil && strings.Contains(err.Error(), "secret-token") {
			t.Errorf("error leaks the endpoint: %v", err)
		}
	}
	if redirected.Load() {
		t.Error("a redirect was followed")
	}
}

func TestSendTransportErrorHidesEndpoint(t *testing.T) {
	srv := httptest.NewTLSServer(http.NotFoundHandler())
	client := dialing(srv)
	srv.Close()
	s, err := NewSender(testKey(t), "https://kanarche.eu", client)
	if err != nil {
		t.Fatal(err)
	}
	err = s.Send(context.Background(), testSub(t, endpoint), Message{TTL: time.Hour})
	if err == nil || strings.Contains(err.Error(), "secret-token") {
		t.Errorf("err = %v", err)
	}
}

func TestSendRefusesBadEndpoint(t *testing.T) {
	var hit atomic.Bool
	srv := httptest.NewTLSServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { hit.Store(true) }))
	defer srv.Close()
	s, err := NewSender(testKey(t), "https://kanarche.eu", dialing(srv))
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Send(context.Background(), testSub(t, "https://127.0.0.1/"), Message{}); err == nil || hit.Load() {
		t.Errorf("err = %v, hit = %v", err, hit.Load())
	}
}

func TestValidEndpoint(t *testing.T) {
	for _, ok := range []string{
		endpoint,
		"https://updates.push.services.mozilla.com/wpush/v2/abc",
		"https://web.push.apple.com/abc",
		"https://db5p.notify.windows.com/w/?token=abc",
	} {
		if !ValidEndpoint(ok) {
			t.Errorf("ValidEndpoint(%q) = false", ok)
		}
	}
	for _, bad := range []string{
		"", "http://fcm.googleapis.com/x", "https://127.0.0.1/", "https://[::1]/",
		"https://fcm.googleapis.com@127.0.0.1/", "https://user@fcm.googleapis.com/x",
		"https://fcm.googleapis.com:443/x", "https://fcm.googleapis.com:/x",
		"https://fcm.googleapis.com/x#f", "https://fcm.googleapis.com/x#",
		"https://evilfcm.googleapis.com/x", "https://fcm.googleapis.com.evil.test/x",
		"https://push.apple.com/x", "https://evilpush.apple.com/x", "https://fcm.googleapis.com./x",
		"https:fcm.googleapis.com/x",
		"https://fcm.googleapis.com/" + strings.Repeat("a", 1024),
	} {
		if ValidEndpoint(bad) {
			t.Errorf("ValidEndpoint(%q) = true", bad)
		}
	}
}

func TestNewSenderRefusesBadKey(t *testing.T) {
	for _, key := range []string{"", "nonsense!", "AAAA", strings.Repeat("A", 43)} {
		if _, err := NewSender(key, "https://kanarche.eu", nil); err == nil {
			t.Errorf("NewSender(%q) accepted", key)
		}
	}
}
