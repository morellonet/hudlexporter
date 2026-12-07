package web

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"math/big"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// PushSubscription is the browser PushSubscription JSON sent by PushManager.subscribe().
type PushSubscription struct {
	Endpoint string `json:"endpoint"`
	Keys     struct {
		P256dh string `json:"p256dh"`
		Auth   string `json:"auth"`
	} `json:"keys"`
	UpdatedAt time.Time `json:"updated_at,omitempty"`
}

// PushNotification is the JSON payload delivered to sw.js's push event handler.
type PushNotification struct {
	Title string `json:"title"`
	Body  string `json:"body"`
	Tag   string `json:"tag,omitempty"`
	URL   string `json:"url,omitempty"`
}

type vapidKeyFile struct {
	PrivateKey string `json:"private_key"` // base64url 32-byte raw P-256 scalar
	PublicKey  string `json:"public_key"`  // base64url 65-byte uncompressed P-256 point
}

// PushManager manages auto-generated VAPID keys, per-session Web Push subscriptions,
// and RFC 8291 (aes128gcm) + RFC 8292 (ES256 VAPID) push delivery to Apple APNs,
// Google FCM, and Mozilla Autopush without external dependencies.
type PushManager struct {
	dataDir    string
	subject    string
	privKey    *ecdsa.PrivateKey
	pubKeyRaw  []byte
	pubKeyB64  string
	httpClient *http.Client

	mu   sync.Mutex
	subs map[string][]PushSubscription // sessionID -> subscriptions
}

// NewPushManager initializes or loads persistent VAPID keys and subscriptions in dataDir.
func NewPushManager(dataDir, baseURL string) (*PushManager, error) {
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		return nil, fmt.Errorf("create push data dir: %w", err)
	}
	pm := &PushManager{
		dataDir: dataDir,
		subject: vapidSubject(baseURL),
		httpClient: &http.Client{
			Timeout: 12 * time.Second,
		},
		subs: make(map[string][]PushSubscription),
	}
	if err := pm.loadOrCreateVAPID(); err != nil {
		return nil, err
	}
	pm.loadSubscriptions()
	return pm, nil
}

func vapidSubject(baseURL string) string {
	if u, err := url.Parse(strings.TrimSpace(baseURL)); err == nil && (u.Scheme == "https" || u.Scheme == "http") && u.Host != "" {
		return "https://" + u.Host
	}
	return "mailto:noreply@hudlexporter.local"
}

// PublicKey returns the base64url-encoded uncompressed P-256 VAPID applicationServerKey.
func (p *PushManager) PublicKey() string {
	if p == nil {
		return ""
	}
	return p.pubKeyB64
}

func (p *PushManager) vapidPath() string {
	return filepath.Join(p.dataDir, "vapid.json")
}

func (p *PushManager) subsPath() string {
	return filepath.Join(p.dataDir, "push_subscriptions.json")
}

func (p *PushManager) loadOrCreateVAPID() error {
	if data, err := os.ReadFile(p.vapidPath()); err == nil {
		var kf vapidKeyFile
		if json.Unmarshal(data, &kf) == nil && kf.PrivateKey != "" {
			if privBytes, err := base64.RawURLEncoding.DecodeString(kf.PrivateKey); err == nil && len(privBytes) == 32 {
				if key, pubRaw, err := p256KeyFromRaw(privBytes); err == nil {
					p.privKey = key
					p.pubKeyRaw = pubRaw
					p.pubKeyB64 = base64.RawURLEncoding.EncodeToString(pubRaw)
					return nil
				}
			}
		}
	}

	ecdhKey, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		return fmt.Errorf("generate VAPID key: %w", err)
	}
	privBytes := ecdhKey.Bytes()
	key, pubRaw, err := p256KeyFromRaw(privBytes)
	if err != nil {
		return err
	}
	p.privKey = key
	p.pubKeyRaw = pubRaw
	p.pubKeyB64 = base64.RawURLEncoding.EncodeToString(pubRaw)

	kf := vapidKeyFile{
		PrivateKey: base64.RawURLEncoding.EncodeToString(privBytes),
		PublicKey:  p.pubKeyB64,
	}
	b, _ := json.MarshalIndent(kf, "", "  ")
	if err := writeFileAtomic(p.vapidPath(), b, 0o600); err != nil {
		return fmt.Errorf("save VAPID keys: %w", err)
	}
	return nil
}

func p256KeyFromRaw(privBytes []byte) (*ecdsa.PrivateKey, []byte, error) {
	ecdhKey, err := ecdh.P256().NewPrivateKey(privBytes)
	if err != nil {
		return nil, nil, err
	}
	pubRaw := ecdhKey.PublicKey().Bytes() // 65 bytes: 0x04 || X(32) || Y(32)
	if len(pubRaw) != 65 || pubRaw[0] != 0x04 {
		return nil, nil, errors.New("unexpected P-256 public key encoding")
	}
	key := &ecdsa.PrivateKey{
		PublicKey: ecdsa.PublicKey{
			Curve: elliptic.P256(),
			X:     new(big.Int).SetBytes(pubRaw[1:33]),
			Y:     new(big.Int).SetBytes(pubRaw[33:65]),
		},
		D: new(big.Int).SetBytes(privBytes),
	}
	return key, pubRaw, nil
}

