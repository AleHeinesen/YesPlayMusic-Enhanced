package plugin

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/hex"
	"encoding/pem"
	"math/big"
	"testing"
)

func TestAESCBCAndRSAHelpers(t *testing.T) {
	key := "0123456789abcdef0123456789abcdef"
	iv := "abcdef0123456789"
	plain := `{"mobile":"13800138000","code":"123456"}`
	ct, err := aesCBCEncrypt(key, iv, plain)
	if err != nil {
		t.Fatalf("aesCBCEncrypt: %v", err)
	}
	got, err := aesCBCDecrypt(key, iv, ct)
	if err != nil {
		t.Fatalf("aesCBCDecrypt: %v", err)
	}
	if got != plain {
		t.Fatalf("round-trip mismatch: got %q, want %q", got, plain)
	}

	priv, err := rsa.GenerateKey(rand.Reader, 1024)
	if err != nil {
		t.Fatal(err)
	}
	pubDER, err := x509.MarshalPKIXPublicKey(&priv.PublicKey)
	if err != nil {
		t.Fatal(err)
	}
	pubPEM := string(pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: pubDER}))

	// PKCS#1 v1.5
	encHex, err := rsaPublicEncrypt(pubPEM, "hello-pkcs1", "pkcs1")
	if err != nil {
		t.Fatalf("rsaPublicEncrypt pkcs1: %v", err)
	}
	encBytes, err := hex.DecodeString(encHex)
	if err != nil {
		t.Fatal(err)
	}
	dec, err := rsa.DecryptPKCS1v15(rand.Reader, priv, encBytes)
	if err != nil || string(dec) != "hello-pkcs1" {
		t.Fatalf("pkcs1 decrypt = %q, %v", string(dec), err)
	}

	// Raw no-padding (Kugou mobile envelope)
	rawHex, err := rsaPublicEncrypt(pubPEM, "hello-raw", "none")
	if err != nil {
		t.Fatalf("rsaPublicEncrypt none: %v", err)
	}
	rawBytes, err := hex.DecodeString(rawHex)
	if err != nil {
		t.Fatal(err)
	}
	m := new(big.Int).Exp(new(big.Int).SetBytes(rawBytes), priv.D, priv.N)
	padded := m.FillBytes(make([]byte, priv.Size()))
	if string(padded[:len("hello-raw")]) != "hello-raw" {
		t.Fatalf("raw RSA decrypt prefix = %q, want %q", string(padded[:len("hello-raw")]), "hello-raw")
	}
}
