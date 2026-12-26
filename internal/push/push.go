// Package push sends Web Push messages: VAPID (RFC 8292) and aes128gcm encryption (RFC 8291).
package push

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// KeyEnv holds the base64url P-256 scalar; it is env-only, never in airbg.yaml.
const KeyEnv = "KANARCHE_VAPID_PRIVATE_KEY"

type Subscription struct {
	Endpoint     string
	P256dh, Auth []byte
}

type Message struct {
	Payload []byte
	Topic   string
	TTL     time.Duration
}

// ErrGone means the push service no longer knows the subscription.
var ErrGone = errors.New("push: subscription gone")

type Sender struct {
	key     *ecdsa.PrivateKey
	public  string
	subject string
	client  *http.Client
}

// NewSender never puts the key into an error.
func NewSender(privateKey, subject string, client *http.Client) (*Sender, error) {
	d, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(privateKey, "="))
	if err != nil {
		return nil, errors.New("push: the VAPID private key is not base64url")
	}
	key, err := ecdsa.ParseRawPrivateKey(elliptic.P256(), d)
	if err != nil {
		return nil, errors.New("push: the VAPID private key is not a 32-byte P-256 scalar")
	}
	pub, err := key.PublicKey.Bytes()
	if err != nil {
		return nil, fmt.Errorf("push: public key: %w", err)
	}
	var c http.Client
	if client != nil {
		c = *client
	}
	// A redirect could point at an internal host.
	c.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	c.Timeout = 10 * time.Second
	return &Sender{key: key, public: base64.RawURLEncoding.EncodeToString(pub), subject: subject, client: &c}, nil
}

// PublicKey is the uncompressed point, base64url.
func (s *Sender) PublicKey() string { return s.public }

var hostSuffixes = []string{".push.services.mozilla.com", ".push.apple.com", ".notify.windows.com"}

// ValidEndpoint admits only the known push services, so the server cannot be aimed at other hosts.
func ValidEndpoint(raw string) bool {
	if len(raw) > 1024 || strings.Contains(raw, "#") {
		return false
	}
	u, err := url.Parse(raw)
	// Host differs from Hostname when there is a port or brackets.
	if err != nil || u.Scheme != "https" || u.Opaque != "" || u.User != nil || u.Host != u.Hostname() {
		return false
	}
	if u.Host == "fcm.googleapis.com" {
		return true
	}
	for _, suffix := range hostSuffixes {
		if strings.HasSuffix(u.Host, suffix) {
			return true
		}
	}
	return false
}

// Send delivers one message. Errors carry the push host and status, never the endpoint.
func (s *Sender) Send(ctx context.Context, sub Subscription, m Message) error {
	if !ValidEndpoint(sub.Endpoint) {
		return errors.New("push: endpoint refused")
	}
	u, err := url.Parse(sub.Endpoint)
	if err != nil {
		return errors.New("push: endpoint refused")
	}
	eph, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		return fmt.Errorf("push: ephemeral key: %w", err)
	}
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return fmt.Errorf("push: salt: %w", err)
	}
	body, err := encrypt(m.Payload, sub.P256dh, sub.Auth, salt, eph)
	if err != nil {
		return err
	}
	token, err := s.token("https://" + u.Host)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, sub.Endpoint, bytes.NewReader(body))
	if err != nil {
		return errors.New("push: cannot build the request")
	}
	req.Header.Set("Content-Type", "application/octet-stream")
	req.Header.Set("Content-Encoding", "aes128gcm")
	req.Header.Set("TTL", strconv.Itoa(int(m.TTL.Seconds())))
	if m.Topic != "" {
		req.Header.Set("Topic", m.Topic)
	}
	req.Header.Set("Urgency", "high")
	req.Header.Set("Authorization", "vapid t="+token+", k="+s.public)

	resp, err := s.client.Do(req)
	if err != nil {
		// *url.Error quotes the full URL, so only its cause is kept.
		var ue *url.Error
		if errors.As(err, &ue) {
			err = ue.Err
		}
		return fmt.Errorf("push: host %s: %w", u.Host, err)
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4<<10))
	switch {
	case resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusGone:
		return ErrGone
	case resp.StatusCode < 200 || resp.StatusCode > 299:
		return fmt.Errorf("push: host %s: status %d", u.Host, resp.StatusCode)
	}
	return nil
}

// token is the ES256 VAPID JWT for one push service.
func (s *Sender) token(audience string) (string, error) {
	claims, err := json.Marshal(map[string]any{
		"aud": audience, "exp": time.Now().Add(12 * time.Hour).Unix(), "sub": s.subject,
	})
	if err != nil {
		return "", fmt.Errorf("push: claims: %w", err)
	}
	enc := base64.RawURLEncoding.EncodeToString
	signed := enc([]byte(`{"typ":"JWT","alg":"ES256"}`)) + "." + enc(claims)
	digest := sha256.Sum256([]byte(signed))
	r, ss, err := ecdsa.Sign(rand.Reader, s.key, digest[:])
	if err != nil {
		return "", fmt.Errorf("push: sign: %w", err)
	}
	// JWS wants r and s as two fixed 32-byte numbers, not DER.
	sig := make([]byte, 64)
	r.FillBytes(sig[:32])
	ss.FillBytes(sig[32:])
	return signed + "." + enc(sig), nil
}

const recordSize = 4096

// encrypt builds the single-record aes128gcm body of RFC 8291.
func encrypt(plaintext, uaPublic, auth, salt []byte, ephemeral *ecdh.PrivateKey) ([]byte, error) {
	// One record holds the text, the 0x02 delimiter and the 16-byte tag.
	if len(plaintext) > recordSize-17 {
		return nil, errors.New("push: payload too large")
	}
	ua, err := ecdh.P256().NewPublicKey(uaPublic)
	if err != nil {
		return nil, errors.New("push: bad p256dh key")
	}
	secret, err := ephemeral.ECDH(ua)
	if err != nil {
		return nil, fmt.Errorf("push: ecdh: %w", err)
	}
	as := ephemeral.PublicKey().Bytes()
	ikm, err := hkdf.Key(sha256.New, secret, auth, "WebPush: info\x00"+string(uaPublic)+string(as), 32)
	if err != nil {
		return nil, fmt.Errorf("push: hkdf: %w", err)
	}
	cek, err := hkdf.Key(sha256.New, ikm, salt, "Content-Encoding: aes128gcm\x00", 16)
	if err != nil {
		return nil, fmt.Errorf("push: hkdf: %w", err)
	}
	nonce, err := hkdf.Key(sha256.New, ikm, salt, "Content-Encoding: nonce\x00", 12)
	if err != nil {
		return nil, fmt.Errorf("push: hkdf: %w", err)
	}
	block, err := aes.NewCipher(cek)
	if err != nil {
		return nil, fmt.Errorf("push: aes: %w", err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, fmt.Errorf("push: gcm: %w", err)
	}
	// Header: salt, record size, key length, sender public key.
	body := append([]byte{}, salt...)
	body = binary.BigEndian.AppendUint32(body, recordSize)
	body = append(body, byte(len(as)))
	body = append(body, as...)
	return gcm.Seal(body, nonce, append(bytes.Clone(plaintext), 2), nil), nil
}