func (p *PushManager) loadSubscriptions() {
	data, err := os.ReadFile(p.subsPath())
	if err != nil {
		return
	}
	var loaded map[string][]PushSubscription
	if json.Unmarshal(data, &loaded) == nil && loaded != nil {
		p.subs = loaded
	}
}

func (p *PushManager) saveSubscriptionsLocked() {
	b, err := json.MarshalIndent(p.subs, "", "  ")
	if err != nil {
		return
	}
	_ = writeFileAtomic(p.subsPath(), b, 0o600)
}

// Subscribe stores or updates a PushSubscription for the given sessionID.
func (p *PushManager) Subscribe(sessionID string, sub PushSubscription) error {
	if p == nil {
		return errors.New("push manager disabled")
	}
	sub.Endpoint = strings.TrimSpace(sub.Endpoint)
	u, err := url.Parse(sub.Endpoint)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
		return errors.New("invalid push endpoint URL")
	}
	if _, err := decodePushKey(sub.Keys.P256dh); err != nil {
		return fmt.Errorf("invalid p256dh key: %w", err)
	}
	if authBytes, err := decodePushKey(sub.Keys.Auth); err != nil || len(authBytes) < 12 {
		return errors.New("invalid auth secret")
	}
	sub.UpdatedAt = time.Now().UTC()

	p.mu.Lock()
	defer p.mu.Unlock()
	list := p.subs[sessionID]
	updated := false
	for i := range list {
		if list[i].Endpoint == sub.Endpoint {
			list[i] = sub
			updated = true
			break
		}
	}
	if !updated {
		// Cap subscriptions per session to prevent unbounded growth across devices.
		if len(list) >= 8 {
			list = list[len(list)-7:]
		}
		list = append(list, sub)
	}
	p.subs[sessionID] = list
	p.saveSubscriptionsLocked()
	return nil
}

// Unsubscribe removes the given endpoint (or all endpoints if empty) for sessionID.
func (p *PushManager) Unsubscribe(sessionID, endpoint string) {
	if p == nil {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if endpoint == "" {
		delete(p.subs, sessionID)
		p.saveSubscriptionsLocked()
		return
	}
	list := p.subs[sessionID]
	kept := list[:0]
	for _, s := range list {
		if s.Endpoint != endpoint {
			kept = append(kept, s)
		}
	}
	if len(kept) == 0 {
		delete(p.subs, sessionID)
	} else {
		p.subs[sessionID] = kept
	}
	p.saveSubscriptionsLocked()
}

// NotifySession asynchronously delivers a Web Push notification to all registered devices for sessionID.
func (p *PushManager) NotifySession(sessionID string, msg PushNotification) {
	if p == nil || sessionID == "" {
		return
	}
	p.mu.Lock()
	subs := append([]PushSubscription(nil), p.subs[sessionID]...)
	p.mu.Unlock()
	if len(subs) == 0 {
		return
	}
	payload, err := json.Marshal(msg)
	if err != nil {
		return
	}

	for _, sub := range subs {
		go func(s PushSubscription) {
			ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
			defer cancel()
			status, sendErr := p.Send(ctx, s, payload)
			if status == http.StatusNotFound || status == http.StatusGone {
				p.Unsubscribe(sessionID, s.Endpoint)
				return
			}
			if sendErr != nil {
				log.Printf("push: delivery failed (%d): %v", status, sendErr)
			}
		}(sub)
	}
}

// Send encrypts payload per RFC 8291 (aes128gcm) and sends it with RFC 8292 VAPID auth.
func (p *PushManager) Send(ctx context.Context, sub PushSubscription, payload []byte) (int, error) {
	uaPubBytes, err := decodePushKey(sub.Keys.P256dh)
	if err != nil {
		return 0, fmt.Errorf("decode p256dh: %w", err)
	}
	authSecret, err := decodePushKey(sub.Keys.Auth)
	if err != nil {
		return 0, fmt.Errorf("decode auth: %w", err)
	}

	body, err := encryptWebPushPayload(uaPubBytes, authSecret, payload)
	if err != nil {
		return 0, fmt.Errorf("encrypt payload: %w", err)
	}

	u, err := url.Parse(sub.Endpoint)
	if err != nil {
		return 0, err
	}
	aud := u.Scheme + "://" + u.Host
	jwtTok, err := signVAPIDJWT(p.privKey, aud, p.subject, time.Now().Add(12*time.Hour))
	if err != nil {
		return 0, fmt.Errorf("sign VAPID JWT: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, sub.Endpoint, bytes.NewReader(body))
	if err != nil {
		return 0, err
	}
	req.Header.Set("Content-Type", "application/octet-stream")
	req.Header.Set("Content-Encoding", "aes128gcm")
	req.Header.Set("TTL", "300")
	req.Header.Set("Urgency", "high")
	req.Header.Set("Authorization", fmt.Sprintf("vapid t=%s, k=%s", jwtTok, p.pubKeyB64))

	resp, err := p.httpClient.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return resp.StatusCode, fmt.Errorf("push service returned HTTP %d", resp.StatusCode)
	}
	return resp.StatusCode, nil
}

// encryptWebPushPayload implements RFC 8291 (aes128gcm) content encryption.
func encryptWebPushPayload(uaPubBytes, authSecret, plaintext []byte) ([]byte, error) {
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return nil, err
	}
	asPriv, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		return nil, err
	}
	return encryptWebPushPayloadWithParams(uaPubBytes, authSecret, plaintext, salt, asPriv)
}

