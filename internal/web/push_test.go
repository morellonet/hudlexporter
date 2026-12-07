package web

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"io"
	"math/big"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestWebPushRFC8291RoundTripAndVAPIDSignature(t *testing.T) {
	dataDir := t.TempDir()
	pm, err := NewPushManager(dataDir, "https://hudl.example.com")
	if err != nil {
		t.Fatalf("NewPushManager: %v", err)
	}
	if pm.PublicKey() == "" {
		t.Fatal("expected non-empty VAPID public key")
	}

	// Re-opening PushManager must reload the exact same persistent VAPID keypair.
	pm2, err := NewPushManager(dataDir, "https://hudl.example.com")
	if err != nil {
		t.Fatalf("reload PushManager: %v", err)
	}
	if pm2.PublicKey() != pm.PublicKey() {
		t.Fatalf("VAPID public key did not persist across restart")
	}

	// Generate a simulated browser subscription keypair + auth secret.
	uaPriv, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	authSecret := make([]byte, 16)
	_, _ = rand.Read(authSecret)

	var gotAuthHdr, gotEncHdr string
	var gotBody []byte
	pushSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuthHdr = r.Header.Get("Authorization")
		gotEncHdr = r.Header.Get("Content-Encoding")
		gotBody, _ = io.ReadAll(r.Body)
		w.WriteHeader(http.StatusCreated)
	}))
	defer pushSrv.Close()

	var sub PushSubscription
	sub.Endpoint = pushSrv.URL + "/push/test-device"
	sub.Keys.P256dh = base64.RawURLEncoding.EncodeToString(uaPriv.PublicKey().Bytes())
	sub.Keys.Auth = base64.RawURLEncoding.EncodeToString(authSecret)

	wantPayload := `{"title":"Download ready","body":"Highlights.mp4 (57.4 MiB)"}`
	status, err := pm.Send(context.Background(), sub, []byte(wantPayload))
	if err != nil || status != http.StatusCreated {
		t.Fatalf("Send failed: status=%d err=%v", status, err)
	}
	if gotEncHdr != "aes128gcm" {
		t.Fatalf("Content-Encoding = %q, want aes128gcm", gotEncHdr)
	}
	if !strings.HasPrefix(gotAuthHdr, "vapid t=") || !strings.Contains(gotAuthHdr, ", k="+pm.PublicKey()) {
		t.Fatalf("unexpected Authorization header: %q", gotAuthHdr)
	}

	// Verify VAPID ES256 JWT signature cryptographically using the public key.
	tok := strings.TrimPrefix(strings.SplitN(gotAuthHdr, ", k=", 2)[0], "vapid t=")
	parts := strings.Split(tok, ".")
	if len(parts) != 3 {
		t.Fatalf("malformed VAPID JWT: %q", tok)
	}
	sigBytes, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil || len(sigBytes) != 64 {
		t.Fatalf("bad VAPID signature length %d: %v", len(sigBytes), err)
	}
	digest := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	rInt := new(big.Int).SetBytes(sigBytes[:32])
	sInt := new(big.Int).SetBytes(sigBytes[32:])
	if !ecdsa.Verify(&pm.privKey.PublicKey, digest[:], rInt, sInt) {
		t.Fatalf("VAPID ES256 JWT signature verification failed")
	}

	// Decrypt the RFC 8291 aes128gcm body using the simulated browser's private key!
	if len(gotBody) < 86 {
		t.Fatalf("encrypted body too short: %d", len(gotBody))
	}
	salt := gotBody[0:16]
	rs := binary.BigEndian.Uint32(gotBody[16:20])
	idLen := int(gotBody[20])
	if rs != 4096 || idLen != 65 {
		t.Fatalf("unexpected RFC 8188 header: rs=%d idLen=%d", rs, idLen)
	}
	asPubBytes := gotBody[21 : 21+idLen]
	ciphertext := gotBody[21+idLen:]

	asPub, err := ecdh.P256().NewPublicKey(asPubBytes)
	if err != nil {
		t.Fatalf("parse asPub: %v", err)
	}
	shared, err := uaPriv.ECDH(asPub)
	if err != nil {
		t.Fatalf("ECDH: %v", err)
	}
	prkKey := hkdfExtract(authSecret, shared)
	keyInfo := append(append([]byte("WebPush: info\x00"), uaPriv.PublicKey().Bytes()...), asPubBytes...)
	ikm := hkdfExpandOne(prkKey, keyInfo, 32)
	prk := hkdfExtract(salt, ikm)
	cek := hkdfExpandOne(prk, []byte("Content-Encoding: aes128gcm\x00"), 16)
	nonce := hkdfExpandOne(prk, []byte("Content-Encoding: nonce\x00"), 12)

	block, _ := aes.NewCipher(cek)
	gcm, _ := cipher.NewGCM(block)
	plain, err := gcm.Open(nil, nonce, ciphertext, nil)
	if err != nil {
		t.Fatalf("AES-128-GCM decrypt failed: %v", err)
	}
	if len(plain) == 0 || plain[len(plain)-1] != 0x02 {
		t.Fatalf("missing RFC 8188 0x02 final delimiter")
	}
	if got := string(plain[:len(plain)-1]); got != wantPayload {
		t.Fatalf("decrypted payload mismatch:\n got: %q\nwant: %q", got, wantPayload)
	}
}

func TestPushManagerSubscribeAndPruneGone(t *testing.T) {
	pm, err := NewPushManager(t.TempDir(), "https://hudl.example.com")
	if err != nil {
		t.Fatal(err)
	}

	uaPriv, _ := ecdh.P256().GenerateKey(rand.Reader)
	authSecret := make([]byte, 16)
	_, _ = rand.Read(authSecret)

	goneSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusGone)
	}))
	defer goneSrv.Close()

	var sub PushSubscription
	sub.Endpoint = goneSrv.URL + "/expired"
	sub.Keys.P256dh = base64.RawURLEncoding.EncodeToString(uaPriv.PublicKey().Bytes())
	sub.Keys.Auth = base64.RawURLEncoding.EncodeToString(authSecret)

	if err := pm.Subscribe("sid-1", sub); err != nil {
		t.Fatalf("Subscribe: %v", err)
	}
	status, _ := pm.Send(context.Background(), sub, []byte(`{"title":"hi"}`))
	if status != http.StatusGone {
		t.Fatalf("expected 410 Gone, got %d", status)
	}
	pm.Unsubscribe("sid-1", sub.Endpoint)
	pm.mu.Lock()
	remaining := len(pm.subs["sid-1"])
	pm.mu.Unlock()
	if remaining != 0 {
		t.Fatalf("expected 0 subscriptions after unsubscribe, got %d", remaining)
	}
}
