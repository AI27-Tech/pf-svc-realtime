package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/rsa"
	"encoding/base64"
	"encoding/json"
	"log/slog"
	"math/big"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

// TestNuevoVerificador verifica, con tokens firmados contra un JWKS de prueba,
// que con JWT_ISSUER se exige ese `iss`, que sin ella se acepta cualquiera y lo
// avisa el log, y que el ID token se rechaza en los dos casos (DEC-188 #2).
func TestNuevoVerificador(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	jwks := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"keys": []map[string]string{{
			"kid": "k1", "kty": "RSA", "alg": "RS256",
			"n": base64.RawURLEncoding.EncodeToString(key.N.Bytes()),
			"e": base64.RawURLEncoding.EncodeToString(big.NewInt(int64(key.E)).Bytes()),
		}}})
	}))
	t.Cleanup(jwks.Close)

	const (
		aud    = "cliente-bff"
		issOK  = "https://cognito-idp.us-east-1.amazonaws.com/us-east-1_pool"
		issOtr = "https://cognito-idp.us-east-1.amazonaws.com/us-east-1_otro"
	)
	firmar := func(iss, tokenUse string) string {
		c := jwt.MapClaims{
			"iss": iss, "aud": aud, "sub": "u1", "rol": "monitorista",
			"exp": time.Now().Add(time.Hour).Unix(), "token_use": tokenUse,
		}
		tok := jwt.NewWithClaims(jwt.SigningMethodRS256, c)
		tok.Header["kid"] = "k1"
		s, err := tok.SignedString(key)
		if err != nil {
			t.Fatal(err)
		}
		return s
	}

	casos := []struct {
		nombre, emisor, iss, tokenUse string
		acepta                        bool
	}{
		{"con emisor: iss correcto", issOK, issOK, "access", true},
		{"con emisor: otro iss", issOK, issOtr, "access", false},
		{"con emisor: ID token", issOK, issOK, "id", false},
		{"sin emisor: cualquier iss", "", issOtr, "access", true},
		{"sin emisor: ID token", "", issOtr, "id", false},
	}
	for _, c := range casos {
		t.Run(c.nombre, func(t *testing.T) {
			t.Setenv(envAudiencia, aud)
			t.Setenv(envEmisor, c.emisor)
			var log bytes.Buffer
			v := nuevoVerificador(slog.New(slog.NewTextHandler(&log, nil)), jwks.URL)
			_, err := v.VerifyToken(context.Background(), firmar(c.iss, c.tokenUse))
			if (err == nil) != c.acepta {
				t.Fatalf("acepta = %v, se esperaba %v (err: %v)", err == nil, c.acepta, err)
			}
			if avisa := strings.Contains(log.String(), envEmisor); avisa != (c.emisor == "") {
				t.Errorf("aviso de %s en el log = %v, se esperaba %v", envEmisor, avisa, c.emisor == "")
			}
		})
	}
}