func encryptWebPushPayloadWithParams(uaPubBytes, authSecret, plaintext, salt []byte, asPriv *ecdh.PrivateKey) ([]byte, error) {
	uaPub, err := ecdh.P256().NewPublicKey(uaPubBytes)
	if err != nil {
		return nil, err
	}
	sharedSecret, err := asPriv.ECDH(uaPub)
	if err != nil {
		return nil, err
	}
	asPubBytes := asPriv.PublicKey().Bytes()

	// RFC 8291 §3.3: PRK_key = HKDF-Extract(auth_secret, ecdh_secret)
	// key_info = "WebPush: info\x00" || ua_public || as_public
	// IKM = HKDF-Expand(PRK_key, key_info, 32)
	prkKey := hkdfExtract(authSecret, sharedSecret)
	keyInfo := make([]byte, 0, len("WebPush: info\x00")+len(uaPubBytes)+len(asPubBytes))
	keyInfo = append(keyInfo, "WebPush: info\x00"...)
	keyInfo = append(keyInfo, uaPubBytes...)
	keyInfo = append(keyInfo, asPubBytes...)
	ikm := hkdfExpandOne(prkKey, keyInfo, 32)

	// RFC 8291 §3.4: PRK = HKDF-Extract(salt, IKM)
	prk := hkdfExtract(salt, ikm)
	cek := hkdfExpandOne(prk, []byte("Content-Encoding: aes128gcm\x00"), 16)
	nonce := hkdfExpandOne(prk, []byte("Content-Encoding: nonce\x00"), 12)

	block, err := aes.NewCipher(cek)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}

	// RFC 8188: final record delimiter 0x02 appended to plaintext
	record := make([]byte, len(plaintext)+1)
	copy(record, plaintext)
	record[len(plaintext)] = 0x02
	ciphertext := gcm.Seal(nil, nonce, record, nil)

	// RFC 8188 header: salt(16) || rs(4, big-endian) || idlen(1) || asPub(65)
	const recordSize uint32 = 4096
	out := make([]byte, 0, 16+4+1+len(asPubBytes)+len(ciphertext))
	out = append(out, salt...)
	var rsBuf [4]byte
	binary.BigEndian.PutUint32(rsBuf[:], recordSize)
	out = append(out, rsBuf[:]...)
	out = append(out, byte(len(asPubBytes)))
	out = append(out, asPubBytes...)
	out = append(out, ciphertext...)
	return out, nil
}

func hkdfExtract(salt, ikm []byte) []byte {
	mac := hmac.New(sha256.New, salt)
	mac.Write(ikm)
	return mac.Sum(nil)
}

func hkdfExpandOne(prk, info []byte, length int) []byte {
	mac := hmac.New(sha256.New, prk)
	mac.Write(info)
	mac.Write([]byte{0x01})
	return mac.Sum(nil)[:length]
}

func signVAPIDJWT(priv *ecdsa.PrivateKey, aud, sub string, exp time.Time) (string, error) {
	hdr := base64.RawURLEncoding.EncodeToString([]byte(`{"typ":"JWT","alg":"ES256"}`))
	claimsBytes, err := json.Marshal(map[string]any{
		"aud": aud,
		"exp": exp.Unix(),
		"sub": sub,
	})
	if err != nil {
		return "", err
	}
	signingInput := hdr + "." + base64.RawURLEncoding.EncodeToString(claimsBytes)
	digest := sha256.Sum256([]byte(signingInput))
	r, s, err := ecdsa.Sign(rand.Reader, priv, digest[:])
	if err != nil {
		return "", err
	}
	var sig [64]byte
	r.FillBytes(sig[0:32])
	s.FillBytes(sig[32:64])
	return signingInput + "." + base64.RawURLEncoding.EncodeToString(sig[:]), nil
}

func decodePushKey(s string) ([]byte, error) {
	s = strings.TrimSpace(s)
	if b, err := base64.RawURLEncoding.DecodeString(s); err == nil {
		return b, nil
	}
	if b, err := base64.URLEncoding.DecodeString(s); err == nil {
		return b, nil
	}
	return base64.StdEncoding.DecodeString(s)
}

func writeFileAtomic(path string, data []byte, perm os.FileMode) error {
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, perm); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}
