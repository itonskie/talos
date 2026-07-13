package main

import (
	"context"
	"testing"
	"time"

	tokenpb "github.com/digital-dream-labs/api/go/tokenpb"
	"github.com/golang-jwt/jwt/v5"
)

// requiredClaims are the six the robot's parser (FromJwtToken) insists on. It
// reads each as a string and returns errorMissingClaim if any is absent, so a
// token missing even one is rejected outright.
var requiredClaims = []string{
	"token_id", "token_type", "user_id", "requestor_id", "iat", "expires",
}

// TestAssociatePrimaryUserMintsAcceptableToken exercises the RPC directly (no
// gRPC/TLS needed) and asserts the JWT it returns is one the robot would
// accept: every required claim present, token_type exactly "user+robot", and —
// the easy trap — iat/expires are RFC3339 strings, not unix numbers.
func TestAssociatePrimaryUserMintsAcceptableToken(t *testing.T) {
	srv := newTokenServer()

	resp, err := srv.AssociatePrimaryUser(context.Background(), &tokenpb.AssociatePrimaryUserRequest{
		ClientName: "test-app",
	})
	if err != nil {
		t.Fatalf("AssociatePrimaryUser: %v", err)
	}

	bundle := resp.GetData()
	if bundle == nil {
		t.Fatal("response has no TokenBundle")
	}
	if bundle.GetToken() == "" {
		t.Fatal("bundle.Token (the JWT) is empty")
	}
	if bundle.GetClientToken() == "" {
		t.Fatal("bundle.ClientToken is empty")
	}

	// ParseUnverified mirrors exactly what the robot does — decode the claims,
	// never check the signature.
	parsed, _, err := jwt.NewParser().ParseUnverified(bundle.GetToken(), jwt.MapClaims{})
	if err != nil {
		t.Fatalf("token is not a well-formed JWT: %v", err)
	}
	claims, ok := parsed.Claims.(jwt.MapClaims)
	if !ok {
		t.Fatalf("claims are not a MapClaims: %T", parsed.Claims)
	}

	for _, name := range requiredClaims {
		v, present := claims[name]
		if !present {
			t.Errorf("missing required claim %q", name)
			continue
		}
		if _, isString := v.(string); !isString {
			t.Errorf("claim %q must be a string (robot does a .(string) assertion), got %T", name, v)
		}
	}

	if claims["token_type"] != "user+robot" {
		t.Errorf("token_type = %v, want \"user+robot\"", claims["token_type"])
	}

	// iat and expires must parse as RFC3339 — the headline gotcha.
	for _, name := range []string{"iat", "expires"} {
		s, _ := claims[name].(string)
		if _, err := time.Parse(time.RFC3339, s); err != nil {
			t.Errorf("claim %q = %q is not RFC3339: %v", name, s, err)
		}
	}
}

// TestRefreshTokenMintsAcceptableToken asserts the refresh path returns a token
// the robot will accept and store. The robot calls this ~21h in (at ExpiresAt −
// 3h), re-parses data.token, and keeps using the connection — so the refreshed
// JWT must carry the same six claims as the associate path, or the voice path
// breaks a day after it started working. The client sets refresh_jwt_tokens,
// which is what asks us to mint a new JWT (vs. a session-only refresh).
func TestRefreshTokenMintsAcceptableToken(t *testing.T) {
	srv := newTokenServer()

	resp, err := srv.RefreshToken(context.Background(), &tokenpb.RefreshTokenRequest{
		RefreshJwtTokens: true,
	})
	if err != nil {
		t.Fatalf("RefreshToken: %v", err)
	}

	bundle := resp.GetData()
	if bundle == nil {
		t.Fatal("response has no TokenBundle")
	}
	if bundle.GetToken() == "" {
		t.Fatal("bundle.Token (the refreshed JWT) is empty")
	}

	parsed, _, err := jwt.NewParser().ParseUnverified(bundle.GetToken(), jwt.MapClaims{})
	if err != nil {
		t.Fatalf("refreshed token is not a well-formed JWT: %v", err)
	}
	claims, ok := parsed.Claims.(jwt.MapClaims)
	if !ok {
		t.Fatalf("claims are not a MapClaims: %T", parsed.Claims)
	}

	for _, name := range requiredClaims {
		v, present := claims[name]
		if !present {
			t.Errorf("refreshed token missing required claim %q", name)
			continue
		}
		if _, isString := v.(string); !isString {
			t.Errorf("claim %q must be a string, got %T", name, v)
		}
	}
	if claims["token_type"] != "user+robot" {
		t.Errorf("token_type = %v, want \"user+robot\"", claims["token_type"])
	}
}
